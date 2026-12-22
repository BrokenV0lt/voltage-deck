// Hardware-free logic of the Voltage Deck firmware, so it can be tested on a PC.
#pragma once
#include <stdbool.h>
#include <stdint.h>
#include "vd_protocol.h"

typedef struct {
    uint8_t type;      // VD_KEY_*
    uint8_t mods;      // HID modifier bits
    uint8_t codes[4];  // HID key codes
    uint16_t usage;    // consumer usage
} vd_entry;

typedef struct {
    uint32_t magic;    // VD_MAP_MAGIC
    uint16_t version;
    uint16_t count;
    vd_entry keys[VD_NUM_KEYS];
    uint32_t crc;      // crc32 of everything before it
} vd_keymap;

#define VD_MAP_MAGIC 0x314B4456u  // "VDK1"

void vd_keymap_default(vd_keymap *m);
uint32_t vd_crc32(const void *data, uint32_t len);
void vd_keymap_seal(vd_keymap *m);
bool vd_keymap_valid(const vd_keymap *m);

bool vd_entry_decode(const uint8_t *b, vd_entry *e);  // from a command, checked
void vd_entry_encode(const vd_entry *e, uint8_t *b);

// keyboard report (mods + 6 codes) for the keys currently held in standalone mode
void vd_keyboard_report(const vd_keymap *m, uint16_t held, uint8_t *mods, uint8_t codes[6]);
uint16_t vd_consumer_usage(const vd_keymap *m, uint16_t held, int last_pressed);

// debounce: a key changes only after it has read the same for VD_DEBOUNCE_MS
#define VD_DEBOUNCE_MS 5
typedef struct {
    uint16_t stable;           // bit set = pressed
    uint16_t last_raw;
    uint32_t since[VD_NUM_KEYS];
} vd_debounce;
void vd_debounce_init(vd_debounce *d);
// raw: bit set = pressed now. Returns mask of keys whose stable state changed.
uint16_t vd_debounce_step(vd_debounce *d, uint16_t raw, uint32_t now_ms);

// command handling that needs no hardware; returns true if it filled a reply
typedef struct {
    vd_keymap *map;
    bool dirty;        // keymap changed and not saved
    uint8_t led_mode;
} vd_state;
bool vd_handle(vd_state *s, const uint8_t *in, uint8_t *out);
