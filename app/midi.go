package main

import (
	"fmt"
	"strconv"
)

// MIDI keys: the deck shows up as a standard MIDI device ("Voltage Deck"), so music software needs no driver
// and gets notes even when it isn't the window in front. Needs Voltage firmware 2.1.

const midiFirmware = "2.1" // the first firmware with a MIDI port

type midiMsg [3]byte

var MidiModes = []struct{ ID, Name string }{
	{"note", "Note (sounds while held)"},
	{"cc", "Control button (on while held)"},
	{"cctoggle", "Control switch (press on, press off)"},
}

// NoteName names a MIDI note the way FL Studio does: 60, middle C, is C5.
func NoteName(n int) string {
	return [...]string{"C", "C#", "D", "D#", "E", "F", "F#", "G", "G#", "A", "A#", "B"}[n%12] + strconv.Itoa(n/12)
}

// midiMessages is what a MIDI action sends on press and on release.
func midiMessages(a *Action) (on, off midiMsg) {
	ch, n := byte(clampInt(a.Chan, 1, 16)-1), byte(clampInt(a.Num, 0, 127))
	if a.Mode == "cc" || a.Mode == "cctoggle" {
		return midiMsg{0xB0 | ch, n, 127}, midiMsg{0xB0 | ch, n, 0}
	}
	v := a.Vel
	if v == 0 {
		v = 100
	}
	return midiMsg{0x90 | ch, n, byte(clampInt(v, 1, 127))}, midiMsg{0x80 | ch, n, 0}
}

func midiSummary(a *Action) string {
	n := clampInt(a.Num, 0, 127)
	if a.Mode == "cc" || a.Mode == "cctoggle" {
		return fmt.Sprintf("MIDI control %d", n)
	}
	return "MIDI note " + NoteName(n)
}

// midiArgs packs up to vdMidiMax messages for the deck.
func midiArgs(ms []midiMsg) []byte {
	b := []byte{byte(len(ms))}
	for _, m := range ms {
		b = append(b, m[:]...)
	}
	return b
}

// forFirmware is the standalone key a deck with this firmware can take: MIDI keys do nothing by themselves before 2.1.
func (e VDEntry) forFirmware(version string) VDEntry {
	if e.Type == vdKeyMidi && CompareVersions(version, midiFirmware) < 0 {
		return VDEntry{Type: vdKeyNone}
	}
	return e
}

// MidiPage is a ready-made page: "notes" (one octave, 12 keys), "pads" (11 drum pads) or "buttons" (11 control
// switches to link in the music software). The last two keep K12 to go back to page 1.
func MidiPage(kind string) *Page {
	back := &Key{Label: "< PAGE 1", Color: "#555b6b", Action: &Action{Type: "page", To: "1"}}
	if kind == "notes" {
		p := blankPage("MIDI notes")
		for n, i := range padOrder {
			name, c := NoteName(60+n), "#f2f2f2"
			if len(name) == 3 {
				c = "#9b5cff"
			} else if n == 0 {
				c = "#ff2a4d"
			}
			p.Keys[i] = &Key{Label: name, Color: c, Action: &Action{Type: "midi", Mode: "note", Num: 60 + n, Chan: 1, Vel: 100}}
		}
		return p
	}
	if kind == "pads" {
		p := blankPage("Drum pads")
		for n, i := range []int{8, 9, 10, 4, 5, 6, 7, 0, 1, 2, 3} { // bottom-left first, like FL Studio's FPC
			p.Keys[i] = &Key{Label: fmt.Sprintf("PAD %d", n+1), Color: SoundBoardColors[n%len(SoundBoardColors)],
				Action: &Action{Type: "midi", Mode: "note", Num: 36 + n, Chan: 1, Vel: 110}}
		}
		p.Keys[NumKeys-1] = back
		return p
	}
	p := blankPage("MIDI buttons")
	for i := 0; i < NumKeys-1; i++ {
		p.Keys[i] = &Key{Label: fmt.Sprintf("CTRL %d", i+1), Color: "#3ec6ff", Action: &Action{Type: "midi", Mode: "cctoggle", Num: 20 + i, Chan: 1}}
	}
	p.Keys[NumKeys-1] = back
	return p
}
