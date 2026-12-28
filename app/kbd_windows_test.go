//go:build windows

package main

import (
	"testing"
	"time"
)

// A pressed "Keyboard key" really stays down in Windows until the deck key goes up, also when the page changes.
func TestKeyboardKeyStaysDown(t *testing.T) {
	app = &App{cfg: DefaultConfig(), uiCalls: map[uintptr]func(){}, jobs: make(chan func(), 8)}
	app.cfg.Settings.FlashKeys = false
	pr := app.prof()
	pr.Pages = append(pr.Pages, PianoPage(false))
	app.page = len(pr.Pages) - 1
	vk := func(n string) bool { return keyHeld(uintptr(vkByName[n])) }
	ev := func(i int, down bool) { app.onDeckKey(KeyEvent{Key: i, Down: down}); time.Sleep(60 * time.Millisecond) }
	ev(8, true)
	ev(11, true) // C and D# together
	if !vk("Z") || !vk("D") {
		t.Fatal("notes aren't held")
	}
	time.Sleep(700 * time.Millisecond)
	if !vk("Z") {
		t.Fatal("the note was let go early")
	}
	ev(8, false)
	if vk("Z") || !vk("D") {
		t.Fatal("releasing one note must leave the other")
	}
	app.page = 0 // the page changes while D# is still held
	ev(11, false)
	if vk("D") {
		t.Fatal("stuck note after a page change")
	}
	app.page = len(pr.Pages) - 1
	ev(0, true)
	kbReleaseAll()
	time.Sleep(60 * time.Millisecond)
	if vk("H") {
		t.Fatal("stuck note after unplugging")
	}
	ev(0, false)
	if len(app.jobs) != 0 {
		t.Fatal("a keyboard key must not also run as a tap")
	}
}

// MIDI keys: press and release reach the deck in order, also when the page changes in between, and an old
// firmware gets nothing.
func TestMidiKeys(t *testing.T) {
	app = &App{cfg: DefaultConfig(), uiCalls: map[uintptr]func(){}, jobs: make(chan func(), 8)}
	app.cfg.Settings.FlashKeys = false
	pr := app.prof()
	pr.Pages = append(pr.Pages, MidiPage("notes"), MidiPage("buttons"))
	n := len(pr.Pages)
	defer func() { link.up.Store(false); link.fw = FirmwareInfo{}; midiForget() }()
	link.up.Store(true)
	link.fw = FirmwareInfo{Major: 2, Minor: 1}
	ev := func(pg, i int, down bool) { app.page = pg; app.onDeckKey(KeyEvent{Key: i, Down: down}) }
	ev(n-2, 8, true)
	ev(n-2, 9, true)
	ev(0, 8, false) // the page changed while the note was held
	ev(n-2, 9, false)
	ev(n-1, 0, true) // a switch: on, then off with the next press
	ev(n-1, 0, false)
	ev(n-1, 0, true)
	ev(n-1, 0, false)
	want := []midiMsg{{0x90, 60, 100}, {0x90, 61, 100}, {0x80, 60, 0}, {0x80, 61, 0}, {0xB0, 20, 127}, {0xB0, 20, 0}}
	for _, w := range want {
		select {
		case g := <-midiOut:
			if g != w {
				t.Fatalf("got % x want % x", g, w)
			}
		default:
			t.Fatalf("missing % x", w)
		}
	}
	if len(midiOut) != 0 || len(app.jobs) != 0 {
		t.Fatal("something extra was sent")
	}
	if midiReady() != nil {
		t.Fatal("2.1 is ready")
	}
	link.fw.Minor = 0
	if midiReady() == nil {
		t.Fatal("2.0 has no MIDI")
	}
}

// Every key on the Remap tab's keyboard is one Windows knows, and goes down and up.
func TestRemapKeysReachWindows(t *testing.T) {
	for _, c := range KeyboardCaps {
		a := RemapAction(c.ID, nil)
		if a.Type == "media" {
			if mediaVK[a.Code] == 0 {
				t.Fatal(c.ID)
			}
			continue
		}
		in, ok := keyByName(c.ID, false)
		if !ok || in.Ki.Vk == 0 {
			t.Fatal(c.ID)
		}
		switch c.ID {
		case "WIN", "RWIN", "MENU", "PRINTSCREEN", "CAPSLOCK", "NUMLOCK", "SCROLLLOCK", "ALT", "RALT":
			continue // these do something on the test machine
		}
		sendInputs([]INPUT{in})
		time.Sleep(4 * time.Millisecond)
		down := keyHeld(uintptr(in.Ki.Vk))
		up, _ := keyByName(c.ID, true)
		sendInputs([]INPUT{up})
		time.Sleep(4 * time.Millisecond)
		if !down || keyHeld(uintptr(in.Ki.Vk)) {
			t.Fatalf("%s: down %v, then still %v", c.ID, down, keyHeld(uintptr(in.Ki.Vk)))
		}
	}
}

// Holding a key on the deck runs its hold action, not its tap, also when Windows was too busy to look in time.
func TestDeckHold(t *testing.T) {
	app = &App{cfg: DefaultConfig(), uiCalls: map[uintptr]func(){}, jobs: make(chan func(), 8)}
	app.cfg.Settings.FlashKeys = false
	k := app.curPage().Keys[11]
	k.Action, k.Hold = &Action{Type: "sound_stop"}, &Action{Type: "profile", To: "PC"}
	gest.Reset()
	for i, c := range []struct {
		ms   uint32
		want Gesture
	}{{100, GestureTap}, {900, GestureHold}, {200, GestureTap}} {
		at := uint32(1000 + 5000*i)
		app.onDeckKey(KeyEvent{Key: 11, Down: true, Ms: at})
		app.onDeckKey(KeyEvent{Key: 11, Down: false, Ms: at + c.ms}) // both arrive at once
		got := GestureTap
		if gest.k[11].holdFired {
			got = GestureHold
		}
		if len(app.jobs) != 1 || got != c.want {
			t.Fatal(c.ms, "ms:", len(app.jobs), got)
		}
		<-app.jobs
	}
}
