package main

import "slices"

// "Keyboard key" actions: the PC sees the key go down when the deck key goes down and up when it goes up,
// like a real keyboard. Notes in FL Studio last as long as you hold them, and several can sound together.

// HeldKeys tracks which keyboard keys each deck key holds. Two deck keys may share one (both Shift+A and
// Shift+B hold Shift): it goes down with the first and up with the last.
type HeldKeys struct {
	by [NumKeys][]string
	n  map[string]int
}

// Held says whether deck key i is holding keyboard keys.
func (h *HeldKeys) Held(i int) bool { return i >= 0 && i < NumKeys && h.by[i] != nil }

// Press returns the keyboard keys to push down now, in order.
func (h *HeldKeys) Press(i int, keys []string) []string {
	if i < 0 || i >= NumKeys || h.by[i] != nil {
		return nil
	}
	if h.n == nil {
		h.n = map[string]int{}
	}
	h.by[i] = []string{}
	var down []string
	for _, k := range keys {
		if slices.Contains(h.by[i], k) {
			continue
		}
		h.by[i] = append(h.by[i], k)
		if h.n[k]++; h.n[k] == 1 {
			down = append(down, k)
		}
	}
	return down
}

// Release returns the keyboard keys to let go of now: the ones deck key i pressed, last one first.
func (h *HeldKeys) Release(i int) []string {
	if !h.Held(i) {
		return nil
	}
	var up []string
	for j := len(h.by[i]) - 1; j >= 0; j-- {
		k := h.by[i][j]
		if h.n[k]--; h.n[k] <= 0 {
			delete(h.n, k)
			up = append(up, k)
		}
	}
	h.by[i] = nil
	return up
}

// ReleaseAll lets go of everything (deck unplugged, app closing).
func (h *HeldKeys) ReleaseAll() []string {
	var up []string
	for i := range h.by {
		up = append(up, h.Release(i)...)
	}
	return up
}

// ---------- ready-made note pages for FL Studio's "Typing keyboard to piano keyboard" ----------

type pianoNote struct{ note, key string }

// the order goes up from the bottom-left key, like drum pads
var padOrder = [NumKeys]int{8, 9, 10, 11, 4, 5, 6, 7, 0, 1, 2, 3}

var pianoOctave = []pianoNote{{"C", "Z"}, {"C#", "S"}, {"D", "X"}, {"D#", "D"}, {"E", "C"}, {"F", "V"},
	{"F#", "G"}, {"G", "B"}, {"G#", "H"}, {"A", "N"}, {"A#", "J"}, {"B", "M"}}

// C major over an octave and a half: no wrong notes
var pianoMajor = []pianoNote{{"C", "Z"}, {"D", "X"}, {"E", "C"}, {"F", "V"}, {"G", "B"}, {"A", "N"}, {"B", "M"},
	{"C +", "Q"}, {"D +", "W"}, {"E +", "E"}, {"F +", "R"}}

// PianoPage is a page of notes: all 12 keys for one octave, or (major) 11 notes of C major with K12 going back to page 1.
func PianoPage(major bool) *Page {
	p, notes := blankPage("Piano"), pianoOctave
	order := padOrder[:]
	if major {
		p.Name, notes = "C major", pianoMajor
		order = []int{8, 9, 10, 4, 5, 6, 7, 0, 1, 2, 3}
		p.Keys[NumKeys-1] = &Key{Label: "< PAGE 1", Color: "#555b6b", Action: &Action{Type: "page", To: "1"}}
	}
	for n, i := range order {
		c := "#f2f2f2"
		if len(notes[n].note) == 2 { // a sharp
			c = "#9b5cff"
		} else if notes[n].note[0] == 'C' {
			c = "#ff2a4d"
		}
		p.Keys[i] = &Key{Label: notes[n].note, Color: c, Action: &Action{Type: "kbd", Keys: []string{notes[n].key}}}
	}
	return p
}
