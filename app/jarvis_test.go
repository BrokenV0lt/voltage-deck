package main

import (
	"strings"
	"testing"
)

func TestJarvisArgs(t *testing.T) {
	for _, m := range JarvisModes {
		a := &Action{Type: "jarvis", Mode: m.ID, Text: "hi"}
		if JarvisArgs(a) == "" || Summary(a) == "" {
			t.Error(m.ID, "gives nothing to run or show")
		}
	}
	// words can't break out of their quotes and become switches of their own
	got := JarvisArgs(&Action{Mode: "ask", Text: "say \"hi\" \\\" --mute\nnow\\"})
	if strings.Count(got, `"`) != 2 || strings.Contains(got, `\`) || strings.Contains(got, "\n") {
		t.Error(got)
	}
	if JarvisArgs(&Action{Mode: "ask", Text: "  "}) != "" || JarvisArgs(&Action{Mode: "rm"}) != "" {
		t.Error("unfinished keys must not run")
	}
	if NewAction("jarvis").Mode != "talk" || ActionTypeName("jarvis") != "Jarvis" {
		t.Error("new Jarvis key")
	}
}

func TestJarvisPage(t *testing.T) {
	p := JarvisPage()
	if len(p.Keys) != NumKeys || p.Keys[NumKeys-1].Action.Type != "page" {
		t.Fatal("page shape")
	}
	icons := map[string]bool{"": true}
	for _, ic := range KeyIcons {
		icons[ic.ID] = true
	}
	for i, k := range p.Keys {
		if !icons[k.Icon] {
			t.Errorf("K%d has an unknown icon %s", i+1, k.Icon)
		}
		if k.Action.Type == "jarvis" && JarvisArgs(k.Action) == "" {
			t.Errorf("K%d does nothing", i+1)
		}
	}
}

func TestFindRunKey(t *testing.T) {
	c := DefaultConfig()
	pg := c.Profiles[0].Pages[0]
	pg.Keys[2] = &Key{Label: "GO: LIVE", Action: &Action{Type: "media", Code: "MUTE"}}
	pg.Keys[3] = &Key{Label: "TALK", Action: &Action{Type: "multi", Steps: []*Action{{Type: "jarvis", Mode: "talk"}}}}
	if k, _, _, i := FindRunKey(c.Profiles, "0.0.2:GO: LIVE"); k != pg.Keys[2] || i != 2 {
		t.Error("didn't find the key")
	}
	for _, bad := range []string{"", "0.0.2", "0.0.2:OTHER", "0.0.99:X", "9.0.0:X", "0.-1.0:X", "a.b.c:X", "0.0.3:TALK", "0.0:X"} {
		if k, _, _, _ := FindRunKey(c.Profiles, bad); k != nil {
			t.Errorf("%q ran a key", bad)
		}
	}
}
