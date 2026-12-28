#pragma once

#define CFG_TUSB_RHPORT0_MODE OPT_MODE_DEVICE
#define CFG_TUD_ENABLED 1
#define CFG_TUD_ENDPOINT0_SIZE 64

#define CFG_TUD_HID 2          // keys (keyboard + media) and the app link
#define CFG_TUD_CDC 0          // no serial port
#define CFG_TUD_MSC 0          // no drive
#define CFG_TUD_MIDI 1         // music software sees the deck as a MIDI controller
#define CFG_TUD_VENDOR 0

#define CFG_TUD_HID_EP_BUFSIZE 64
#define CFG_TUD_MIDI_RX_BUFSIZE 64
#define CFG_TUD_MIDI_TX_BUFSIZE 64
