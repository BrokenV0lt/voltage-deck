//go:build windows

package main

// Doing things on the PC: key presses, typing, media keys, apps, websites, sounds.

import (
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unsafe"
)

const (
	KEYEVENTF_EXTENDEDKEY = 0x1
	KEYEVENTF_KEYUP       = 0x2
	KEYEVENTF_UNICODE     = 0x4
)

var vkByName = func() map[string]uint16 {
	m := map[string]uint16{
		"CTRL": 0xA2, "SHIFT": 0xA0, "ALT": 0xA4, "WIN": 0x5B,
		"ENTER": 0x0D, "ESC": 0x1B, "BACKSPACE": 0x08, "TAB": 0x09, "SPACE": 0x20, "DELETE": 0x2E, "INSERT": 0x2D,
		"HOME": 0x24, "END": 0x23, "PAGEUP": 0x21, "PAGEDOWN": 0x22, "UP": 0x26, "DOWN": 0x28, "LEFT": 0x25, "RIGHT": 0x27,
		"MINUS": 0xBD, "EQUAL": 0xBB, "LBRACKET": 0xDB, "RBRACKET": 0xDD, "BACKSLASH": 0xDC, "SEMICOLON": 0xBA,
		"QUOTE": 0xDE, "GRAVE": 0xC0, "COMMA": 0xBC, "PERIOD": 0xBE, "SLASH": 0xBF, "PRINTSCREEN": 0x2C,
		"SCROLLLOCK": 0x91, "PAUSE": 0x13, "CAPSLOCK": 0x14, "MENU": 0x5D,
		"NUMPLUS": 0x6B, "NUMMINUS": 0x6D, "NUMSTAR": 0x6A, "NUMSLASH": 0x6F, "NUMPERIOD": 0x6E,
	}
	for c := 'A'; c <= 'Z'; c++ {
		m[string(c)] = uint16(c)
	}
	for c := '0'; c <= '9'; c++ {
		m[string(c)] = uint16(c)
		m["NUM"+string(c)] = uint16(0x60 + (c - '0'))
	}
	for i := 1; i <= 24; i++ {
		m[fmt.Sprintf("F%d", i)] = uint16(0x6F + i)
	}
	return m
}()

// right-hand modifiers and keypad keys that only remaps use (kept apart so key recording's names stay unique)
var vkOnlyRemap = map[string]uint16{"RCTRL": 0xA3, "RSHIFT": 0xA1, "RALT": 0xA5, "RWIN": 0x5C, "NUMLOCK": 0x90, "NUMENTER": 0x0D}

// keyByName makes the press or release of a named key.
func keyByName(name string, up bool) (INPUT, bool) {
	name = strings.ToUpper(name)
	if v, ok := vkByName[name]; ok {
		return keyInput(v, up), true
	}
	v, ok := vkOnlyRemap[name]
	if !ok {
		return INPUT{}, false
	}
	in := keyInput(v, up)
	in.Ki.Flags |= KEYEVENTF_EXTENDEDKEY // tells Windows it's the right-hand or keypad one
	return in, true
}

var nameByVK = func() map[uint16]string {
	m := map[uint16]string{}
	for k, v := range vkByName {
		if k != "CTRL" && k != "SHIFT" && k != "ALT" && k != "WIN" {
			m[v] = k
		}
	}
	return m
}()

var extendedVK = map[uint16]bool{0x26: true, 0x28: true, 0x25: true, 0x27: true, 0x2D: true, 0x2E: true, 0x24: true, 0x23: true,
	0x21: true, 0x22: true, 0x6F: true, 0x5D: true, 0x5B: true, 0x2C: true}

var mediaVK = map[string]uint16{"PLAY_PAUSE": 0xB3, "NEXT": 0xB0, "PREV": 0xB1, "STOP": 0xB2, "MUTE": 0xAD, "VOL_DOWN": 0xAE, "VOL_UP": 0xAF}

func keyInput(vk uint16, up bool) INPUT {
	in := INPUT{Type: 1}
	in.Ki.Vk = vk
	in.Ki.Scan = uint16(call(pMapVirtualKeyW, uintptr(vk), 0))
	if up {
		in.Ki.Flags |= KEYEVENTF_KEYUP
	}
	if extendedVK[vk] || (vk >= 0xAD && vk <= 0xB3) {
		in.Ki.Flags |= KEYEVENTF_EXTENDEDKEY
	}
	return in
}

func sendInputs(ins []INPUT) {
	if len(ins) == 0 {
		return
	}
	call(pSendInput, uintptr(len(ins)), uintptr(unsafe.Pointer(&ins[0])), unsafe.Sizeof(ins[0]))
}

func keyHeld(vk uintptr) bool { return call(pGetAsyncKeyState, vk)&0x8000 != 0 }

// The deck holds Ctrl+Alt+Shift for a moment; wait for them to lift so they don't mix into our keys.
func waitModifiersUp() {
	for i := 0; i < 40; i++ {
		if !keyHeld(0x11) && !keyHeld(0x12) && !keyHeld(0x10) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func pressCombo(keys []string) {
	downs := keyInputs(keys, false)
	if len(downs) == 0 {
		return
	}
	sendInputs(downs)
	time.Sleep(60 * time.Millisecond) // long enough for apps that poll key state (OBS)
	ups := []INPUT{}
	for i := len(downs) - 1; i >= 0; i-- {
		downs[i].Ki.Flags |= KEYEVENTF_KEYUP
		ups = append(ups, downs[i])
	}
	sendInputs(ups)
}

// ---------- keyboard keys that stay down while the deck key is down ----------

var (
	kbHeld   HeldKeys
	kbRepeat int // changes whenever the repeating key changes, so an older timer stops
)

func keyInputs(names []string, up bool) []INPUT {
	var ins []INPUT
	for _, k := range names {
		if in, ok := keyByName(k, up); ok {
			ins = append(ins, in)
		}
	}
	return ins
}

// kbDown and kbUp run on the UI thread, straight from the deck's press and release, so notes start right away.
func (a *App) kbDown(i int, keys []string) {
	down := kbHeld.Press(i, keys)
	sendInputs(keyInputs(down, false))
	if n := len(down); n > 0 && !isModifier(down[n-1]) {
		kbRepeat++
		a.repeatKey(down[n-1], kbRepeat, 500*time.Millisecond)
	}
}

func (a *App) kbUp(i int) {
	if up := kbHeld.Release(i); len(up) > 0 {
		kbRepeat++
		sendInputs(keyInputs(up, true))
	}
}

func kbReleaseAll() {
	kbRepeat++
	sendInputs(keyInputs(kbHeld.ReleaseAll(), true))
}

// repeatKey repeats the last key pressed while it's held, like a keyboard does. FL Studio ignores repeats for notes.
func (a *App) repeatKey(name string, id int, wait time.Duration) {
	time.AfterFunc(wait, func() {
		a.later(func() {
			if id != kbRepeat {
				return
			}
			sendInputs(keyInputs([]string{name}, false))
			a.repeatKey(name, id, 33*time.Millisecond)
		})
	})
}

func typeText(s string, enter bool) {
	for _, r := range s {
		if r == '\n' {
			pressCombo([]string{"ENTER"})
			continue
		}
		if r == '\r' {
			continue
		}
		units := utf16.Encode([]rune{r})
		ins := []INPUT{}
		for _, u := range units {
			d := INPUT{Type: 1}
			d.Ki.Scan, d.Ki.Flags = u, KEYEVENTF_UNICODE
			ins = append(ins, d)
		}
		for _, u := range units {
			d := INPUT{Type: 1}
			d.Ki.Scan, d.Ki.Flags = u, KEYEVENTF_UNICODE|KEYEVENTF_KEYUP
			ins = append(ins, d)
		}
		sendInputs(ins)
		time.Sleep(4 * time.Millisecond)
	}
	if enter {
		time.Sleep(20 * time.Millisecond)
		pressCombo([]string{"ENTER"})
	}
}

func pressMedia(code string) {
	if code == "VOL_UP" || code == "VOL_DOWN" {
		pressVolume(code)
		return
	}
	sendMediaKey(code)
}

func sendMediaKey(code string) {
	if v, ok := mediaVK[code]; ok {
		sendInputs([]INPUT{keyInput(v, false)})
		time.Sleep(20 * time.Millisecond)
		sendInputs([]INPUT{keyInput(v, true)})
	}
}

// ---------- things that must run on the UI thread ----------

func shellOpen(target, args string) error {
	if strings.TrimSpace(target) == "" {
		return fmt.Errorf("nothing chosen to open")
	}
	var a uintptr
	if args != "" {
		a = wptr(args)
	}
	r := call(pShellExecuteW, app.hwnd, wptr("open"), wptr(target), a, 0, SW_SHOWNORMAL)
	if r <= 32 {
		return fmt.Errorf("Windows couldn't open %s", base(target))
	}
	return nil
}

var soundN int
var soundAliases []string

func mci(cmd string) uintptr { return call(pMciSendStringW, wptr(cmd), 0, 0, 0) }

func playSound(path string, volume int) error {
	if path == "" {
		return fmt.Errorf("no sound file chosen")
	}
	if strings.ContainsAny(path, "\"\r\n") { // would break out of the quoted MCI command
		return fmt.Errorf("that sound file path isn't valid")
	}
	soundN++
	alias := fmt.Sprintf("bvsnd%d", soundN)
	if r := mci(fmt.Sprintf(`open "%s" type mpegvideo alias %s`, path, alias)); r != 0 {
		return fmt.Errorf("couldn't play %s", base(path))
	}
	if volume <= 0 || volume > 100 {
		volume = 80
	}
	mci(fmt.Sprintf("setaudio %s volume to %d", alias, volume*10))
	mci("play " + alias)
	soundAliases = append(soundAliases, alias)
	if len(soundAliases) > 12 { // close old ones so we don't leak handles
		mci("close " + soundAliases[0])
		soundAliases = soundAliases[1:]
	}
	return nil
}

func stopAllSounds() {
	for _, a := range soundAliases {
		mci("close " + a)
	}
	soundAliases = nil
}

// ---------- runner ----------

var toggleMu sync.Mutex
var toggleSide = map[string]bool{}

// run executes an action. It runs on a worker goroutine; UI-thread work is handed over with app.uiDo.
func run(a *Action, where string, depth int) error {
	if a == nil || depth > 4 {
		return nil
	}
	switch a.Type {
	case "none":
	case "hotkey", "kbd": // kbd gets here only without a real press and release (Test, a click in the app, old firmware)
		waitModifiersUp()
		pressCombo(a.Keys)
	case "midi":
		return midiTap(a)
	case "text":
		waitModifiersUp()
		typeText(a.Text, a.Enter)
	case "media":
		waitModifiersUp()
		pressMedia(a.Code)
	case "launch":
		return app.uiDoErr(func() error { return shellOpen(a.Path, a.Args) })
	case "website":
		u, err := WebsiteURL(a.URL)
		if err != nil {
			return err
		}
		return app.uiDoErr(func() error { return shellOpen(u, "") })
	case "sound":
		return runSound(a, where)
	case "sound_stop":
		stopEverySound()
	case "jarvis":
		return runJarvis(a)
	case "obs_scene", "obs_mute", "obs_stream", "obs_record", "obs_replay", "obs_source":
		if !app.cfg.Settings.OBSEnabled {
			return fmt.Errorf("OBS control is off - turn it on in Settings")
		}
		return app.obs.RunAction(a)
	case "twitch_clip", "twitch_marker", "twitch_ad", "twitch_chat":
		return runTwitch(a)
	case "delay":
		ms := a.Ms
		if ms < 0 {
			ms = 0
		}
		if ms > 10000 {
			ms = 10000
		}
		time.Sleep(time.Duration(ms) * time.Millisecond)
	case "multi":
		for i, s := range a.Steps {
			if err := run(s, fmt.Sprintf("%s/%d", where, i), depth+1); err != nil {
				return err
			}
			time.Sleep(25 * time.Millisecond)
		}
	case "toggle":
		toggleMu.Lock()
		side := toggleSide[where]
		toggleSide[where] = !side
		toggleMu.Unlock()
		if side {
			return run(a.B, where+"/b", depth+1)
		}
		return run(a.A, where+"/a", depth+1)
	case "page":
		app.uiDo(func() { app.gotoPage(a.To) })
	case "profile":
		app.uiDo(func() { app.gotoProfileByName(a.To, true) })
	}
	return nil
}
