// Host tests for the firmware's logic: gcc -I../src test_core.c ../src/vd_core.c && ./a.out
#include <assert.h>
#include <stdio.h>
#include <string.h>
#include "vd_core.h"

static void test_keymap(void) {
    vd_keymap m;
    vd_keymap_default(&m);
    assert(vd_keymap_valid(&m));
    m.keys[3].type = VD_KEY_NONE;  // changed without sealing: CRC must catch it
    assert(!vd_keymap_valid(&m));
    vd_keymap_seal(&m);
    assert(vd_keymap_valid(&m));
    memset(&m, 0xFF, sizeof m);  // erased flash
    assert(!vd_keymap_valid(&m));
    assert(vd_crc32("123456789", 9) == 0xCBF43926u);
}

static void test_entries(void) {
    uint8_t b[8] = {VD_KEY_KEYBOARD, 0x03, 0x3A, 0, 0, 0, 0, 0};  // Ctrl+Shift+F1
    vd_entry e;
    assert(vd_entry_decode(b, &e) && e.mods == 3 && e.codes[0] == 0x3A);
    uint8_t bad1[8] = {9};
    assert(!vd_entry_decode(bad1, &e));
    uint8_t bad2[8] = {VD_KEY_KEYBOARD, 0, 0x01};  // error code, not a key
    assert(!vd_entry_decode(bad2, &e));
    uint8_t bad3[8] = {VD_KEY_CONSUMER, 0, 0, 0, 0, 0, 0, 0};
    assert(!vd_entry_decode(bad3, &e));
    uint8_t vol[8] = {VD_KEY_CONSUMER, 0, 0, 0, 0, 0, 0xE9, 0x00};
    assert(vd_entry_decode(vol, &e) && e.usage == 0xE9);
    uint8_t out[8];
    vd_entry_encode(&e, out);
    assert(memcmp(out, vol, 8) == 0);
}

static void test_reports(void) {
    vd_keymap m;
    vd_keymap_default(&m);
    uint8_t mods, codes[6];
    vd_keyboard_report(&m, (1u << 0) | (1u << 11), &mods, codes);
    assert(mods == 0x07 && codes[0] == 0x68 && codes[1] == 0x73 && codes[2] == 0);
    m.keys[1] = (vd_entry){VD_KEY_KEYBOARD, 0x02, {0x04, 0x04, 0, 0}, 0};
    m.keys[2] = (vd_entry){VD_KEY_CONSUMER, 0, {0}, 0xCD};
    vd_keyboard_report(&m, (1u << 1) | (1u << 2), &mods, codes);
    assert(mods == 0x02 && codes[0] == 0x04 && codes[1] == 0);  // duplicates once, consumer not in keyboard report
    assert(vd_consumer_usage(&m, 1u << 2, 2) == 0xCD);
    assert(vd_consumer_usage(&m, 1u << 1, 1) == 0);
}

static void test_midi(void) {
    uint8_t on[3] = {0x92, 60, 100}, off[3], cc[3] = {0xB0, 20, 127};
    assert(vd_midi_ok(on) && vd_midi_ok(cc));
    assert(!vd_midi_ok((uint8_t[]){0xF0, 1, 1}) && !vd_midi_ok((uint8_t[]){0x90, 128, 1}) && !vd_midi_ok((uint8_t[]){0x90, 1, 200}));
    vd_midi_release(on, off);
    assert(off[0] == 0x82 && off[1] == 60 && off[2] == 0);
    vd_midi_release(cc, off);
    assert(off[0] == 0xB0 && off[1] == 20 && off[2] == 0);
    vd_midi t;
    memset(&t, 0, sizeof t);
    vd_midi_track(&t, on, true);
    vd_midi_track(&t, (uint8_t[]){0x90, 127, 1}, true);
    vd_midi_track(&t, (uint8_t[]){0x90, 5, 1}, true);
    vd_midi_track(&t, (uint8_t[]){0x90, 5, 0}, true);  // velocity 0 is a note off
    vd_midi_track(&t, cc, true);
    assert(vd_midi_next_off(&t, off) && off[0] == 0x80 && off[1] == 127);
    assert(vd_midi_next_off(&t, off) && off[0] == 0x82 && off[1] == 60);
    assert(!vd_midi_next_off(&t, off));
    // a gap: note 60 started and ended unheard, note 61 is still held
    vd_midi_track(&t, (uint8_t[]){0x90, 60, 9}, false);
    vd_midi_track(&t, (uint8_t[]){0x80, 60, 0}, false);
    vd_midi_track(&t, (uint8_t[]){0x90, 61, 9}, false);
    assert(vd_midi_next_missed(&t, off) && off[1] == 60 && !vd_midi_next_missed(&t, off));
    // standalone entries
    vd_entry e;
    uint8_t b[8] = {VD_KEY_MIDI, 0, 0x90, 60, 100, 0, 0, 0}, o[8];
    assert(vd_entry_decode(b, &e));
    vd_entry_encode(&e, o);
    assert(memcmp(b, o, 8) == 0);
    b[2] = 0x80;
    assert(!vd_entry_decode(b, &e));
    vd_keymap m;
    vd_keymap_default(&m);
    m.keys[0] = (vd_entry){VD_KEY_MIDI, 0, {0x90, 60, 100, 0}, 0};
    vd_keymap_seal(&m);
    assert(vd_keymap_valid(&m));
    uint8_t mods, codes[6];
    vd_keyboard_report(&m, 1, &mods, codes);
    assert(mods == 0 && codes[0] == 0);  // a note types nothing
}

static void test_debounce(void) {
    vd_debounce d;
    vd_debounce_init(&d);
    assert(vd_debounce_step(&d, 1, 0) == 0);
    assert(vd_debounce_step(&d, 1, 3) == 0);
    assert(vd_debounce_step(&d, 1, 5) == 1 && d.stable == 1);  // held 5 ms: pressed
    assert(vd_debounce_step(&d, 0, 6) == 0);                     // bounce
    assert(vd_debounce_step(&d, 1, 7) == 0);
    assert(vd_debounce_step(&d, 0, 20) == 0);
    assert(vd_debounce_step(&d, 0, 25) == 1 && d.stable == 0);  // released
    // 32-bit wrap of the ms clock
    vd_debounce_init(&d);
    vd_debounce_step(&d, 2, 0xFFFFFFFEu);
    assert(vd_debounce_step(&d, 2, 3) == 2);
}

static void test_commands(void) {
    vd_keymap m;
    vd_keymap_default(&m);
    vd_state s = {&m, false, 0};
    uint8_t in[64] = {0}, out[64];
    in[0] = VD_CMD_SET_KEY; in[1] = 7; in[2] = 4;
    in[3] = VD_KEY_KEYBOARD; in[4] = 0x03; in[5] = 0x3E;  // Ctrl+Shift+F5
    assert(vd_handle(&s, in, out) && out[0] == (VD_CMD_SET_KEY | 0x80) && out[1] == 7 && out[2] == VD_OK);
    assert(s.dirty && m.keys[4].codes[0] == 0x3E && vd_keymap_valid(&m));
    in[2] = 12;
    assert(vd_handle(&s, in, out) && out[2] == VD_ERR_ARG);
    memset(in, 0, 64);
    in[0] = VD_CMD_GET_KEY; in[2] = 4;
    assert(vd_handle(&s, in, out) && out[3] == 4 && out[4] == VD_KEY_KEYBOARD && out[6] == 0x3E);
    in[0] = VD_CMD_LED; in[2] = 3;
    assert(vd_handle(&s, in, out) && out[2] == VD_ERR_ARG);
    in[2] = 1;
    assert(vd_handle(&s, in, out) && s.led_mode == 1);
    in[0] = 0x77;
    assert(!vd_handle(&s, in, out) && out[2] == VD_ERR_CMD);
}

int main(void) {
    test_keymap();
    test_entries();
    test_reports();
    test_debounce();
    test_midi();
    test_commands();
    printf("firmware core tests: all passed\n");
    return 0;
}
