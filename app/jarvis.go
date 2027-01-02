package main

// Jarvis: keys that run the Jarvis app on this PC, and Jarvis pressing this deck's keys.

import (
	"strconv"
	"strings"
)

// JarvisModes are what a Jarvis key can do. Each one starts Jarvis.exe with its switch; a running Jarvis picks it up.
var JarvisModes = []struct{ ID, Name, Note string }{
	{"talk", "Talk to Jarvis", "He starts listening. You don't have to say his name, and his window can stay hidden."},
	{"screen", "Ask about my screen", "Takes a picture of the monitor with your mouse on it. Then drag a box around the part you mean."},
	{"ask", "Ask or tell him something", "Sends these words as if you typed them, like \"what's the weather\" or \"set a 10 minute timer\"."},
	{"brief", "Briefing", "Weather, calendar, reminders and your 3D print, read out loud."},
	{"mute", "Microphone on / off", "Stops him listening for \"Hey Jarvis\" until you press it again."},
	{"stop", "Stop talking", "Makes him stop talking right away."},
	{"show", "Show Jarvis", "Opens his window."},
}

// jarvisAskMax keeps the words short enough to hand over when starting a program.
const jarvisAskMax = 500

// JarvisArgs is what Jarvis.exe is started with ("" when the key isn't finished).
func JarvisArgs(a *Action) string {
	if a.Mode == "ask" {
		q := strings.Join(strings.Fields(strings.NewReplacer(`"`, "'", `\`, "/").Replace(a.Text)), " ")
		if q == "" {
			return ""
		}
		return `--ask "` + truncRunes(q, jarvisAskMax) + `"`
	}
	for _, m := range JarvisModes {
		if m.ID == a.Mode {
			return "--" + m.ID
		}
	}
	return ""
}

func jarvisSummary(a *Action) string {
	if a.Mode == "ask" {
		if strings.TrimSpace(a.Text) == "" {
			return "(nothing to ask)"
		}
		return "Jarvis: " + short(a.Text, 14)
	}
	for _, m := range JarvisModes {
		if m.ID == a.Mode {
			return short(m.Name, 22)
		}
	}
	return "Jarvis"
}

// JarvisPage is a ready-made page. K12 goes back to page 1.
func JarvisPage() *Page {
	p := blankPage("Jarvis")
	set := func(i int, label, color, icon, mode, text string) {
		p.Keys[i] = &Key{Label: label, Color: color, Icon: icon, Action: &Action{Type: "jarvis", Mode: mode, Text: text}}
	}
	set(0, "TALK", "#3ec6ff", "mic", "talk", "")
	set(1, "MY SCREEN", "#3ec6ff", "scene", "screen", "")
	set(2, "BRIEFING", "#ffb648", "chat", "brief", "")
	set(3, "STOP TALKING", "#ff2a4d", "stop", "stop", "")
	set(4, "WEATHER", "#3ec6ff", "", "ask", "What's the weather today?")
	set(5, "MY PRINT", "#3ec6ff", "", "ask", "How's my print going?")
	set(6, "10 MIN TIMER", "#ffb648", "", "ask", "Set a 10 minute timer")
	set(7, "MIC ON/OFF", "#ff2a4d", "mic-off", "mute", "")
	set(8, "SHOW JARVIS", "#3ec6ff", "", "show", "")
	p.Keys[NumKeys-1] = &Key{Label: "< PAGE 1", Color: "#555b6b", Action: &Action{Type: "page", To: "1"}}
	return p
}

// FindRunKey finds the saved key another app asked for: "profile.page.key:label", counted from 0. The label has to
// match, so a key that was moved or changed since then is never pressed by mistake.
func FindRunKey(ps []*Profile, want string) (k *Key, profile, page, key int) {
	at, label, ok := strings.Cut(want, ":")
	n := strings.Split(at, ".")
	if !ok || len(n) != 3 {
		return nil, 0, 0, 0
	}
	var i [3]int
	for j := range n {
		v, err := strconv.Atoi(n[j])
		if err != nil || v < 0 {
			return nil, 0, 0, 0
		}
		i[j] = v
	}
	if i[0] >= len(ps) || i[1] >= len(ps[i[0]].Pages) || i[2] >= len(ps[i[0]].Pages[i[1]].Keys) {
		return nil, 0, 0, 0
	}
	k = ps[i[0]].Pages[i[1]].Keys[i[2]]
	if k == nil || k.Action == nil || strings.TrimSpace(k.Label) != strings.TrimSpace(label) || usesJarvis(k.Action, 0) {
		return nil, 0, 0, 0
	}
	return k, i[0], i[1], i[2]
}

// usesJarvis stops the two apps from pressing each other in a circle.
func usesJarvis(a *Action, depth int) bool {
	if a == nil || depth > 5 {
		return false
	}
	if a.Type == "jarvis" {
		return true
	}
	for _, s := range a.Steps {
		if usesJarvis(s, depth+1) {
			return true
		}
	}
	return usesJarvis(a.A, depth+1) || usesJarvis(a.B, depth+1)
}
