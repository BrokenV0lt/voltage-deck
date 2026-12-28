#include "vd_core.h"
#include <string.h>

uint32_t vd_crc32(const void *data, uint32_t len) {
    const uint8_t *p = data;
    uint32_t c = 0xFFFFFFFFu;
    while (len--) {
        c ^= *p++;
        for (int k = 0; k < 8; k++) c = (c >> 1) ^ (0xEDB88320u & (0u - (c & 1u)));
    }
    return ~c;
}

void vd_keymap_seal(vd_keymap *m) {
    m->magic = VD_MAP_MAGIC;
    m->version = 1;
    m->count = VD_NUM_KEYS;
    m->crc = vd_crc32(m, (uint32_t)((const uint8_t *)&m->crc - (const uint8_t *)m));
}

void vd_keymap_default(vd_keymap *m) {
    memset(m, 0, sizeof *m);
    for (int i = 0; i < VD_NUM_KEYS; i++) m->keys[i].type = VD_KEY_SIGNAL;
    vd_keymap_seal(m);
}

bool vd_keymap_valid(const vd_keymap *m) {
    if (m->magic != VD_MAP_MAGIC || m->version != 1 || m->count != VD_NUM_KEYS) return false;
    if (m->crc != vd_crc32(m, (uint32_t)((const uint8_t *)&m->crc - (const uint8_t *)m))) return false;
    for (int i = 0; i < VD_NUM_KEYS; i++)
        if (m->keys[i].type > VD_KEY_MIDI) return false;
    return true;
}

bool vd_entry_decode(const uint8_t *b, vd_entry *e) {
    if (b[0] > VD_KEY_MIDI) return false;
    if (b[0] == VD_KEY_MIDI) {
        if (!vd_midi_ok(b + 2) || (b[2] >> 4) == 0x8) return false;
        memset(e, 0, sizeof *e);
        e->type = VD_KEY_MIDI;
        memcpy(e->codes, b + 2, 3);
        return true;
    }
    e->type = b[0];
    e->mods = b[1];
    for (int i = 0; i < 4; i++) {
        e->codes[i] = b[2 + i];
        if (e->codes[i] != 0 && (e->codes[i] < 0x04 || e->codes[i] > 0xE7)) return false;  // real key codes only
    }
    e->usage = (uint16_t)(b[6] | (b[7] << 8));
    if (e->type == VD_KEY_CONSUMER && (e->usage == 0 || e->usage > 0x3FF)) return false;
    if (e->type == VD_KEY_KEYBOARD && e->mods == 0 && !e->codes[0] && !e->codes[1] && !e->codes[2] && !e->codes[3])
        return false;
    return true;
}

void vd_entry_encode(const vd_entry *e, uint8_t *b) {
    b[0] = e->type;
    b[1] = e->mods;
    memcpy(b + 2, e->codes, 4);
    b[6] = (uint8_t)(e->usage & 0xFF);
    b[7] = (uint8_t)(e->usage >> 8);
}

void vd_keyboard_report(const vd_keymap *m, uint16_t held, uint8_t *mods, uint8_t codes[6]) {
    *mods = 0;
    memset(codes, 0, 6);
    int n = 0;
    for (int i = 0; i < VD_NUM_KEYS; i++) {
        if (!(held & (1u << i))) continue;
        const vd_entry *e = &m->keys[i];
        if (e->type == VD_KEY_SIGNAL) {
            *mods |= 0x01 | 0x02 | 0x04;  // Ctrl+Shift+Alt
            if (n < 6) codes[n++] = (uint8_t)(0x68 + i);  // F13 + i
        } else if (e->type == VD_KEY_KEYBOARD) {
            *mods |= e->mods;
            for (int k = 0; k < 4; k++)
                if (e->codes[k] && n < 6) {
                    bool dup = false;
                    for (int j = 0; j < n; j++) dup |= codes[j] == e->codes[k];
                    if (!dup) codes[n++] = e->codes[k];
                }
        }
    }
}

uint16_t vd_consumer_usage(const vd_keymap *m, uint16_t held, int last_pressed) {
    if (last_pressed >= 0 && last_pressed < VD_NUM_KEYS && (held & (1u << last_pressed)) &&
        m->keys[last_pressed].type == VD_KEY_CONSUMER)
        return m->keys[last_pressed].usage;
    for (int i = 0; i < VD_NUM_KEYS; i++)
        if ((held & (1u << i)) && m->keys[i].type == VD_KEY_CONSUMER) return m->keys[i].usage;
    return 0;
}

bool vd_midi_ok(const uint8_t *m) {
    uint8_t s = m[0] >> 4;
    return (s == 0x8 || s == 0x9 || s == 0xB) && m[1] < 128 && m[2] < 128;
}

void vd_midi_release(const uint8_t *on, uint8_t *off) {
    off[0] = (on[0] >> 4) == 0x9 ? (uint8_t)(0x80 | (on[0] & 0x0F)) : on[0];  // a control goes back to 0
    off[1] = on[1];
    off[2] = 0;
}

void vd_midi_track(vd_midi *t, const uint8_t *m, bool delivered) {
    uint8_t s = m[0] >> 4, ch = m[0] & 0x0F, bit = (uint8_t)(1u << (m[1] & 7));
    if (s != 0x8 && s != 0x9) return;
    if (s == 0x9 && m[2]) t->on[ch][m[1] >> 3] |= bit;
    else t->on[ch][m[1] >> 3] &= (uint8_t)~bit;
    if (!delivered) t->touched[ch][m[1] >> 3] |= bit;
}

void vd_midi_track_missed(vd_midi *t, const uint8_t *m) {
    if ((m[0] >> 4) == 0x8 || (m[0] >> 4) == 0x9) t->touched[m[0] & 0x0F][m[1] >> 3] |= (uint8_t)(1u << (m[1] & 7));
}

static bool take_note(uint8_t set[16][16], const uint8_t skip[16][16], uint8_t *off) {
    for (int c = 0; c < 16; c++)
        for (int b = 0; b < 16; b++) {
            uint8_t v = set[c][b];
            if (skip) {
                v &= (uint8_t)~skip[c][b];
                set[c][b] = v;  // notes that are meant to sound are fine as they are
            }
            for (int i = 0; v && i < 8; i++)
                if (v & (1u << i)) {
                    set[c][b] &= (uint8_t)~(1u << i);
                    off[0] = (uint8_t)(0x80 | c);
                    off[1] = (uint8_t)(b * 8 + i);
                    off[2] = 0;
                    return true;
                }
        }
    return false;
}

bool vd_midi_next_off(vd_midi *t, uint8_t *off) { return take_note(t->on, NULL, off); }
bool vd_midi_next_missed(vd_midi *t, uint8_t *off) { return take_note(t->touched, (const uint8_t(*)[16])t->on, off); }

void vd_debounce_init(vd_debounce *d) { memset(d, 0, sizeof *d); }

uint16_t vd_debounce_step(vd_debounce *d, uint16_t raw, uint32_t now_ms) {
    uint16_t changed = 0;
    for (int i = 0; i < VD_NUM_KEYS; i++) {
        uint16_t bit = (uint16_t)(1u << i);
        if ((raw ^ d->last_raw) & bit) d->since[i] = now_ms;  // input moved: restart its timer
        if (((raw ^ d->stable) & bit) && (uint32_t)(now_ms - d->since[i]) >= VD_DEBOUNCE_MS) {
            d->stable ^= bit;
            changed |= bit;
        }
    }
    d->last_raw = raw;
    return changed;
}

bool vd_handle(vd_state *s, const uint8_t *in, uint8_t *out) {
    memset(out, 0, VD_REPORT);
    out[0] = (uint8_t)(in[0] | VD_REP_ACK);
    out[1] = in[1];
    out[2] = VD_OK;
    switch (in[0]) {
    case VD_CMD_PING:
    case VD_CMD_BYE:
        return true;
    case VD_CMD_SET_KEY: {
        vd_entry e;
        if (in[2] >= VD_NUM_KEYS || !vd_entry_decode(in + 3, &e)) {
            out[2] = VD_ERR_ARG;
            return true;
        }
        s->map->keys[in[2]] = e;
        vd_keymap_seal(s->map);
        s->dirty = true;
        return true;
    }
    case VD_CMD_GET_KEY:
        if (in[2] >= VD_NUM_KEYS) {
            out[2] = VD_ERR_ARG;
            return true;
        }
        out[3] = in[2];
        vd_entry_encode(&s->map->keys[in[2]], out + 4);
        return true;
    case VD_CMD_LED:
        if (in[2] > 2) {
            out[2] = VD_ERR_ARG;
            return true;
        }
        s->led_mode = in[2];
        return true;
    default:
        out[2] = VD_ERR_CMD;  // HELLO, SAVE, BOOTSEL, STATE and MIDI need the hardware: main.c answers those
        return false;
    }
}
