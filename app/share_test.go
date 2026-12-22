package main

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestShareRoundTrip(t *testing.T) {
	c := DefaultConfig()
	p := c.Profiles[0]
	p.Pages = append(p.Pages, SoundBoardPage("Sounds", []string{`C:\Users\jordan\Music\horn.mp3`, `C:\Users\jordan\Music\horn.mp3`, `C:\big.wav`, `C:\x.ogg`}))
	p.Pages[0].Keys[0].Hold = &Action{Type: "launch", Path: `C:\Users\jordan\secret\tool.exe`}
	p.Pages[0].Keys[1].Action = &Action{Type: "multi", Steps: []*Action{{Type: "twitch_chat", Text: "hi"}, {Type: "website", URL: "https://x.example"}}}
	files := map[string][]byte{`C:\Users\jordan\Music\horn.mp3`: []byte("ID3fake"), `C:\big.wav`: make([]byte, ShareMaxSound+1)}
	read := func(p string) ([]byte, error) {
		if b, ok := files[p]; ok {
			return b, nil
		}
		return nil, errors.New("missing")
	}
	b, sum, err := BuildShare(p, true, read)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Sounds != 1 || sum.MissingSounds != 2 || len(sum.Risky) < 3 {
		t.Fatalf("summary %+v", sum)
	}
	if strings.Contains(string(b), `jordan`) {
		t.Fatal("the sharer's folders leaked into the file")
	}
	if p.Pages[2].Keys[0].Action.Path != `C:\Users\jordan\Music\horn.mp3` {
		t.Fatal("sharing changed the original profile")
	}
	got, sounds, sum2, err := ParseShare(b)
	if err != nil || len(sounds) != 1 || sum2.Sounds != 1 || len(sum2.Risky) != len(sum.Risky) {
		t.Fatal(err, sum2)
	}
	dir := t.TempDir()
	written := map[string][]byte{}
	if err := SaveShareSounds(got, sounds, dir, func(p string, b []byte) error { written[p] = b; return nil }); err != nil {
		t.Fatal(err)
	}
	k0, k1 := got.Pages[2].Keys[0].Action, got.Pages[2].Keys[1].Action
	if k0.Path != filepath.Join(dir, "s1.mp3") || k1.Path != k0.Path || string(written[k0.Path]) != "ID3fake" || len(written) != 1 {
		t.Fatal("sounds not restored", k0.Path, k1.Path)
	}
}

func TestShareHostile(t *testing.T) {
	bad := []string{
		`{"voltageDeckProfile":1}`,
		`{"voltageDeckProfile":2,"profile":{"name":"x","pages":[]}}`,
		`{"voltageDeckProfile":1,"profile":{"name":"x","pages":[]},"sounds":{"../../evil.exe":"AA=="}}`,
		`{"voltageDeckProfile":1,"profile":{"name":"x","pages":[]},"sounds":{"s1.exe":"AA=="}}`,
		`not json`,
	}
	for _, s := range bad {
		if _, _, _, err := ParseShare([]byte(s)); err == nil {
			t.Fatal("accepted:", s)
		}
	}
	// a sound action pointing at a name that wasn't carried must not survive as a path
	p := &Profile{Name: "x", Pages: []*Page{blankPage("P")}}
	p.Pages[0].Keys[0].Action = &Action{Type: "sound", Path: shareSoundToken + "s9.mp3"}
	b, _ := json.Marshal(shareFile{Format: 1, Profile: p})
	got, _, _, err := ParseShare(b)
	if err != nil || got.Pages[0].Keys[0].Action.Path != "" {
		t.Fatal("dangling sound kept", err)
	}
	if !IsShareFile(b) || IsShareFile([]byte(`{"profiles":[]}`)) {
		t.Fatal("IsShareFile")
	}
}
