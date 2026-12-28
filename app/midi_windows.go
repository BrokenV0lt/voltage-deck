//go:build windows

package main

import (
	"errors"
	"time"
)

// midiOut carries messages to the deck in order; one goroutine sends them, so the window never waits.
var (
	midiOut  = make(chan midiMsg, 256)
	midiHeld [NumKeys]*midiMsg   // what to send when each deck key is let go
	midiLit  = map[string]bool{} // control switches that are on now
	midiTold bool
)

func startMidi() {
	go func() {
		for m := range midiOut {
			batch := []midiMsg{m}
			for more := true; more && len(batch) < vdMidiMax; {
				select {
				case n := <-midiOut:
					batch = append(batch, n)
				default:
					more = false
				}
			}
			link.mu.Lock()
			c := link.conn
			link.mu.Unlock()
			if c != nil {
				c.do(vdCmdMidi, midiArgs(batch)...)
			}
		}
	}()
}

func midiReady() error {
	if !linkUp() {
		return errors.New("MIDI needs the deck plugged in with the Voltage firmware (More → Set up deck)")
	}
	if CompareVersions(linkInfo().Version(), midiFirmware) < 0 {
		return errors.New("MIDI needs a deck firmware update: More → Set up deck → Update firmware")
	}
	return nil
}

func midiSend(m midiMsg) {
	select {
	case midiOut <- m:
	default:
	}
}

// midiDown and midiUp run on the UI thread, straight from the deck's press and release.
func (a *App) midiDown(i int, act *Action) {
	if err := midiReady(); err != nil {
		if !midiTold {
			midiTold = true
			a.toast(err.Error(), true)
		}
		return
	}
	on, off := midiMessages(act)
	if act.Mode == "cctoggle" {
		midiSwitch(on, off)
		return
	}
	midiHeld[i] = &off
	midiSend(on)
}

func midiSwitch(on, off midiMsg) {
	k := string(on[:2])
	if midiLit[k] = !midiLit[k]; midiLit[k] {
		midiSend(on)
	} else {
		midiSend(off)
	}
}

func midiUp(i int) {
	if off := midiHeld[i]; off != nil {
		midiHeld[i] = nil
		midiSend(*off)
	}
}

// midiForget: the deck was unplugged or restarted. It stops its own notes.
func midiForget() {
	midiHeld, midiTold = [NumKeys]*midiMsg{}, false
	clear(midiLit)
}

// midiTap plays a MIDI action once, for Test and clicks in the app.
func midiTap(a *Action) error {
	if err := midiReady(); err != nil {
		return err
	}
	on, off := midiMessages(a)
	if a.Mode == "cctoggle" {
		app.uiDo(func() { midiSwitch(on, off) })
		return nil
	}
	midiSend(on)
	time.Sleep(200 * time.Millisecond)
	midiSend(off)
	return nil
}
