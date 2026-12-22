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
func HistoryText() string {
	var b strings.Builder
	for i, e := range VersionHistory() {
		if i > 0 {
			b.WriteString("\r\n")
		}
		b.WriteString(e.Version)
		if e.Date != "" {
			b.WriteString("   (" + e.Date + ")")
		}
		if e.Version == AppVersion {
			b.WriteString("   ← you have this")
		}
		b.WriteString("\r\n")
		for _, n := range e.Notes {
			b.WriteString("  • " + n + "\r\n")
		}
	}
	return b.String()
}
