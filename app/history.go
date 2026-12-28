package main

import (
	_ "embed"
	"encoding/json"
	"strings"
)

//go:embed history.json
var historyJSON []byte

// HistoryEntry is one version in the built-in version history.
type HistoryEntry struct {
	Version string   `json:"version"`
	Date    string   `json:"date"`
	Notes   []string `json:"notes"`
}

func VersionHistory() []HistoryEntry {
	var h []HistoryEntry
	_ = json.Unmarshal(historyJSON, &h)
	return h
}

// HistoryText is the version history as plain text (Windows line endings for an edit box).
func HistoryText() string { return historyText(VersionHistory(), AppVersion) }

func historyText(all []HistoryEntry, mine string) string {
	var b strings.Builder
	for i, e := range all {
		if i > 0 {
			b.WriteString("\r\n")
		}
		b.WriteString(e.Version)
		if e.Date != "" {
			b.WriteString("   (" + e.Date + ")")
		}
		if e.Version == mine {
			b.WriteString("   ← you have this")
		}
		b.WriteString("\r\n")
		for _, n := range e.Notes {
			b.WriteString("  • " + n + "\r\n")
		}
	}
	return b.String()
}

// ScreenHistory is what changed in each version of the Voltage Screen's own software, newest first.
// The newest one must match the software packed in fw/voltage-screen.z (there's a test).
var ScreenHistory = []HistoryEntry{
	{"0.6", "2026-12-28", []string{"Hold and double-tap work on the touch screen"}},
	{"0.5", "2026-12-28", []string{"Works over a USB cable too, no Bluetooth needed"}},
	{"0.4", "2026-12-27", []string{"Fix: \"Connected\" flashed on the screen after a swipe", "Keys no longer light up when a swipe starts"}},
	{"0.3", "2026-12-27", []string{"Every theme has its own background color"}},
	{"0.2", "2026-12-27", []string{"Faster swiping, and swipes no longer press keys", "Power button menu, battery percentage, remembers your PC", "Colors from the app, and updates over Bluetooth"}},
	{"0.1", "2026-12-27", []string{"First version"}},
}

// ScreenNews is what's new for a screen that has version have ("" = everything in the newest one).
func ScreenNews(have string) string {
	var out []string
	for i, e := range ScreenHistory {
		if have == "" && i > 0 || have != "" && i > 0 && CompareVersions(e.Version, have) <= 0 {
			break
		}
		for _, n := range e.Notes {
			out = append(out, "• "+n)
		}
	}
	return strings.Join(out, "\r\n")
}
