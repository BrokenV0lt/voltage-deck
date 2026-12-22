//go:build windows

package main

// Deck drive detection/setup, start-with-Windows, foreground app detection, file dialogs.

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

//go:embed firmware_boot.py
var firmwareBoot string

//go:embed firmware_code.py
var firmwareCode string

type DeckState int

const (
	DeckMissing DeckState = iota
	DeckNeedsSetup
	DeckReady
	DeckInstallMode // board in bootloader mode: CircuitPython not installed yet
)

// scanDrives finds the deck's CircuitPython drive and any RP2040/RP2350 board waiting in setup (bootloader) mode.
func scanDrives() (circuitpy, bootRoot, bootLabel string) {
	buf := make([]uint16, 512)
	n := call(pGetLogicalDriveStringsW, uintptr(len(buf)), uintptr(unsafe.Pointer(&buf[0])))
	if n == 0 {
		return
	}
	start := 0
	for i := 0; i < int(n); i++ {
		if buf[i] != 0 {
			continue
		}
		root := syscall.UTF16ToString(buf[start:i])
		start = i + 1
		if root == "" {
			continue
		}
		t := call(pGetDriveTypeW, wptr(root))
		if t != 2 && t != 3 { // removable or fixed
			continue
		}
		label := make([]uint16, 64)
		if call(pGetVolumeInformationW, wptr(root), uintptr(unsafe.Pointer(&label[0])), 64, 0, 0, 0, 0, 0) == 0 {
			continue
		}
		l := syscall.UTF16ToString(label)
		switch {
		case strings.EqualFold(l, "CIRCUITPY") && circuitpy == "":
			circuitpy = root
		case IsBootloaderVolume(l) && bootRoot == "":
			bootRoot, bootLabel = root, l
		}
	}
	return
}

func findDeckDrive() string {
	d, _, _ := scanDrives()
	return d
}

// readBoard works out which board is connected (CircuitPython drive first, then a board in setup mode).
func readBoard(circuitpy, bootRoot, bootLabel string, picks map[string]string) (BoardInfo, bool) {
	if circuitpy != "" {
		if b, err := os.ReadFile(filepath.Join(circuitpy, "boot_out.txt")); err == nil && len(b) < 64<<10 {
			return ApplyPick(ParseBootOut(string(b)), picks), true
		}
		return BoardInfo{Model: BoardModel{Name: "Pico-type board", Chip: "RP2040/RP2350"}}, true
	}
	if bootRoot != "" {
		b, _ := os.ReadFile(filepath.Join(bootRoot, "INFO_UF2.TXT"))
		if len(b) > 64<<10 {
			b = b[:64<<10]
		}
		return ParseInfoUF2(string(b), bootLabel), true
	}
	return BoardInfo{}, false
}

// installUF2 copies a CircuitPython .uf2 onto a board in setup mode (the board then restarts as CIRCUITPY).
func installUF2(bootRoot, uf2 string) error {
	data, err := os.ReadFile(uf2)
	if err != nil {
		return err
	}
	return installUF2Bytes(bootRoot, filepath.Base(uf2), data)
}

// installUF2Bytes copies firmware onto a bootloader drive; the board restarts into it by itself.
func installUF2Bytes(bootRoot, name string, data []byte) error {
	if len(data) < 512 || string(data[:4]) != "UF2\n" {
		return fmt.Errorf("that file isn't a .uf2 firmware file")
	}
	if len(data) > 32<<20 {
		return fmt.Errorf("that file is too big to be CircuitPython")
	}
	return os.WriteFile(filepath.Join(bootRoot, name), data, 0o644)
}

// DeckSnapshot is one look at what's plugged in.
type DeckSnapshot struct {
	State  DeckState
	Drive  string // CIRCUITPY drive (maintenance / first setup) or bootloader drive (install mode)
	Hidden bool   // connected as a plain keyboard with the drive hidden (normal use)
	Board  BoardInfo
	Seen   bool // Board was read from the board's own files just now
}

const BootMarker = "Voltage Deck boot.py"

func pollDeck(picks map[string]string) DeckSnapshot {
	cp, boot, label := scanDrives()
	if cp != "" {
		snap := DeckSnapshot{Drive: cp, State: DeckNeedsSetup}
		code, _ := os.ReadFile(filepath.Join(cp, "code.py"))
		keys, _ := os.ReadFile(filepath.Join(cp, "keys.json"))
		bootpy, _ := os.ReadFile(filepath.Join(cp, "boot.py"))
		if HasFirmwareMarker(code) && IsPCModeKeysJSON(keys) && strings.Contains(string(bootpy), BootMarker) {
			snap.State = DeckReady
		}
		snap.Board, snap.Seen = readBoard(cp, "", "", picks)
		return snap
	}
	if linkUp() { // Voltage firmware: the app is talking to it directly
		return DeckSnapshot{State: DeckReady, Hidden: true, Board: BoardFromFirmware(linkInfo(), picks), Seen: true}
	}
	if voltageDeckHID() {
		return DeckSnapshot{State: DeckReady, Hidden: true}
	}
	if boot != "" {
		b, _ := readBoard("", boot, label, picks)
		return DeckSnapshot{State: DeckInstallMode, Drive: boot, Board: b, Seen: true}
	}
	return DeckSnapshot{State: DeckMissing}
}

func deckStatus() (DeckState, string) {
	s := pollDeck(nil)
	return s.State, s.Drive
}

func setupDeck(drive string, labels []string) error {
	cp := filepath.Join(drive, "code.py")
	old, _ := os.ReadFile(cp)
	if len(old) > 0 && !HasFirmwareMarker(old) {
		os.WriteFile(filepath.Join(drive, "code_old_backup.py"), old, 0o644)
	}
	// boot.py first: it hides the drive and names the deck "Voltage Deck" from the next restart on
	bp := filepath.Join(drive, "boot.py")
	oldBoot, _ := os.ReadFile(bp)
	if len(oldBoot) > 0 && !strings.Contains(string(oldBoot), BootMarker) {
		os.WriteFile(filepath.Join(drive, "boot_old_backup.py"), oldBoot, 0o644)
	}
	if string(oldBoot) != firmwareBoot {
		if err := os.WriteFile(bp, []byte(firmwareBoot), 0o644); err != nil {
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(drive, "keys.json"), DeckKeysJSON(labels), 0o644); err != nil {
		return err
	}
	if !HasFirmwareMarker(old) || string(old) != firmwareCode {
		if err := os.WriteFile(cp, []byte(firmwareCode), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// ---------- start with Windows ----------

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`
const HKEY_CURRENT_USER = 0x80000001

func exePath() string {
	buf := make([]uint16, 1024)
	call(pGetModuleFileNameW, 0, uintptr(unsafe.Pointer(&buf[0])), 1024)
	return syscall.UTF16ToString(buf)
}

func setStartWithWindows(on bool) error {
	var hk uintptr
	if r := call(pRegOpenKeyExW, HKEY_CURRENT_USER, wptr(runKey), 0, 0x20006 /*KEY_WRITE*/, uintptr(unsafe.Pointer(&hk))); r != 0 {
		return syscall.Errno(r)
	}
	defer call(pRegCloseKey, hk)
	if on {
		v, _ := syscall.UTF16FromString(`"` + exePath() + `" --tray`)
		call(pRegSetValueExW, hk, wptr(AppName), 0, 1 /*REG_SZ*/, uintptr(unsafe.Pointer(&v[0])), uintptr(len(v)*2))
	} else {
		call(pRegDeleteValueW, hk, wptr(AppName))
	}
	return nil
}

// ---------- which app is in front ----------

func processExe(pid uint32) string {
	h := call(pOpenProcess, 0x1000 /*QUERY_LIMITED_INFORMATION*/, 0, uintptr(pid))
	if h == 0 {
		return ""
	}
	defer call(pCloseHandle, h)
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	if call(pQueryFullProcessImageNameW, h, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n))) == 0 {
		return ""
	}
	return strings.ToLower(base(syscall.UTF16ToString(buf[:n])))
}

func foregroundExe() string {
	w := call(pGetForegroundWindow)
	if w == 0 {
		return ""
	}
	var pid uint32
	call(pGetWindowThreadProcessId, w, uintptr(unsafe.Pointer(&pid)))
	if pid == uint32(call(pGetCurrentProcessId)) {
		return "self"
	}
	return processExe(pid)
}

var enumResult map[string]bool
var enumCB = syscall.NewCallback(func(h, l uintptr) uintptr {
	if call(pIsWindowVisible, h) != 0 && call(pGetWindowTextLengthW, h) > 0 {
		var pid uint32
		call(pGetWindowThreadProcessId, h, uintptr(unsafe.Pointer(&pid)))
		if e := processExe(pid); e != "" && e != "explorer.exe" && e != "textinputhost.exe" && e != "applicationframehost.exe" {
			enumResult[e] = true
		}
	}
	return 1
})

func runningApps() []string {
	enumResult = map[string]bool{}
	call(pEnumWindows, enumCB, 0)
	out := []string{}
	self := strings.ToLower(base(exePath()))
	for k := range enumResult {
		if k != self {
			out = append(out, k)
		}
	}
	sortStrings(out)
	return out
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// ---------- file dialogs ----------

func fileDialog(owner uintptr, save bool, title, filter, defExt, initial string) string {
	buf := make([]uint16, 1024)
	if initial != "" {
		copy(buf, syscall.StringToUTF16(initial))
	}
	f := utf16Filter(filter)
	ofn := OPENFILENAME{HwndOwner: owner, LpstrFilter: &f[0], LpstrFile: &buf[0], NMaxFile: uint32(len(buf)), LpstrTitle: wstr(title)}
	ofn.LStructSize = uint32(unsafe.Sizeof(ofn))
	ofn.Flags = 0x00080000 | 0x00000008 // EXPLORER | NOCHANGEDIR
	if defExt != "" {
		ofn.LpstrDefExt = wstr(defExt)
	}
	var ok uintptr
	if save {
		ofn.Flags |= 0x2 // OVERWRITEPROMPT
		modal(func() { ok = call(pGetSaveFileNameW, uintptr(unsafe.Pointer(&ofn))) })
	} else {
		ofn.Flags |= 0x1000 // FILEMUSTEXIST
		modal(func() { ok = call(pGetOpenFileNameW, uintptr(unsafe.Pointer(&ofn))) })
	}
	if ok == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf)
}

// fileDialogMulti lets the user pick several files at once.
func fileDialogMulti(owner uintptr, title, filter string) []string {
	buf := make([]uint16, 32<<10)
	f := utf16Filter(filter)
	ofn := OPENFILENAME{HwndOwner: owner, LpstrFilter: &f[0], LpstrFile: &buf[0], NMaxFile: uint32(len(buf)), LpstrTitle: wstr(title)}
	ofn.LStructSize = uint32(unsafe.Sizeof(ofn))
	ofn.Flags = 0x00080000 | 0x00000008 | 0x1000 | 0x200 // EXPLORER | NOCHANGEDIR | FILEMUSTEXIST | ALLOWMULTISELECT
	var ok uintptr
	modal(func() { ok = call(pGetOpenFileNameW, uintptr(unsafe.Pointer(&ofn))) })
	if ok == 0 {
		return nil
	}
	// one file: "C:\dir\a.mp3"; several: "C:\dir" 0 "a.mp3" 0 "b.mp3" 0 0
	var parts []string
	start := 0
	for i, c := range buf {
		if c == 0 {
			if i == start {
				break
			}
			parts = append(parts, syscall.UTF16ToString(buf[start:i]))
			start = i + 1
		}
	}
	if len(parts) == 1 {
		return parts
	}
	out := []string{}
	for _, n := range parts[1:] {
		out = append(out, filepath.Join(parts[0], n))
	}
	return out
}

// "Name|*.ext;*.ext2|Name2|*.*" -> double-null-terminated UTF-16
func utf16Filter(f string) []uint16 {
	parts := strings.Split(f, "|")
	out := []uint16{}
	for _, p := range parts {
		out = append(out, syscall.StringToUTF16(p)...)
	}
	return append(out, 0)
}
