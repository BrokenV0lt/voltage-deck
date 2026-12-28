package main

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// The app's side of the Voltage firmware link (raw HID, 64-byte reports). Mirrors voltfw/src/vd_protocol.h.

const (
	vdProto       = 1
	vdReport      = 64
	vdCmdHello    = 0x01
	vdCmdPing     = 0x02
	vdCmdSetKey   = 0x03
	vdCmdGetKey   = 0x04
	vdCmdSave     = 0x05
	vdCmdLED      = 0x06
	vdCmdBootsel  = 0x07
	vdCmdBye      = 0x08
	vdCmdState    = 0x09
	vdCmdMidi     = 0x0A // firmware 2.1
	vdAck         = 0x80
	vdEvtKey      = 0x40
	vdKeySignal   = 0
	vdKeyNone     = 1
	vdKeyKeyboard = 2
	vdKeyConsumer = 3
	vdKeyMidi     = 4 // firmware 2.1
	vdMidiMax     = 20

	VoltageFirmwareVersion = "2.1" // the firmware embedded in this app
	vdLinkUsagePage        = 0xFF60
	vdLinkUsage            = 0x61
)

// FirmwareInfo is what the deck says about itself (HELLO).
type FirmwareInfo struct {
	Proto, Major, Minor int
	Chip                string // "RP2040" or "RP2350"
	Keys                int
	UID                 string
	Board               string // the Pico SDK board name it was built for
	HasLED              bool
}

func (f FirmwareInfo) Version() string { return fmt.Sprintf("%d.%d", f.Major, f.Minor) }

// KeyEvent is a press or release from the deck.
type KeyEvent struct {
	Key  int
	Down bool
	Ms   uint32
	Held uint16
}

// VDEntry is a key's standalone action, kept in the deck's flash for when the app isn't running.
type VDEntry struct {
	Type  byte
	Mods  byte
	Codes [4]byte
	Usage uint16
}

func vdCmd(cmd, seq byte, args ...byte) []byte {
	b := make([]byte, vdReport)
	b[0], b[1] = cmd, seq
	copy(b[2:], args)
	return b
}

func (e VDEntry) bytes() []byte {
	b := []byte{e.Type, e.Mods, e.Codes[0], e.Codes[1], e.Codes[2], e.Codes[3], 0, 0}
	binary.LittleEndian.PutUint16(b[6:], e.Usage)
	return b
}

func parseVDEntry(b []byte) VDEntry {
	var e VDEntry
	e.Type, e.Mods = b[0], b[1]
	copy(e.Codes[:], b[2:6])
	e.Usage = binary.LittleEndian.Uint16(b[6:8])
	return e
}

// ParseHello reads the deck's HELLO reply.
func ParseHello(b []byte) (FirmwareInfo, error) {
	if len(b) < vdReport || b[0] != vdCmdHello|vdAck || b[2] != 0 {
		return FirmwareInfo{}, errors.New("not a Voltage firmware reply")
	}
	f := FirmwareInfo{Proto: int(b[3]), Major: int(b[4]), Minor: int(b[5]), Keys: int(b[7]), HasLED: b[48] != 0}
	switch b[6] {
	case 0x20:
		f.Chip = "RP2040"
	case 0x35:
		f.Chip = "RP2350"
	default:
		f.Chip = "unknown"
	}
	f.UID = strings.ToUpper(hex.EncodeToString(b[8:16]))
	name := b[16:48]
	if i := strings.IndexByte(string(name), 0); i >= 0 {
		name = name[:i]
	}
	f.Board = cleanToken(string(name), 32)
	return f, nil
}

// ParseKeyEvent reads a press/release report.
func ParseKeyEvent(b []byte) (KeyEvent, bool) {
	if len(b) < 10 || b[0] != vdEvtKey || int(b[2]) >= NumKeys {
		return KeyEvent{}, false
	}
	return KeyEvent{Key: int(b[2]), Down: b[3] == 1, Ms: binary.LittleEndian.Uint32(b[4:8]), Held: binary.LittleEndian.Uint16(b[8:10])}, true
}

var hidKeyCodes = func() map[string]byte {
	m := map[string]byte{"ENTER": 0x28, "ESC": 0x29, "BACKSPACE": 0x2A, "TAB": 0x2B, "SPACE": 0x2C, "MINUS": 0x2D,
		"EQUAL": 0x2E, "LBRACKET": 0x2F, "RBRACKET": 0x30, "BACKSLASH": 0x31, "SEMICOLON": 0x33, "QUOTE": 0x34,
		"GRAVE": 0x35, "COMMA": 0x36, "PERIOD": 0x37, "SLASH": 0x38, "CAPSLOCK": 0x39, "PRINTSCREEN": 0x46,
		"SCROLLLOCK": 0x47, "PAUSE": 0x48, "INSERT": 0x49, "HOME": 0x4A, "PAGEUP": 0x4B, "DELETE": 0x4C, "END": 0x4D,
		"PAGEDOWN": 0x4E, "RIGHT": 0x4F, "LEFT": 0x50, "DOWN": 0x51, "UP": 0x52, "MENU": 0x65,
		"NUM0": 0x62, "NUM1": 0x59, "NUM2": 0x5A, "NUM3": 0x5B, "NUM4": 0x5C, "NUM5": 0x5D, "NUM6": 0x5E,
		"NUM7": 0x5F, "NUM8": 0x60, "NUM9": 0x61, "NUMPLUS": 0x57, "NUMMINUS": 0x56, "NUMSTAR": 0x55,
		"NUMSLASH": 0x54, "NUMENTER": 0x58, "NUMLOCK": 0x53, "NUMPERIOD": 0x63, "0": 0x27}
	for i := 0; i < 26; i++ {
		m[string(rune('A'+i))] = byte(0x04 + i)
	}
	for i := 1; i <= 9; i++ {
		m[fmt.Sprint(i)] = byte(0x1D + i)
	}
	for i := 1; i <= 12; i++ {
		m[fmt.Sprintf("F%d", i)] = byte(0x39 + i)
	}
	for i := 13; i <= 24; i++ {
		m[fmt.Sprintf("F%d", i)] = byte(0x68 + i - 13)
	}
	return m
}()

var hidMods = map[string]byte{"CTRL": 0x01, "SHIFT": 0x02, "ALT": 0x04, "WIN": 0x08, "RCTRL": 0x10, "RSHIFT": 0x20, "RALT": 0x40, "RWIN": 0x80}
var hidMedia = map[string]uint16{"PLAY_PAUSE": 0xCD, "NEXT": 0xB5, "PREV": 0xB6, "STOP": 0xB7, "MUTE": 0xE2, "VOL_UP": 0xE9, "VOL_DOWN": 0xEA}

// StandaloneEntry is what a key should do on the deck by itself (app closed): its hotkey or media key
// if it has one, otherwise the signal the app listens for.
func StandaloneEntry(k *Key) VDEntry {
	if k == nil || k.Action == nil {
		return VDEntry{Type: vdKeySignal}
	}
	a := k.Action
	switch a.Type {
	case "hotkey", "kbd":
		var e VDEntry
		n := 0
		for _, name := range a.Keys {
			if m, ok := hidMods[name]; ok {
				e.Mods |= m
			} else if c, ok := hidKeyCodes[name]; ok && n < 4 {
				e.Codes[n] = c
				n++
			}
		}
		if e.Mods != 0 || n > 0 {
			e.Type = vdKeyKeyboard
			return e
		}
	case "media":
		if u, ok := hidMedia[a.Code]; ok {
			return VDEntry{Type: vdKeyConsumer, Usage: u}
		}
	case "midi": // a control switch works as a button here: the deck by itself doesn't remember on and off
		on, _ := midiMessages(a)
		return VDEntry{Type: vdKeyMidi, Codes: [4]byte{on[0], on[1], on[2]}}
	case "none":
		return VDEntry{Type: vdKeyNone}
	}
	return VDEntry{Type: vdKeySignal}
}

// IsDeckProduct says whether a HID product string is the deck's. Windows reports a composite device's
// interface names ("Voltage Deck keys", "Voltage Deck link") rather than the device name, so accept those too.
func IsDeckProduct(s string) bool {
	s = strings.ToLower(strings.TrimSpace(s))
	return s == "voltage deck" || strings.HasPrefix(s, "voltage deck ")
}
