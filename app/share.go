package main

// Sharing one profile as a .voltagedeck file, optionally with the sound files its keys play.

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	ShareExt        = ".voltagedeck"
	ShareMaxFile    = 40 << 20 // the whole file, sounds included (base64 makes it ~4/3 of the sounds)
	ShareMaxSound   = 10 << 20
	ShareMaxSounds  = 24 << 20
	shareSoundToken = "shared-sound:"
)

var shareSoundName = regexp.MustCompile(`^s[0-9]{1,2}\.(mp3|wav)$`)

type shareFile struct {
	Format  int               `json:"voltageDeckProfile"`
	App     string            `json:"app,omitempty"`
	Profile *Profile          `json:"profile"`
	Sounds  map[string][]byte `json:"sounds,omitempty"`
}

// ShareSummary describes a profile for the share and import screens.
type ShareSummary struct {
	Name          string
	Pages, Keys   int
	Sounds        int // sound files carried in the share
	MissingSounds int // sound keys whose file wasn't carried (they won't play elsewhere)
	Risky         []string
}

// eachAction visits every action of a profile: tap, hold and double-tap, and the steps inside them.
func eachAction(p *Profile, f func(where string, a *Action)) {
	var walk func(where string, a *Action, depth int)
	walk = func(where string, a *Action, depth int) {
		if a == nil || depth > 6 {
			return
		}
		f(where, a)
		for _, s := range a.Steps {
			walk(where, s, depth+1)
		}
		walk(where, a.A, depth+1)
		walk(where, a.B, depth+1)
	}
	for _, pg := range p.Pages {
		if pg == nil {
			continue
		}
		for i, k := range pg.Keys {
			if k == nil {
				continue
			}
			w := fmt.Sprintf("%s K%d", pg.Name, i+1)
			walk(w, k.Action, 0)
			walk(w+" (hold)", k.Hold, 0)
			walk(w+" (double-tap)", k.Double, 0)
		}
	}
}

// RenameProfileLinks keeps "Switch profile" keys working when the profile they point to gets a new name.
func RenameProfileLinks(ps []*Profile, old, name string) {
	for _, p := range ps {
		eachAction(p, func(_ string, a *Action) {
			if a.Type == "profile" && strings.EqualFold(a.To, old) {
				a.To = name
			}
		})
	}
}

// RiskDetails lists, in plain words, what a profile's keys could do to a PC (programs, files, websites, posts).
func RiskDetails(p *Profile) []string {
	out := []string{}
	eachAction(p, func(where string, a *Action) {
		var what string
		switch a.Type {
		case "launch":
			what = "opens " + short(a.Path, 60)
		case "website":
			what = "opens the website " + short(a.URL, 60)
		case "twitch_chat":
			what = "posts in your Twitch chat: \"" + short(a.Text, 40) + "\""
		case "jarvis":
			if a.Mode == "ask" {
				what = "tells Jarvis: \"" + short(a.Text, 40) + "\""
			}
		case "twitch_ad":
			what = "runs an ad on your Twitch channel"
		case "text":
			if strings.ContainsAny(a.Text, "\\/:") || a.Enter {
				what = "types \"" + short(a.Text, 40) + "\""
			}
		}
		if what != "" {
			out = append(out, where+": "+what)
		}
	})
	return out
}

// BuildShare makes a .voltagedeck file. With withSounds, the WAV/MP3 files the keys play are carried along
// (up to ShareMaxSound each, ShareMaxSounds in all); read loads a file.
func BuildShare(p *Profile, withSounds bool, read func(string) ([]byte, error)) ([]byte, ShareSummary, error) {
	if p == nil {
		return nil, ShareSummary{}, errors.New("no profile")
	}
	b, _ := json.Marshal(p)
	var cp Profile
	if err := json.Unmarshal(b, &cp); err != nil {
		return nil, ShareSummary{}, err
	}
	sf := shareFile{Format: 1, App: AppVersion, Profile: &cp, Sounds: map[string][]byte{}}
	sum := ShareSummary{Name: cp.Name, Pages: len(cp.Pages)}
	byPath := map[string]string{}
	total := 0
	eachAction(&cp, func(_ string, a *Action) {
		if a.Type != "sound" || a.Path == "" {
			return
		}
		ext := strings.ToLower(filepath.Ext(a.Path))
		key := strings.ToLower(a.Path)
		if name, ok := byPath[key]; ok {
			a.Path = shareSoundToken + name
			return
		}
		if withSounds && (ext == ".mp3" || ext == ".wav") && len(sf.Sounds) < 99 {
			if data, err := read(a.Path); err == nil && len(data) <= ShareMaxSound && total+len(data) <= ShareMaxSounds {
				name := fmt.Sprintf("s%d%s", len(sf.Sounds)+1, ext)
				sf.Sounds[name] = data
				total += len(data)
				byPath[key] = name
				a.Path = shareSoundToken + name
				return
			}
		}
		sum.MissingSounds++
		a.Path = filepath.Base(strings.ReplaceAll(a.Path, `\`, "/")) // don't leak the sharer's folders
	})
	eachAction(&cp, func(_ string, a *Action) {
		if a.Type == "launch" && strings.Contains(strings.ToLower(strings.ReplaceAll(a.Path, `\`, "/")), "/users/") {
			a.Path = filepath.Base(strings.ReplaceAll(a.Path, `\`, "/")) // a path in someone's user folder means nothing elsewhere
		}
	})
	for _, pg := range cp.Pages {
		if pg != nil {
			sum.Keys += len(pg.Keys)
		}
	}
	sum.Sounds = len(sf.Sounds)
	sum.Risky = RiskDetails(&cp)
	out, err := json.MarshalIndent(sf, "", " ")
	if err != nil {
		return nil, sum, err
	}
	if len(out) > ShareMaxFile {
		return nil, sum, errors.New("too big to share with its sounds; try without them")
	}
	return out, sum, nil
}

// IsShareFile says whether b looks like a .voltagedeck file.
func IsShareFile(b []byte) bool {
	var probe struct {
		F int `json:"voltageDeckProfile"`
	}
	return json.Unmarshal(b, &probe) == nil && probe.F > 0
}

// ParseShare checks a .voltagedeck file and returns its profile (normalized) and carried sounds.
// Sound actions that point at carried sounds keep the "shared-sound:" path until SaveShareSounds rewrites them.
func ParseShare(b []byte) (*Profile, map[string][]byte, ShareSummary, error) {
	if len(b) > ShareMaxFile {
		return nil, nil, ShareSummary{}, errors.New("that file is too big")
	}
	var sf shareFile
	if err := json.Unmarshal(b, &sf); err != nil || sf.Format < 1 || sf.Profile == nil {
		return nil, nil, ShareSummary{}, errors.New("that isn't a Voltage Deck profile")
	}
	if sf.Format > 1 {
		return nil, nil, ShareSummary{}, errors.New("that profile was made by a newer Voltage Deck; update the app first")
	}
	total := 0
	for name, data := range sf.Sounds {
		if !shareSoundName.MatchString(name) || len(data) > ShareMaxSound {
			return nil, nil, ShareSummary{}, errors.New("that profile carries a sound file that isn't allowed")
		}
		total += len(data)
	}
	if total > ShareMaxSounds {
		return nil, nil, ShareSummary{}, errors.New("that profile's sounds are too big")
	}
	// run it through the same checks as any imported profile
	pb, _ := json.Marshal(map[string]any{"profiles": []*Profile{sf.Profile}})
	ps, err := ParseProfiles(pb)
	if err != nil || len(ps) != 1 {
		return nil, nil, ShareSummary{}, errors.New("that profile is damaged")
	}
	p := ps[0]
	sum := ShareSummary{Name: p.Name, Pages: len(p.Pages), Sounds: len(sf.Sounds), Risky: RiskDetails(p)}
	for _, pg := range p.Pages {
		sum.Keys += len(pg.Keys)
	}
	eachAction(p, func(_ string, a *Action) {
		if a.Type == "sound" && strings.HasPrefix(a.Path, shareSoundToken) {
			if _, ok := sf.Sounds[strings.TrimPrefix(a.Path, shareSoundToken)]; !ok {
				a.Path = ""
			}
		} else if a.Type == "sound" {
			sum.MissingSounds++
		}
	})
	return p, sf.Sounds, sum, nil
}

// SaveShareSounds writes carried sounds into dir and points the profile's sound keys at them.
func SaveShareSounds(p *Profile, sounds map[string][]byte, dir string, write func(path string, b []byte) error) error {
	saved := map[string]string{}
	var firstErr error
	eachAction(p, func(_ string, a *Action) {
		if a.Type != "sound" || !strings.HasPrefix(a.Path, shareSoundToken) {
			return
		}
		name := strings.TrimPrefix(a.Path, shareSoundToken)
		if path, ok := saved[name]; ok {
			a.Path = path
			return
		}
		data, ok := sounds[name]
		if !ok || !shareSoundName.MatchString(name) {
			a.Path = ""
			return
		}
		path := filepath.Join(dir, name)
		if err := write(path, data); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			a.Path = ""
			return
		}
		saved[name] = path
		a.Path = path
	})
	return firstErr
}
