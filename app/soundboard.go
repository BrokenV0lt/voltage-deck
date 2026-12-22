package main

import (
	"path/filepath"
	"strings"
	"unicode"
)

// SoundBoardColors cycle across the keys of a new sound board page.
var SoundBoardColors = []string{"#ff2a4d", "#ff8a1f", "#ffc21a", "#3ddc84", "#3ec6ff", "#9b5cff", "#ff4fd8"}

// SoundLabel makes a short key label from a sound file's name ("airhorn_long.mp3" → "AIRHORN LO").
func SoundLabel(path string) string {
	if i := strings.LastIndexAny(path, `/\`); i >= 0 {
		path = path[i+1:]
	}
	n := strings.TrimSuffix(path, filepath.Ext(path))
	n = strings.Map(func(r rune) rune {
		switch {
		case r == '_' || r == '-' || r == '.':
			return ' '
		case unicode.IsControl(r):
			return -1
		}
		return unicode.ToUpper(r)
	}, n)
	n = strings.Join(strings.Fields(n), " ")
	if r := []rune(n); len(r) > 10 {
		n = strings.TrimSpace(string(r[:10]))
	}
	if n == "" {
		n = "SOUND"
	}
	return n
}

// SoundBoardPage builds a page with one key per sound (up to 11) and a stop-all key on K12.
func SoundBoardPage(name string, files []string) *Page {
	p := blankPage(name)
	for i, f := range files {
		if i >= NumKeys-1 {
			break
		}
		p.Keys[i] = &Key{Label: SoundLabel(f), Color: SoundBoardColors[i%len(SoundBoardColors)], Icon: "music",
			Action: &Action{Type: "sound", Path: f, Volume: 80, Restart: true}}
	}
	p.Keys[NumKeys-1] = &Key{Label: "STOP ALL", Color: "#555b6b", Icon: "stop", Action: &Action{Type: "sound_stop"}}
	return p
}
