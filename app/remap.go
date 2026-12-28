package main

import "strings"

// The Remap view: click a deck key, then click the keyboard key it should be.

// kbCap is one key on the on-screen keyboard. Positions are in key widths (a letter key is 1 wide).
type kbCap struct {
	ID, Text   string // ID: a key name, or "M:" and a media code
	X, Y, W, H float64
}

const kbWidth, kbHeight = 22.5, 6.25

// KeyboardCaps is a full-size US keyboard, with four media keys above the number pad.
var KeyboardCaps = func() []kbCap {
	var out []kbCap
	row := func(x, y float64, items ...any) { // "ID", "text", width; a bare number is a gap
		for i := 0; i < len(items); {
			if gap, ok := items[i].(float64); ok {
				x += gap
				i++
				continue
			}
			w := items[i+2].(float64)
			out = append(out, kbCap{items[i].(string), items[i+1].(string), x, y, w, 1})
			x += w
			i += 3
		}
	}
	letters := func(s string) []any {
		var r []any
		for _, c := range s {
			r = append(r, string(c), string(c), 1.0)
		}
		return r
	}
	row(0, 0, "ESC", "Esc", 1.0, 1.0, "F1", "F1", 1.0, "F2", "F2", 1.0, "F3", "F3", 1.0, "F4", "F4", 1.0, 0.5,
		"F5", "F5", 1.0, "F6", "F6", 1.0, "F7", "F7", 1.0, "F8", "F8", 1.0, 0.5,
		"F9", "F9", 1.0, "F10", "F10", 1.0, "F11", "F11", 1.0, "F12", "F12", 1.0, 0.25,
		"PRINTSCREEN", "PrtSc", 1.0, "SCROLLLOCK", "ScrLk", 1.0, "PAUSE", "Pause", 1.0, 0.25,
		"M:MUTE", "Mute", 1.0, "M:VOL_DOWN", "Vol −", 1.0, "M:VOL_UP", "Vol +", 1.0, "M:PLAY_PAUSE", "Play", 1.0)
	row(0, 1.25, append(append([]any{"GRAVE", "`", 1.0}, letters("1234567890")...), "MINUS", "-", 1.0, "EQUAL", "=", 1.0, "BACKSPACE", "Backspace", 2.0, 0.25,
		"INSERT", "Ins", 1.0, "HOME", "Home", 1.0, "PAGEUP", "PgUp", 1.0, 0.25,
		"NUMLOCK", "Num", 1.0, "NUMSLASH", "/", 1.0, "NUMSTAR", "*", 1.0, "NUMMINUS", "-", 1.0)...)
	row(0, 2.25, append(append([]any{"TAB", "Tab", 1.5}, letters("QWERTYUIOP")...), "LBRACKET", "[", 1.0, "RBRACKET", "]", 1.0, "BACKSLASH", `\`, 1.5, 0.25,
		"DELETE", "Del", 1.0, "END", "End", 1.0, "PAGEDOWN", "PgDn", 1.0, 0.25, "NUM7", "7", 1.0, "NUM8", "8", 1.0, "NUM9", "9", 1.0)...)
	row(0, 3.25, append(append([]any{"CAPSLOCK", "Caps", 1.75}, letters("ASDFGHJKL")...), "SEMICOLON", ";", 1.0, "QUOTE", "'", 1.0, "ENTER", "Enter", 2.25, 3.5,
		"NUM4", "4", 1.0, "NUM5", "5", 1.0, "NUM6", "6", 1.0)...)
	row(0, 4.25, append(append([]any{"SHIFT", "Shift", 2.25}, letters("ZXCVBNM")...), "COMMA", ",", 1.0, "PERIOD", ".", 1.0, "SLASH", "/", 1.0, "RSHIFT", "Shift", 2.75, 1.25,
		"UP", "↑", 1.0, 1.25, "NUM1", "1", 1.0, "NUM2", "2", 1.0, "NUM3", "3", 1.0)...)
	row(0, 5.25, "CTRL", "Ctrl", 1.25, "WIN", "Win", 1.25, "ALT", "Alt", 1.25, "SPACE", "Space", 6.25, "RALT", "Alt", 1.25, "RWIN", "Win", 1.25,
		"MENU", "Menu", 1.25, "RCTRL", "Ctrl", 1.25, 0.25, "LEFT", "←", 1.0, "DOWN", "↓", 1.0, "RIGHT", "→", 1.0, 0.25, "NUM0", "0", 2.0, "NUMPERIOD", ".", 1.0)
	out = append(out, kbCap{"NUMPLUS", "+", 21.5, 2.25, 1, 2}, kbCap{"NUMENTER", "Enter", 21.5, 4.25, 1, 2})
	return out
}()

var keyWords = map[string]string{"RCTRL": "Right Ctrl", "RSHIFT": "Right Shift", "RALT": "Right Alt", "RWIN": "Right Win",
	"NUMENTER": "Num Enter", "NUMPLUS": "Num +", "NUMMINUS": "Num -", "NUMSTAR": "Num *", "NUMSLASH": "Num /", "NUMPERIOD": "Num .", "NUMLOCK": "Num Lock"}

func isModifier(k string) bool {
	switch k {
	case "CTRL", "SHIFT", "ALT", "WIN", "RCTRL", "RSHIFT", "RALT", "RWIN":
		return true
	}
	return false
}

// CapName is a keyboard key's everyday name: "[" rather than "LBRACKET".
func CapName(id string) string {
	if w := keyWords[id]; w != "" {
		return w
	}
	if len(id) == 4 && strings.HasPrefix(id, "NUM") {
		return "Num " + id[3:]
	}
	for _, c := range KeyboardCaps {
		if c.ID == id {
			return c.Text
		}
	}
	return id
}

// RemapOf says which keyboard key an action stands for, and what is held with it. id is "" if it isn't a remap.
func RemapOf(a *Action) (id string, mods []string) {
	if a == nil {
		return "", nil
	}
	if a.Type == "media" {
		for _, c := range KeyboardCaps {
			if c.ID == "M:"+a.Code {
				return c.ID, nil
			}
		}
		return "", nil
	}
	if a.Type != "kbd" || len(a.Keys) == 0 {
		return "", nil
	}
	n := len(a.Keys) - 1
	return a.Keys[n], a.Keys[:n]
}

// RemapAction makes a deck key act as keyboard key id, with mods held along with it.
func RemapAction(id string, mods []string) *Action {
	if code, ok := strings.CutPrefix(id, "M:"); ok {
		return &Action{Type: "media", Code: code}
	}
	a := &Action{Type: "kbd"}
	if !isModifier(id) { // Ctrl with Shift held is just two modifiers; keep a single one simple
		for _, m := range Modifiers {
			for _, h := range mods {
				if h == m {
					a.Keys = append(a.Keys, m)
				}
			}
		}
	}
	a.Keys = append(a.Keys, id)
	return a
}

// RemapText is a remap in words: "Ctrl + C".
func RemapText(a *Action) string {
	id, mods := RemapOf(a)
	if id == "" {
		return ""
	}
	out := ""
	for _, m := range mods {
		out += CapName(m) + " + "
	}
	return out + CapName(id)
}

// remapLabel is the short name written on the deck key.
func remapLabel(a *Action) string {
	s := strings.ToUpper(strings.ReplaceAll(RemapText(a), " + ", "+"))
	if r := []rune(s); len(r) > 10 {
		s = strings.TrimSpace(string(r[:10]))
	}
	return s
}

// ApplyRemap changes a deck key into a remap. A name the user typed on an earlier remap stays.
func ApplyRemap(k *Key, a *Action) {
	old, _ := RemapOf(k.Action)
	if old == "" || k.Label == "" || k.Label == remapLabel(k.Action) {
		k.Label = remapLabel(a)
	}
	if old == "" {
		k.Icon = ""
	}
	k.Action, k.Hold, k.Double = a, nil, nil
}
