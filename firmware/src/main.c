// Voltage Deck firmware 2.1 (Raspberry Pi Pico / Pico 2 and compatible boards).
//
// The deck is one USB device, "Voltage Deck", with no drive and no serial port.
//  - With the Voltage Deck app connected (it pings over the link), every press and release goes to the app,
//    which runs the key's action, so hold and double-tap work.
//  - Without the app, each key does its standalone action, saved in flash by the app: a hotkey, a media key,
//    or (by default) the Ctrl+Alt+Shift+F13..F24 signal that Voltage Deck 1.x listens for.
//  - It is also a standard MIDI port. The app sends notes through it, and MIDI keys work without the app too.
#include <string.h>
#include "hardware/flash.h"
#include "hardware/gpio.h"
#include "hardware/sync.h"
#include "hardware/watchdog.h"
#include "pico/bootrom.h"
#include "pico/stdlib.h"
#include "pico/unique_id.h"
#include "tusb.h"
#include "vd_core.h"

// key -> GPIO, fixed by the deck's circuit board (K1..K12)
static const uint8_t PINS[VD_NUM_KEYS] = {11, 8, 5, 2, 12, 9, 6, 3, 13, 10, 7, 4};

enum { ITF_KEYS = 0, ITF_LINK = 1 };
enum { REPORT_KEYBOARD = 1, REPORT_CONSUMER = 2 };

// the standalone keymap lives in the last 4 KB sector of flash
#define MAP_OFFSET (PICO_FLASH_SIZE_BYTES - FLASH_SECTOR_SIZE)

static vd_keymap keymap;
static vd_state state = {&keymap, false, 0};
static vd_debounce deb;
static uint32_t host_seen;     // last time the app pinged us (ms)
static bool host_on;
static int last_pressed = -1;

// ---- small queues so nothing is lost when USB is busy ----
#define QN 32
static uint8_t link_q[QN][VD_REPORT];
static uint8_t link_head, link_tail;
static void link_push(const uint8_t *r) {
    uint8_t next = (uint8_t)((link_head + 1) % QN);
    if (next == link_tail) return;  // full: drop (the app re-syncs with STATE)
    memcpy(link_q[link_head], r, VD_REPORT);
    link_head = next;
}

typedef struct { uint8_t id, len, data[8]; } key_report;
static key_report keys_q[QN];
static uint8_t keys_head, keys_tail;
static void keys_push(uint8_t id, const uint8_t *d, uint8_t len) {
    uint8_t next = (uint8_t)((keys_head + 1) % QN);
    if (next == keys_tail) return;
    keys_q[keys_head].id = id;
    keys_q[keys_head].len = len;
    memcpy(keys_q[keys_head].data, d, len);
    keys_head = next;
}

// ---- MIDI out ----
#define MIDI_QN 64
#define MIDI_STALL_MS 100
static uint8_t midi_q[MIDI_QN][3];
static uint8_t midi_head, midi_tail;
static uint32_t midi_moved;      // last time the PC took something, or the queue was empty
static bool midi_missed;         // messages were thrown away because nobody was listening
static vd_midi notes;

static void midi_send(const uint8_t *m) {
    uint8_t next = (uint8_t)((midi_head + 1) % MIDI_QN);
    if (next == midi_tail) midi_missed = true;
    vd_midi_track(&notes, m, !midi_missed);
    if (midi_missed) return;  // nobody is listening: don't pile up old notes for later
    memcpy(midi_q[midi_head], m, 3);
    midi_head = next;
}

static void midi_all_off(void) {
    uint8_t off[3];
    while (vd_midi_next_off(&notes, off)) midi_send(off);
}

static bool midi_write(const uint8_t *m) {
    uint8_t p[4] = {(uint8_t)(m[0] >> 4), m[0], m[1], m[2]};
    return tud_midi_packet_write(p);
}

static void midi_flush(uint32_t now) {
    uint8_t p[4];
    while (tud_midi_available()) tud_midi_packet_read(p);  // the deck has nothing to do with incoming MIDI
    if (midi_missed) {
        // the PC listens again: silence anything it may have heard start but not stop
        static uint8_t off[3];
        static bool have;
        while (have || vd_midi_next_missed(&notes, off)) {
            have = !midi_write(off);
            if (have) break;
        }
        if (!have) midi_missed = false;
        midi_moved = now;
    }
    while (!midi_missed && midi_head != midi_tail) {
        if (!midi_write(midi_q[midi_tail])) break;
        midi_tail = (uint8_t)((midi_tail + 1) % MIDI_QN);
        midi_moved = now;
    }
    if (midi_head == midi_tail) midi_moved = now;
    else if ((uint32_t)(now - midi_moved) > MIDI_STALL_MS) {
        // no music software is reading: don't save old notes up for later
        while (midi_tail != midi_head) {
            vd_midi_track_missed(&notes, midi_q[midi_tail]);
            midi_tail = (uint8_t)((midi_tail + 1) % MIDI_QN);
        }
        midi_missed = true;
    }
}

static void flush_queues(void) {
    if (keys_head != keys_tail && tud_hid_n_ready(ITF_KEYS)) {
        key_report *r = &keys_q[keys_tail];
        if (tud_hid_n_report(ITF_KEYS, r->id, r->data, r->len)) keys_tail = (uint8_t)((keys_tail + 1) % QN);
    }
    if (link_head != link_tail && tud_hid_n_ready(ITF_LINK)) {
        if (tud_hid_n_report(ITF_LINK, 0, link_q[link_tail], VD_REPORT)) link_tail = (uint8_t)((link_tail + 1) % QN);
    }
}

// ---- LED (Pico, Pico 2 and most clones: GPIO 25) ----
#ifdef PICO_DEFAULT_LED_PIN
#define HAS_LED 1
static void led(bool on) { gpio_put(PICO_DEFAULT_LED_PIN, on); }
#else
#define HAS_LED 0
static void led(bool on) { (void)on; }
#endif

// ---- flash ----
static void load_keymap(void) {
    const vd_keymap *stored = (const vd_keymap *)(XIP_BASE + MAP_OFFSET);
    if (vd_keymap_valid(stored)) memcpy(&keymap, stored, sizeof keymap);
    else vd_keymap_default(&keymap);
}

static bool save_keymap(void) {
    static uint8_t page[FLASH_PAGE_SIZE * 2];
    _Static_assert(sizeof(vd_keymap) <= sizeof(page), "keymap too big");
    memset(page, 0xFF, sizeof page);
    vd_keymap_seal(&keymap);
    memcpy(page, &keymap, sizeof keymap);
    uint32_t irq = save_and_disable_interrupts();
    flash_range_erase(MAP_OFFSET, FLASH_SECTOR_SIZE);
    flash_range_program(MAP_OFFSET, page, sizeof page);
    restore_interrupts(irq);
    return vd_keymap_valid((const vd_keymap *)(XIP_BASE + MAP_OFFSET));
}

// ---- keys ----
static uint16_t read_keys(void) {
    uint16_t m = 0;
    for (int i = 0; i < VD_NUM_KEYS; i++)
        if (!gpio_get(PINS[i])) m |= (uint16_t)(1u << i);  // switches pull to ground
    return m;
}

static uint16_t midi_held;      // keys whose standalone MIDI message is waiting for its release
static uint8_t midi_on[VD_NUM_KEYS][3];
static uint16_t sent_kb_mask;   // keys whose standalone action is currently held down
static void send_standalone(void) {
    uint8_t r[8] = {0};
    vd_keyboard_report(&keymap, sent_kb_mask, &r[0], &r[2]);
    keys_push(REPORT_KEYBOARD, r, 8);
    uint16_t u = vd_consumer_usage(&keymap, sent_kb_mask, last_pressed);
    uint8_t c[2] = {(uint8_t)(u & 0xFF), (uint8_t)(u >> 8)};
    keys_push(REPORT_CONSUMER, c, 2);
}

static void key_changed(int i, bool down, uint32_t now) {
    if (down && tud_suspended()) tud_remote_wakeup();  // a key press wakes a sleeping PC
    if (down) last_pressed = i;
    if (state.led_mode == 0) led(down);
    if (host_on) {  // the app runs the action
        uint8_t r[VD_REPORT] = {0};
        r[0] = VD_EVT_KEY;
        r[2] = (uint8_t)i;
        r[3] = down;
        memcpy(r + 4, &now, 4);
        r[8] = (uint8_t)(deb.stable & 0xFF);
        r[9] = (uint8_t)(deb.stable >> 8);
        link_push(r);
        return;
    }
    if (keymap.keys[i].type == VD_KEY_MIDI || midi_held & (1u << i)) {
        if (down) {
            memcpy(midi_on[i], keymap.keys[i].codes, 3);
            midi_held |= (uint16_t)(1u << i);
            midi_send(midi_on[i]);
        } else if (midi_held & (1u << i)) {
            uint8_t off[3];
            vd_midi_release(midi_on[i], off);
            midi_held &= (uint16_t)~(1u << i);
            midi_send(off);
        }
        return;
    }
    if (down) sent_kb_mask |= (uint16_t)(1u << i);
    else sent_kb_mask &= (uint16_t)~(1u << i);
    send_standalone();
}

static void set_host(bool on) {
    if (on == host_on) return;
    host_on = on;
    for (int i = 0; i < VD_NUM_KEYS; i++)
        if (midi_held & (1u << i)) {
            uint8_t off[3];
            vd_midi_release(midi_on[i], off);
            midi_send(off);
        }
    midi_held = 0;
    midi_all_off();  // the app came or went: nothing keeps sounding
    if (on && sent_kb_mask) {  // release anything still held in standalone mode
        sent_kb_mask = 0;
        send_standalone();
    }
}

// ---- the app link ----
#define CMD_QN 8  // a burst of commands (notes) must not lose any
static uint8_t cmd_q[CMD_QN][VD_REPORT];
static uint8_t cmd_head, cmd_tail;
static bool bootsel_pending;
static uint32_t bootsel_at;

void tud_hid_set_report_cb(uint8_t instance, uint8_t report_id, hid_report_type_t type, const uint8_t *buf, uint16_t len) {
    (void)report_id;
    if (instance != ITF_LINK || type == HID_REPORT_TYPE_FEATURE) return;
    uint8_t next = (uint8_t)((cmd_head + 1) % CMD_QN);
    if (next == cmd_tail) return;  // full: the app gets no reply and tries again
    memset(cmd_q[cmd_head], 0, VD_REPORT);
    memcpy(cmd_q[cmd_head], buf, len > VD_REPORT ? VD_REPORT : len);
    cmd_head = next;
}

uint16_t tud_hid_get_report_cb(uint8_t instance, uint8_t report_id, hid_report_type_t type, uint8_t *buf, uint16_t len) {
    (void)instance; (void)report_id; (void)type; (void)buf; (void)len;
    return 0;
}

static void handle_command(const uint8_t *cmd_buf, uint32_t now) {
    uint8_t out[VD_REPORT];
    uint8_t cmd = cmd_buf[0];
    host_seen = now;
    set_host(cmd != VD_CMD_BYE);
    if (vd_handle(&state, cmd_buf, out)) {
        link_push(out);
        return;
    }
    switch (cmd) {
    case VD_CMD_HELLO: {
        out[2] = VD_OK;
        out[3] = VD_PROTO;
        out[4] = VD_FW_MAJOR;
        out[5] = VD_FW_MINOR;
#if PICO_RP2350
        out[6] = 0x35;
#else
        out[6] = 0x20;
#endif
        out[7] = VD_NUM_KEYS;
        pico_unique_board_id_t id;
        pico_get_unique_board_id(&id);
        memcpy(out + 8, id.id, 8);
        strncpy((char *)out + 16, PICO_BOARD, 31);
        out[48] = HAS_LED;
        break;
    }
    case VD_CMD_SAVE:
        out[2] = save_keymap() ? VD_OK : VD_ERR_FLASH;
        if (out[2] == VD_OK) state.dirty = false;
        break;
    case VD_CMD_BOOTSEL:
        bootsel_pending = true;
        bootsel_at = now + 150;  // let the reply go out first
        break;
    case VD_CMD_STATE:
        out[2] = VD_OK;
        out[3] = (uint8_t)(deb.stable & 0xFF);
        out[4] = (uint8_t)(deb.stable >> 8);
        break;
    case VD_CMD_MIDI: {
        uint8_t n = cmd_buf[2];
        out[2] = n >= 1 && n <= VD_MIDI_MAX ? VD_OK : VD_ERR_ARG;
        for (uint8_t i = 0; out[2] == VD_OK && i < n; i++)
            if (!vd_midi_ok(cmd_buf + 3 + 3 * i)) out[2] = VD_ERR_ARG;
        for (uint8_t i = 0; out[2] == VD_OK && i < n; i++) midi_send(cmd_buf + 3 + 3 * i);
        break;
    }
    default:
        break;  // out[2] already says VD_ERR_CMD
    }
    link_push(out);
}

int main(void) {
    for (int i = 0; i < VD_NUM_KEYS; i++) {
        gpio_init(PINS[i]);
        gpio_set_dir(PINS[i], GPIO_IN);
        gpio_pull_up(PINS[i]);
    }
#if HAS_LED
    gpio_init(PICO_DEFAULT_LED_PIN);
    gpio_set_dir(PICO_DEFAULT_LED_PIN, GPIO_OUT);
#endif
    load_keymap();
    vd_debounce_init(&deb);
    tusb_init();

    uint32_t last_scan = 0;
    while (true) {
        tud_task();
        uint32_t now = to_ms_since_boot(get_absolute_time());
        while (cmd_tail != cmd_head) {
            handle_command(cmd_q[cmd_tail], now);
            cmd_tail = (uint8_t)((cmd_tail + 1) % CMD_QN);
        }
        if (host_on && (uint32_t)(now - host_seen) > VD_HOST_TIMEOUT_MS) set_host(false);
        if (state.led_mode == 1) led(false);
        else if (state.led_mode == 2) led(true);
        if (now != last_scan) {
            last_scan = now;
            uint16_t changed = vd_debounce_step(&deb, read_keys(), now);
            for (int i = 0; i < VD_NUM_KEYS; i++)
                if (changed & (1u << i)) key_changed(i, (deb.stable >> i) & 1u, now);
        }
        flush_queues();
        midi_flush(now);
        if (bootsel_pending && (int32_t)(now - bootsel_at) >= 0) {
            led(false);
            reset_usb_boot(0, 0);  // the bootloader drive appears; the app copies the new firmware there
        }
    }
}
