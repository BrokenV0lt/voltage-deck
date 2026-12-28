// USB descriptors: one device named "Voltage Deck" with two HID interfaces and MIDI.
//   0: keys    keyboard (report 1) + media/consumer (report 2)
//   1: link    vendor raw HID, usage page 0xFF60, 64-byte in/out (the app talks to the deck here)
//   2+3: MIDI  a standard USB MIDI port, so music software needs no driver
#include <string.h>
#include "pico/unique_id.h"
#include "tusb.h"
#include "vd_protocol.h"

// USB IDs. 1209:0001 is the pid.codes *test* ID, fine for your own decks but not for decks you sell.
// When you have your own ID (e.g. a PID under Raspberry Pi's VID 0x2E8A), build with
//   cmake -DVD_VID=0x2E8A -DVD_PID=0x....
// The app finds decks by name and by the link's usage page, so changing the ID needs no app change.
#ifndef VD_VID
#define VD_VID 0x1209
#endif
#ifndef VD_PID
#define VD_PID 0x0001
#endif

enum { ITF_KEYS = 0, ITF_LINK = 1, ITF_MIDI = 2, ITF_MIDI_STREAMING = 3, ITF_TOTAL };
enum { REPORT_KEYBOARD = 1, REPORT_CONSUMER = 2 };

static const tusb_desc_device_t device = {
    .bLength = sizeof(tusb_desc_device_t),
    .bDescriptorType = TUSB_DESC_DEVICE,
    .bcdUSB = 0x0200,
    .bDeviceClass = 0,
    .bDeviceSubClass = 0,
    .bDeviceProtocol = 0,
    .bMaxPacketSize0 = CFG_TUD_ENDPOINT0_SIZE,
    .idVendor = VD_VID,
    .idProduct = VD_PID,
    .bcdDevice = (VD_FW_MAJOR << 8) | VD_FW_MINOR,
    .iManufacturer = 1,
    .iProduct = 2,
    .iSerialNumber = 3,
    .bNumConfigurations = 1,
};

const uint8_t *tud_descriptor_device_cb(void) { return (const uint8_t *)&device; }

static const uint8_t keys_report[] = {
    TUD_HID_REPORT_DESC_KEYBOARD(HID_REPORT_ID(REPORT_KEYBOARD)),
    TUD_HID_REPORT_DESC_CONSUMER(HID_REPORT_ID(REPORT_CONSUMER)),
};

static const uint8_t link_report[] = {
    HID_USAGE_PAGE_N(0xFF60, 2),
    HID_USAGE(0x61),
    HID_COLLECTION(HID_COLLECTION_APPLICATION),
        HID_USAGE(0x62),
        HID_LOGICAL_MIN(0x00),
        HID_LOGICAL_MAX_N(0xFF, 2),
        HID_REPORT_SIZE(8),
        HID_REPORT_COUNT(VD_REPORT),
        HID_INPUT(HID_DATA | HID_VARIABLE | HID_ABSOLUTE),
        HID_USAGE(0x63),
        HID_LOGICAL_MIN(0x00),
        HID_LOGICAL_MAX_N(0xFF, 2),
        HID_REPORT_SIZE(8),
        HID_REPORT_COUNT(VD_REPORT),
        HID_OUTPUT(HID_DATA | HID_VARIABLE | HID_ABSOLUTE | HID_NON_VOLATILE),
    HID_COLLECTION_END,
};

const uint8_t *tud_hid_descriptor_report_cb(uint8_t instance) {
    return instance == ITF_KEYS ? keys_report : link_report;
}

#define EP_KEYS_IN 0x81
#define EP_LINK_OUT 0x02
#define EP_LINK_IN 0x82
#define EP_MIDI_OUT 0x03
#define EP_MIDI_IN 0x83
#define CONFIG_LEN (TUD_CONFIG_DESC_LEN + TUD_HID_DESC_LEN + TUD_HID_INOUT_DESC_LEN + TUD_MIDI_DESC_LEN)

static const uint8_t config[] = {
    TUD_CONFIG_DESCRIPTOR(1, ITF_TOTAL, 0, CONFIG_LEN, TUSB_DESC_CONFIG_ATT_REMOTE_WAKEUP, 100),
    TUD_HID_DESCRIPTOR(ITF_KEYS, 4, HID_ITF_PROTOCOL_NONE, sizeof(keys_report), EP_KEYS_IN, 16, 1),
    TUD_HID_INOUT_DESCRIPTOR(ITF_LINK, 5, HID_ITF_PROTOCOL_NONE, sizeof(link_report), EP_LINK_OUT, EP_LINK_IN, VD_REPORT, 1),
    TUD_MIDI_DESCRIPTOR(ITF_MIDI, 6, EP_MIDI_OUT, EP_MIDI_IN, 64),
};

const uint8_t *tud_descriptor_configuration_cb(uint8_t index) {
    (void)index;
    return config;
}

static const char *strings[] = {
    NULL,               // 0: language (handled below)
    "BrokenV0lt",       // 1: manufacturer
    "Voltage Deck",     // 2: product (what Windows Settings shows)
    NULL,               // 3: serial = the board's unique ID
    "Voltage Deck keys",
    "Voltage Deck link",
    "Voltage Deck MIDI",
};

static uint16_t str_buf[40];

const uint16_t *tud_descriptor_string_cb(uint8_t index, uint16_t langid) {
    (void)langid;
    char serial[2 * PICO_UNIQUE_BOARD_ID_SIZE_BYTES + 1];
    const char *s;
    uint8_t n;
    if (index == 0) {
        str_buf[1] = 0x0409;
        n = 1;
    } else {
        if (index >= sizeof strings / sizeof strings[0]) return NULL;
        s = strings[index];
        if (index == 3) {
            pico_get_unique_board_id_string(serial, sizeof serial);
            s = serial;
        }
        n = (uint8_t)strlen(s);
        if (n > 39) n = 39;
        for (uint8_t i = 0; i < n; i++) str_buf[1 + i] = (uint8_t)s[i];
    }
    str_buf[0] = (uint16_t)((TUSB_DESC_STRING << 8) | (2 * n + 2));
    return str_buf;
}
