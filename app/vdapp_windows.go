//go:build windows

package main

// Voltage firmware in the app: key presses from the link (with hold and double-tap), and installing or
// updating the firmware through the board's USB bootloader drive.

import (
	_ "embed"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

//go:embed fw/voltage-deck-rp2040.uf2
var fwRP2040 []byte

//go:embed fw/voltage-deck-rp2350.uf2
var fwRP2350 []byte

// firmwareFor is the embedded firmware for a chip.
func firmwareFor(chip string) []byte {
	if chip == "RP2350" {
		return fwRP2350
	}
	return fwRP2040
}

// chipFromBootLabel tells the chip from its bootloader drive's name.
func chipFromBootLabel(label string) string {
	if strings.Contains(strings.ToUpper(label), "RP2350") {
		return "RP2350"
	}
	return "RP2040"
}

// ---------- key presses from the deck ----------

var (
	gest      Gestures
	gestTimer *time.Timer
	appStart  = time.Now()
	downAt    [NumKeys]int64  // when each key went down, on the app's clock
	downMs    [NumKeys]uint32 // and on the deck's
)

func nowMs() int64 { return time.Since(appStart).Milliseconds() }

func usable(a *Action) bool { return a != nil && a.Type != "" && a.Type != "none" }

func (a *App) onDeckKey(ev KeyEvent) {
	// keyboard and MIDI keys skip hold and double-tap: down is down, up is up (even if the page changed meanwhile)
	if ev.Key < 0 || ev.Key >= NumKeys {
		return
	}
	if a.pickedOnDeck(ev) {
		if !ev.Down { // it may have gone down before this tab was opened
			a.kbUp(ev.Key)
			midiUp(ev.Key)
			gest.Up(ev.Key, nowMs())
		}
		return
	}
	if !ev.Down && kbHeld.Held(ev.Key) {
		a.kbUp(ev.Key)
		return
	}
	if !ev.Down && midiHeld[ev.Key] != nil {
		midiUp(ev.Key)
		return
	}
	if ev.Down {
		if act := a.curPage().Keys[ev.Key].Action; act != nil && act.Type == "kbd" {
			a.kbDown(ev.Key, act.Keys)
			a.flashKey(ev.Key)
			return
		}
		if act := a.curPage().Keys[ev.Key].Action; act != nil && act.Type == "midi" {
			a.midiDown(ev.Key, act)
			a.flashKey(ev.Key)
			return
		}
	}
	gest.HasHold = func(i int) bool { return usable(a.curPage().Keys[i].Hold) }
	gest.HasDouble = func(i int) bool { return usable(a.curPage().Keys[i].Double) }
	var fires []Fire
	// the deck's own clock says how long the key was down, also when the PC was busy and got to it late
	now := nowMs()
	if ev.Down {
		downAt[ev.Key], downMs[ev.Key] = now, ev.Ms
		fires = gest.Down(ev.Key, now)
	} else {
		if held := int64(ev.Ms - downMs[ev.Key]); ev.Ms != 0 && held < 60000 && downAt[ev.Key]+held > now {
			now = downAt[ev.Key] + held
		}
		fires = gest.Up(ev.Key, now)
	}
	a.fireAll(fires)
	a.scheduleGestures()
}

// onScreenTap handles a finger on the touch screen. The screen tells taps from holds itself; double-taps are told apart here.
func (a *App) onScreenTap(i int, held bool) {
	k := a.curPage().Keys[i]
	switch {
	case held && k.usesGesture(GestureHold):
		a.pressKeyGesture(i, GestureHold)
	case held || !k.usesGesture(GestureDouble):
		a.pressKey(i)
	default:
		gest.HasHold = func(int) bool { return false }
		gest.HasDouble = func(int) bool { return true }
		now := nowMs()
		a.fireAll(append(gest.Down(i, now), gest.Up(i, now)...))
		a.scheduleGestures()
	}
}

func (a *App) scheduleGestures() {
	if gestTimer != nil {
		gestTimer.Stop()
	}
	d := gest.NextDeadline()
	if d == 0 {
		return
	}
	wait := time.Duration(d-nowMs()) * time.Millisecond
	if wait < 0 {
		wait = 0
	}
	gestTimer = time.AfterFunc(wait, func() {
		a.later(func() {
			a.fireAll(gest.Tick(nowMs()))
			a.scheduleGestures()
		})
	})
}

func (a *App) fireAll(fs []Fire) {
	for _, f := range fs {
		a.pressKeyGesture(f.Key, f.G)
	}
}

func (a *App) onLinkChanged() {
	gest.Reset()
	kbReleaseAll()
	midiForget()
	a.refreshBoard()
	if linkUp() {
		a.wantDeckKeys()
	}
	call(pInvalidateRect, a.hwnd, 0, 0)
	setupRefresh()
}

// ---------- installing and updating the firmware ----------

var fwBusy string // what the firmware installer is doing ("" = nothing)

// installVoltageTo copies the right firmware onto a bootloader drive.
func installVoltageTo(bootRoot, label string) error {
	chip := chipFromBootLabel(label)
	return installUF2Bytes(bootRoot, "voltage-deck-"+strings.ToLower(chip)+".uf2", firmwareFor(chip))
}

// waitForBootloaderThenInstall watches for the bootloader drive (up to 25 s) and installs Voltage firmware on it.
func waitForBootloaderThenInstall(done func(error)) {
	go func() {
		deadline := time.Now().Add(25 * time.Second)
		for time.Now().Before(deadline) {
			if _, boot, label := scanDrives(); boot != "" {
				time.Sleep(700 * time.Millisecond) // let Windows finish mounting it
				err := installVoltageTo(boot, label)
				app.later(func() { done(err) })
				return
			}
			time.Sleep(300 * time.Millisecond)
		}
		app.later(func() {
			done(errors.New("the deck's bootloader drive didn't appear. Unplug it, hold BOOTSEL, plug it back in, and try again"))
		})
	}()
}

const rebootToBootloaderPy = `# Voltage Deck: restart into the USB bootloader so the app can install Voltage firmware.
import microcontroller
microcontroller.on_next_reset(microcontroller.RunMode.UF2)
microcontroller.reset()
`

// switchFromCircuitPython makes a CircuitPython deck (drive visible) restart into its bootloader, then installs Voltage firmware.
func switchFromCircuitPython(drive string, done func(error)) {
	cp := filepath.Join(drive, "code.py")
	if old, err := os.ReadFile(cp); err == nil && len(old) > 0 && !strings.Contains(string(old), "RunMode.UF2") {
		os.WriteFile(filepath.Join(drive, "code_old_backup.py"), old, 0o644)
	}
	if err := os.WriteFile(cp, []byte(rebootToBootloaderPy), 0o644); err != nil {
		done(err)
		return
	}
	waitForBootloaderThenInstall(done)
}

// updateVoltageFirmware restarts a connected deck into its bootloader and installs this app's firmware.
func updateVoltageFirmware(done func(error)) {
	if err := linkBootsel(); err != nil {
		done(err)
		return
	}
	waitForBootloaderThenInstall(done)
}

// firmwareOutdated says whether the connected deck runs older firmware than this app carries.
func firmwareOutdated() bool {
	return linkUp() && CompareVersions(linkInfo().Version(), VoltageFirmwareVersion) < 0
}
