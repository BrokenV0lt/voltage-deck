package main

// Board recognition: works out which Pico-style board is in a deck from the files the board itself puts on
// its USB drive — CircuitPython's boot_out.txt, or the bootloader's INFO_UF2.TXT when it's waiting for setup.

import (
	"bufio"
	"strings"
)

type BoardModel struct {
	ID        string // CircuitPython board ID (or our own pick-list ID)
	Name      string
	Chip      string // RP2040 | RP2350
	Connector string // micro-USB | USB-C
	Page      string // circuitpython.org board page for the right firmware
}

// KnownBoards are recognized automatically. All share the Pico's pin layout, so the deck works with any of them.
var KnownBoards = []BoardModel{
	{"raspberry_pi_pico", "Raspberry Pi Pico", "RP2040", "micro-USB", "raspberry_pi_pico"},
	{"raspberry_pi_pico_w", "Raspberry Pi Pico W", "RP2040", "micro-USB", "raspberry_pi_pico_w"},
	{"raspberry_pi_pico2", "Raspberry Pi Pico 2", "RP2350", "micro-USB", "raspberry_pi_pico2"},
	{"raspberry_pi_pico2_w", "Raspberry Pi Pico 2 W", "RP2350", "micro-USB", "raspberry_pi_pico2_w"},
	{"waveshare_rp2040_plus_4mb", "Waveshare RP2040-Plus", "RP2040", "USB-C", "waveshare_rp2040_plus_4mb"},
	{"waveshare_rp2040_plus_16mb", "Waveshare RP2040-Plus (16 MB)", "RP2040", "USB-C", "waveshare_rp2040_plus_16mb"},
	{"vcc_gnd_yd_rp2040", "YD-RP2040", "RP2040", "USB-C", "vcc_gnd_yd_rp2040"},
	{"pimoroni_pico_plus2", "Pimoroni Pico Plus 2", "RP2350", "USB-C", "pimoroni_pico_plus2"},
	{"voltage_pico", "Voltage Pico", "RP2350", "USB-C", "raspberry_pi_pico2"},
}

// PickableBoards are offered under Settings → Deck → "This board is", for boards that run another board's
// firmware (e.g. a USB-C Pico clone running the Pico build looks exactly like a Pico from the PC).
var PickableBoards = []BoardModel{
	KnownBoards[0], KnownBoards[2],
	{"usbc_rp2040_clone", "USB-C RP2040 Pico board", "RP2040", "USB-C", "raspberry_pi_pico"},
	{"usbc_rp2350_clone", "USB-C RP2350 Pico board", "RP2350", "USB-C", "raspberry_pi_pico2"},
	KnownBoards[8],
}

func FindBoard(id string) (BoardModel, bool) {
	for _, list := range [][]BoardModel{KnownBoards, PickableBoards} {
		for _, b := range list {
			if b.ID == id {
				return b, true
			}
		}
	}
	return BoardModel{}, false
}

// BoardInfo is what the app knows about the board in the connected deck.
type BoardInfo struct {
	Model       BoardModel
	Detected    bool   // Model came from the board itself (not a guess or a user pick)
	Picked      bool   // the user said what this board is
	CircuitPy   string // CircuitPython version, e.g. "9.2.1"
	UID         string // unique per board (lets the app remember a user's pick)
	RawName     string // the board name as the firmware reports it
	InstallMode bool   // bootloader drive (RPI-RP2 / RP2350) — no CircuitPython yet
	Firmware    string // "Voltage 2.0" when the deck runs Voltage firmware
}

// BoardFromFirmware describes the board a deck running Voltage firmware is on.
func BoardFromFirmware(fw FirmwareInfo, picks map[string]string) BoardInfo {
	id := "raspberry_pi_pico"
	if fw.Chip == "RP2350" || fw.Board == "pico2" {
		id = "raspberry_pi_pico2"
	}
	m, _ := FindBoard(id)
	b := BoardInfo{Model: m, Detected: true, UID: cleanToken(fw.UID, 32), RawName: fw.Board, Firmware: "Voltage " + fw.Version()}
	return ApplyPick(b, picks)
}

// ParseBootOut reads CircuitPython's boot_out.txt, e.g.
//
//	Adafruit CircuitPython 9.2.1 on 2024-11-20; Raspberry Pi Pico 2 with rp2350a
//	Board ID:raspberry_pi_pico2
//	UID:E6614C311B4A8C2B
func ParseBootOut(text string) BoardInfo {
	var bi BoardInfo
	sc := bufio.NewScanner(strings.NewReader(text))
	id, chip := "", ""
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case strings.Contains(line, "CircuitPython") && strings.Contains(line, ";"):
			f := strings.Fields(line)
			for i, w := range f {
				if w == "CircuitPython" && i+1 < len(f) {
					bi.CircuitPy = f[i+1]
				}
			}
			desc := strings.TrimSpace(line[strings.Index(line, ";")+1:])
			if k := strings.LastIndex(strings.ToLower(desc), " with "); k >= 0 {
				bi.RawName = strings.TrimSpace(desc[:k])
				chip = strings.ToUpper(strings.TrimSpace(desc[k+6:]))
			} else {
				bi.RawName = desc
			}
		case strings.HasPrefix(line, "Board ID:"):
			id = strings.TrimSpace(strings.TrimPrefix(line, "Board ID:"))
		case strings.HasPrefix(line, "UID:"):
			bi.UID = strings.TrimSpace(strings.TrimPrefix(line, "UID:"))
		}
	}
	// everything below came from a file on a USB device: keep it short and plain
	id = cleanToken(id, 64)
	bi.UID = cleanToken(bi.UID, 32)
	bi.CircuitPy = cleanToken(bi.CircuitPy, 24)
	bi.RawName = cleanText(bi.RawName, 64)
	if m, ok := FindBoard(id); ok {
		bi.Model, bi.Detected = m, true
		return bi
	}
	// an RP2040/RP2350 board we don't have in the list: still useful to show
	name := bi.RawName
	if name == "" {
		name = "Unknown board"
	}
	c := "RP2040"
	if strings.HasPrefix(chip, "RP2350") {
		c = "RP2350"
	} else if chip != "" && !strings.HasPrefix(chip, "RP2040") {
		c = chip
	}
	bi.Model = BoardModel{ID: id, Name: name, Chip: c, Connector: "", Page: id}
	bi.Detected = id != ""
	return bi
}

// ParseInfoUF2 reads the bootloader's INFO_UF2.TXT (board waiting for CircuitPython to be installed).
func ParseInfoUF2(text, volume string) BoardInfo {
	bi := BoardInfo{InstallMode: true}
	low := strings.ToLower(text + " " + volume)
	if strings.Contains(low, "rp2350") {
		bi.Model = BoardModel{ID: "", Name: "RP2350 board (Pico 2 type)", Chip: "RP2350", Page: "raspberry_pi_pico2"}
	} else {
		bi.Model = BoardModel{ID: "", Name: "RP2040 board (Pico type)", Chip: "RP2040", Page: "raspberry_pi_pico"}
	}
	return bi
}

// IsBootloaderVolume reports whether a drive label belongs to an RP2040/RP2350 board in setup (BOOTSEL) mode.
func IsBootloaderVolume(label string) bool {
	l := strings.ToUpper(strings.TrimSpace(label))
	return l == "RPI-RP2" || l == "RP2350"
}

// ApplyPick swaps in the model the user picked for this board's UID, if any.
func ApplyPick(bi BoardInfo, picks map[string]string) BoardInfo {
	if bi.UID == "" || picks == nil {
		return bi
	}
	if id, ok := picks[bi.UID]; ok {
		if m, ok := FindBoard(id); ok {
			bi.Model, bi.Picked = m, true
		}
	}
	return bi
}

// Short is a compact label for the header pill.
func (b BoardInfo) Short() string {
	n := b.Model.Name
	n = strings.TrimPrefix(n, "Raspberry Pi ")
	return n
}

// cleanToken keeps letters, digits, '_', '-' and '.', up to max characters (IDs, versions).
func cleanToken(s string, max int) string {
	var out []rune
	for _, r := range s {
		if len(out) >= max {
			break
		}
		if r == '_' || r == '-' || r == '.' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			out = append(out, r)
		}
	}
	return string(out)
}

// cleanText drops control characters and limits length (board names shown in the app).
func cleanText(s string, max int) string {
	var out []rune
	for _, r := range s {
		if len(out) >= max {
			break
		}
		if r >= 32 && r != 127 {
			out = append(out, r)
		}
	}
	return strings.TrimSpace(string(out))
}
