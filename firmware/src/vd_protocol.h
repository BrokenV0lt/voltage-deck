// Voltage Deck firmware <-> app protocol (raw HID, 64-byte reports, no report ID).
// The same numbers are in the app (vdlink.go). Bump VD_PROTO when anything here changes meaning.
#pragma once

#define VD_PROTO 1
#define VD_FW_MAJOR 2
#define VD_FW_MINOR 1   // 2.1: MIDI

#define VD_NUM_KEYS 12
#define VD_REPORT 64

// host -> deck
#define VD_CMD_HELLO 0x01      // reply: VD_REP_INFO
#define VD_CMD_PING 0x02       // keeps the app "connected" (deck sends raw events, not key signals)
#define VD_CMD_SET_KEY 0x03    // [2]=key [3..]=entry (see vd_entry)
#define VD_CMD_GET_KEY 0x04    // [2]=key
#define VD_CMD_SAVE 0x05       // write the standalone keymap to flash
#define VD_CMD_LED 0x06        // [2]=0 auto (blink on press), 1 off, 2 on
#define VD_CMD_BOOTSEL 0x07    // reboot into the USB bootloader (firmware update)
#define VD_CMD_BYE 0x08        // the app is closing: go back to standalone keys right away
#define VD_CMD_STATE 0x09      // reply: pressed-key mask
#define VD_CMD_MIDI 0x0A       // (2.1) [2]=count (1..20) [3..]=3-byte MIDI messages to send to the PC, in order
#define VD_MIDI_MAX 20

// deck -> host
#define VD_REP_ACK 0x80        // reply to a command: [0]=cmd|0x80 [1]=seq [2]=status
#define VD_EVT_KEY 0x40        // [1]=0 [2]=key [3]=1 down / 0 up [4..7]=ms (LE) [8..9]=pressed mask (LE)

#define VD_OK 0
#define VD_ERR_ARG 1
#define VD_ERR_CMD 2
#define VD_ERR_FLASH 3

// one key's standalone action (used when the app isn't running)
#define VD_KEY_SIGNAL 0        // Ctrl+Alt+Shift+F13..F24 (what Voltage Deck 1.x listens for)
#define VD_KEY_NONE 1
#define VD_KEY_KEYBOARD 2      // mods + up to 4 HID key codes, held while the key is held
#define VD_KEY_CONSUMER 3      // a media/consumer usage, held while the key is held
#define VD_KEY_MIDI 4          // (2.1) codes[0..2] = the MIDI message on press (note on or control change); release ends it

// how long without a ping before the deck goes back to standalone keys
#define VD_HOST_TIMEOUT_MS 3000
