package main

// Data model, defaults, load/save, and the keys.json that turns the deck into "PC mode".
// Cross-platform so it can be unit-tested anywhere.

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const AppName = "Voltage Deck"

// AppVersion is bumped for every release; the update checker compares against it.
var AppVersion = "2.6.0"

// UpdateURL points at the release channel (a GitHub "releases/latest" API URL or a small JSON file:
// {"version":"1.2.0","url":"https://.../Voltage Deck.exe","notes":"...","sha256":"..."}).
// Set at build time with -ldflags "-X main.UpdateURL=...". Empty = update checks disabled.
var UpdateURL = "https://brokenv0lt.github.io/voltage-deck/latest.json"

const NumKeys = 12

type Action struct {
	Type    string    `json:"type"`              // see ActionTypes
	Keys    []string  `json:"keys,omitempty"`    // hotkey, kbd
	Text    string    `json:"text,omitempty"`    // text
	Enter   bool      `json:"enter,omitempty"`   // text
	Code    string    `json:"code,omitempty"`    // media
	Path    string    `json:"path,omitempty"`    // launch, sound
	Args    string    `json:"args,omitempty"`    // launch
	URL     string    `json:"url,omitempty"`     // website
	Volume  int       `json:"volume,omitempty"`  // sound 1..100
	Scene   string    `json:"scene,omitempty"`   // obs_scene, obs_source
	Input   string    `json:"input,omitempty"`   // obs_mute
	Source  string    `json:"source,omitempty"`  // obs_source
	Mode    string    `json:"mode,omitempty"`    // toggle|start|stop|mute|unmute|show|hide|pause
	To      string    `json:"to,omitempty"`      // page: next|prev|1..8 ; profile: name
	Ms      int       `json:"ms,omitempty"`      // delay
	Secs    int       `json:"secs,omitempty"`    // twitch_ad
	Device  string    `json:"device,omitempty"`  // sound: output device name ("" = the app's sound output)
	Restart bool      `json:"restart,omitempty"` // sound: pressing again while it plays stops it
	Num     int       `json:"num,omitempty"`     // midi: note or control number, 0..127
	Chan    int       `json:"chan,omitempty"`    // midi: channel 1..16
	Vel     int       `json:"vel,omitempty"`     // midi: how hard a note is hit, 1..127
	Steps   []*Action `json:"steps,omitempty"`   // multi
	A       *Action   `json:"a,omitempty"`       // toggle
	B       *Action   `json:"b,omitempty"`       // toggle
}

type Key struct {
	Label  string  `json:"label"`
	Color  string  `json:"color"`
	Icon   string  `json:"icon,omitempty"` // a KeyIcons ID, shown on the key in the app
	Action *Action `json:"action"`
	Hold   *Action `json:"hold,omitempty"`   // while held ≥ HoldMs (Voltage firmware only)
	Double *Action `json:"double,omitempty"` // two quick presses (Voltage firmware only)
}

// ActionFor is the key's action for a gesture (nil when the key has none).
func (k *Key) ActionFor(g Gesture) *Action {
	switch g {
	case GestureHold:
		return k.Hold
	case GestureDouble:
		return k.Double
	}
	return k.Action
}

// Clone is a deep copy of the key.
func (k *Key) Clone() *Key {
	if k == nil {
		return &Key{Color: "#555b6b", Action: &Action{Type: "none"}}
	}
	c := &Key{Label: k.Label, Color: k.Color, Icon: k.Icon, Action: k.Action.Clone()}
	if k.Hold != nil {
		c.Hold = k.Hold.Clone()
	}
	if k.Double != nil {
		c.Double = k.Double.Clone()
	}
	return c
}

// BlankKey is an empty key.
func BlankKey() *Key { return &Key{Color: "#555b6b", Action: &Action{Type: "none"}} }

type Page struct {
	Name string `json:"name"`
	Keys []*Key `json:"keys"`
}

type Profile struct {
	Name  string   `json:"name"`
	Apps  []string `json:"apps"` // exe names that auto-select this profile, e.g. "cs2.exe"
	Pages []*Page  `json:"pages"`
}

type Settings struct {
	OBSEnabled       bool   `json:"obsEnabled"`
	OBSHost          string `json:"obsHost"`
	OBSPort          int    `json:"obsPort"`
	OBSPassword      string `json:"obsPassword"`
	AutoSwitch       bool   `json:"autoSwitch"`
	StartWithWindows bool   `json:"startWithWindows"`
	CloseToTray      bool   `json:"closeToTray"`
	TrayTipShown     bool   `json:"trayTipShown"`

	DeckName       string `json:"deckName"`
	Theme          Theme  `json:"theme"`
	FlashKeys      bool   `json:"flashKeys"`
	Notifications  bool   `json:"notifications"`
	CheckUpdates   bool   `json:"checkUpdates"`
	SkippedVersion string `json:"skippedVersion,omitempty"`
	// NoAutoBackup turns off the daily automatic backup (on unless turned off).
	NoAutoBackup bool   `json:"noAutoBackup,omitempty"`
	Screen       bool   `json:"screen,omitempty"`    // the wireless Voltage Screen (beta); turned on when one is found
	ScreenOff    bool   `json:"screenOff,omitempty"` // the user turned it off: don't turn it on by itself
	ScreenBright int    `json:"screenBright,omitempty"`
	ScreenFlip   bool   `json:"screenFlip,omitempty"`
	ScreenAnyPC  bool   `json:"screenAnyPC,omitempty"`  // off: the screen goes back to the last PC by itself
	ScreenNoNews bool   `json:"screenNoNews,omitempty"` // don't say when the screen has an update
	ScreenSkip   string `json:"screenSkip,omitempty"`   // screen software version the user skipped
	// the screen's look: the app's colors unless ScreenOwn
	ScreenOwn      bool     `json:"screenOwn,omitempty"`
	ScreenBg       string   `json:"screenBg,omitempty"`
	ScreenKeys     string   `json:"screenKeys,omitempty"`
	ScreenText     string   `json:"screenText,omitempty"`
	ScreenMain     string   `json:"screenMain,omitempty"`
	ScreenOneColor bool     `json:"screenOneColor,omitempty"`
	CustomColors   []string `json:"customColors,omitempty"`
	FirstRunDone   bool     `json:"firstRunDone"`

	// Shortcuts: optional keyboard shortcuts for switching pages. Keys: "next", "prev", "page1".."page8", "show".
	// Nothing is preset — the user records their own in Settings → Shortcuts.
	Shortcuts map[string][]string `json:"shortcuts,omitempty"`
	// OBSPasswordProtected is the OBS password encrypted with Windows DPAPI (only this Windows account can read it).
	OBSPasswordProtected string `json:"obsPasswordProtected,omitempty"`
	// Twitch (beta): the Client ID of the user's own app at dev.twitch.tv, and the sign-in encrypted with DPAPI.
	TwitchClientID string `json:"twitchClientId,omitempty"`
	SoundOutput    string `json:"soundOutput,omitempty"` // sound board output device name ("" = Windows default)
	FixedVolume    string `json:"fixedVolume,omitempty"` // output device that holds Windows at 100%, so volume keys turn the apps instead
	IconApplied    string `json:"iconApplied,omitempty"` // which app version last put the custom icon on the shortcuts
	TwitchAuth     string `json:"twitchAuth,omitempty"`
	// BoardPicks remembers "this board is…" choices, keyed by the board's unique ID (from boot_out.txt).
	BoardPicks map[string]string `json:"boardPicks,omitempty"`
	// LastBoard is the board last seen with its drive visible; shown while the drive is hidden.
	LastBoard *SavedBoard `json:"lastBoard,omitempty"`
	// Icon is the color way of the app's own icon (desktop shortcut, Start menu, taskbar, tray).
	Icon IconStyle `json:"icon"`
	// Mode is how the color way is shown: "dark" (the theme's own colors), "light", "tinted-dark" or "tinted-light".
	Mode string `json:"mode,omitempty"`
	// MatchWindows switches dark and light (and tinted dark and tinted light) with Windows' own setting.
	MatchWindows bool `json:"matchWindows,omitempty"`
	// FixedTextSize ignores Windows' text size setting (Accessibility → Text size).
	FixedTextSize bool `json:"fixedTextSize,omitempty"`
	// Wallpaper is a picture behind the app: the name of our copy in the settings folder ("" = none).
	Wallpaper string `json:"wallpaper,omitempty"`
	WallFit   string `json:"wallFit,omitempty"`   // fill, fit, center or tile
	WallDim   int    `json:"wallDim,omitempty"`   // percent darker, 0–80
	WallSolid bool   `json:"wallSolid,omitempty"` // solid panels instead of see-through ones
	WallName  string `json:"wallName,omitempty"`  // the picture's original file name, shown in Settings
}

// AppearanceModes are the modes offered in Settings → Appearance.
var AppearanceModes = []struct{ ID, Name string }{
	{"dark", "Dark"}, {"light", "Light"}, {"tinted-dark", "Tinted dark"}, {"tinted-light", "Tinted light"},
}

// ResolveMode is the mode actually shown, given Windows' light/dark setting.
func ResolveMode(mode string, matchWindows, windowsLight bool) string {
	switch mode {
	case "light", "tinted-dark", "tinted-light":
	default:
		mode = "dark"
	}
	if matchWindows {
		tinted := strings.HasPrefix(mode, "tinted-")
		switch {
		case tinted && windowsLight:
			mode = "tinted-light"
		case tinted:
			mode = "tinted-dark"
		case windowsLight:
			mode = "light"
		default:
			mode = "dark"
		}
	}
	return mode
}

// IsLightMode says whether a resolved mode has light surfaces.
func IsLightMode(mode string) bool { return mode == "light" || mode == "tinted-light" }

// EffectiveTheme is the color way as shown in a mode: the accents stay, the surfaces and text follow the mode.
// "dark" keeps the theme's own background, panel and text colors exactly.
func EffectiveTheme(t Theme, mode string) Theme {
	h := hueOf(t.Accent)
	switch mode {
	case "light":
		t.Bg, t.Panel, t.Text = "#f2f3f5", "#ffffff", "#15171c"
	case "tinted-light":
		t.Bg, t.Panel, t.Text = hslHex(h, 0.55, 0.94), hslHex(h, 0.60, 0.985), hslHex(h, 0.35, 0.12)
	case "tinted-dark":
		t.Bg, t.Panel, t.Text = hslHex(h, 0.30, 0.06), hslHex(h, 0.28, 0.095), hslHex(h, 0.30, 0.94)
	}
	return t
}

// hueOf is the hue (0–360) of a #rrggbb color.
func hueOf(hex string) float64 {
	r, g, b := hexRGB(hex)
	r, g, b = r/255, g/255, b/255
	mx, mn := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
	d := mx - mn
	if d == 0 {
		return 0
	}
	var x float64
	switch mx {
	case r:
		x = math.Mod((g-b)/d, 6)
	case g:
		x = (b-r)/d + 2
	default:
		x = (r-g)/d + 4
	}
	return math.Mod(x*60+360, 360)
}

// hslHex turns hue (degrees), saturation and lightness (0–1) into #rrggbb.
func hslHex(h, s, l float64) string {
	c := (1 - math.Abs(2*l-1)) * s
	x := c * (1 - math.Abs(math.Mod(h/60, 2)-1))
	m := l - c/2
	var r, g, b float64
	switch {
	case h < 60:
		r, g = c, x
	case h < 120:
		r, g = x, c
	case h < 180:
		g, b = c, x
	case h < 240:
		g, b = x, c
	case h < 300:
		r, b = x, c
	default:
		r, b = c, x
	}
	to := func(v float64) int { return int(math.Round((v + m) * 255)) }
	return fmt.Sprintf("#%02x%02x%02x", to(r), to(g), to(b))
}

// ShortcutSlots lists the page shortcuts offered in Settings, in display order.
var ShortcutSlots = []struct{ ID, Name string }{
	{"next", "Next page"}, {"prev", "Previous page"},
	{"page1", "Go to page 1"}, {"page2", "Go to page 2"}, {"page3", "Go to page 3"}, {"page4", "Go to page 4"},
	{"page5", "Go to page 5"}, {"page6", "Go to page 6"}, {"page7", "Go to page 7"}, {"page8", "Go to page 8"},
	{"show", "Show / hide the app"},
}

// ValidateShortcut says why a recorded combo can't be used as a global shortcut ("" = fine).
func ValidateShortcut(keys []string, others map[string][]string, self string) string {
	mods, main := 0, ""
	for _, k := range keys {
		switch k {
		case "CTRL", "ALT", "SHIFT", "WIN":
			mods++
		default:
			main = k
		}
	}
	if main == "" {
		return "Press a key along with Ctrl, Alt, Shift or Win."
	}
	fkey := strings.HasPrefix(main, "F") && len(main) > 1 && main[1] >= '0' && main[1] <= '9'
	if mods == 0 && !fkey {
		return "Add Ctrl, Alt, Shift or Win — a plain key would stop working for typing."
	}
	if mods == 3 && hasAll(keys, "CTRL", "ALT", "SHIFT") && fkey && len(main) == 3 && main >= "F13" && main <= "F24" {
		return "That combo is used by the deck's own keys."
	}
	for id, other := range others {
		if id != self && len(other) > 0 && sameKeys(other, keys) {
			return "That combo is already used by another shortcut."
		}
	}
	return ""
}

func hasAll(keys []string, want ...string) bool {
	for _, w := range want {
		found := false
		for _, k := range keys {
			if k == w {
				found = true
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func sameKeys(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	return hasAll(a, b...) && hasAll(b, a...)
}

// Theme is the app's color way. Everything else (panels, lines, muted text) is derived from these.
type Theme struct {
	Preset  string `json:"preset"`
	Accent  string `json:"accent"`  // selection, main buttons, logo bolt
	Accent2 string `json:"accent2"` // deck name, toggles, key flash
	Bg      string `json:"bg"`
	Panel   string `json:"panel"`
	Text    string `json:"text"`
}

var ThemePresets = []Theme{
	{"Voltage", "#ffc21a", "#ff7a1a", "#08090c", "#111318", "#f2f2f2"},
	{"BrokenV0lt", "#ff2a4d", "#ff8a1f", "#07080b", "#0f1117", "#f2f2f2"},
	{"Ice", "#3ec6ff", "#bfeaff", "#070a0e", "#0e141b", "#eef6fb"},
	{"Toxic", "#39ff88", "#c6ff3d", "#070b08", "#0e1511", "#effaf2"},
	{"Ultraviolet", "#9b5cff", "#ff4fd8", "#09070e", "#130f1b", "#f4f0fb"},
	{"Blaze", "#ff5a1f", "#ffc21f", "#0b0807", "#17110e", "#fbf3ee"},
	{"Sakura", "#ff6fae", "#ffd1e6", "#0d080b", "#181016", "#fbeff5"},
	{"Stealth", "#d8dde6", "#8a93a6", "#08090b", "#121419", "#e9ecf1"},
}

func PresetTheme(name string) Theme {
	for _, t := range ThemePresets {
		if strings.EqualFold(t.Preset, name) {
			return t
		}
	}
	return ThemePresets[0]
}

type Config struct {
	Version       int        `json:"version"`
	Profiles      []*Profile `json:"profiles"`
	ActiveProfile int        `json:"activeProfile"`
	Settings      Settings   `json:"settings"`
}

// ---------- catalogues used by the editor ----------

// MaxSteps is the most steps a multi-action holds.
const MaxSteps = 20

var ActionTypes = []struct{ ID, Name string }{
	{"none", "Do nothing"},
	{"hotkey", "Key combo"},
	{"kbd", "Remapped key"},
	{"midi", "MIDI note or control"},
	{"text", "Type text"},
	{"media", "Media / volume key"},
	{"launch", "Open an app or file"},
	{"website", "Open a website"},
	{"sound", "Play a sound"},
	{"obs_scene", "OBS: switch scene"},
	{"obs_mute", "OBS: mute / unmute audio"},
	{"obs_stream", "OBS: go live / end stream"},
	{"obs_record", "OBS: record"},
	{"obs_replay", "OBS: save replay"},
	{"obs_source", "OBS: show / hide a source"},
	{"twitch_clip", "Twitch: make a clip (beta)"},
	{"twitch_marker", "Twitch: stream marker (beta)"},
	{"twitch_ad", "Twitch: run an ad (beta)"},
	{"twitch_chat", "Twitch: send a chat message (beta)"},
	{"sound_stop", "Stop all sounds"},
	{"jarvis", "Jarvis"},
	{"multi", "Multi-action (several steps)"},
	{"toggle", "Toggle (alternate two actions)"},
	{"page", "Switch page"},
	{"profile", "Switch profile"},
	{"delay", "Wait"},
}

func ActionTypeName(id string) string {
	for _, t := range ActionTypes {
		if t.ID == id {
			return t.Name
		}
	}
	return id
}

var MediaCodes = []struct{ ID, Name string }{
	{"PLAY_PAUSE", "Play / pause"}, {"NEXT", "Next track"}, {"PREV", "Previous track"}, {"STOP", "Stop"},
	{"MUTE", "Mute PC volume"}, {"VOL_UP", "Volume up"}, {"VOL_DOWN", "Volume down"},
}

var Modifiers = []string{"CTRL", "SHIFT", "ALT", "WIN"}

var KeyNames = func() []string {
	k := []string{}
	for c := 'A'; c <= 'Z'; c++ {
		k = append(k, string(c))
	}
	for c := '0'; c <= '9'; c++ {
		k = append(k, string(c))
	}
	for i := 1; i <= 24; i++ {
		k = append(k, fmt.Sprintf("F%d", i))
	}
	k = append(k, "ENTER", "ESC", "BACKSPACE", "TAB", "SPACE", "DELETE", "INSERT", "HOME", "END", "PAGEUP", "PAGEDOWN",
		"UP", "DOWN", "LEFT", "RIGHT", "MINUS", "EQUAL", "LBRACKET", "RBRACKET", "BACKSLASH", "SEMICOLON", "QUOTE",
		"GRAVE", "COMMA", "PERIOD", "SLASH", "PRINTSCREEN", "SCROLLLOCK", "PAUSE", "CAPSLOCK", "MENU",
		"NUM0", "NUM1", "NUM2", "NUM3", "NUM4", "NUM5", "NUM6", "NUM7", "NUM8", "NUM9",
		"NUMPLUS", "NUMMINUS", "NUMSTAR", "NUMSLASH", "NUMPERIOD")
	return k
}()

// Key colors: 3 rows of 8, plus any custom colors the user adds.
var Palette = []string{
	"#ff2a4d", "#ff5a1f", "#ff8a1f", "#ffc21a", "#ffe94d", "#c6ff3d", "#3ddc84", "#14b8a6",
	"#22d3ee", "#3aa0ff", "#2b59ff", "#6d5cff", "#9b5cff", "#d946ef", "#ff4fd8", "#ff6fae",
	"#f2f2f2", "#c9ced8", "#8a93a6", "#555b6b", "#2a2e38", "#8b5a2b", "#c08a5a", "#7f1d1d",
}

// ---------- helpers ----------

func PrettyKeys(keys []string) string {
	out := []string{}
	for _, k := range keys {
		switch k {
		case "CTRL":
			out = append(out, "Ctrl")
		case "SHIFT":
			out = append(out, "Shift")
		case "ALT":
			out = append(out, "Alt")
		case "WIN":
			out = append(out, "Win")
		default:
			out = append(out, k)
		}
	}
	return strings.Join(out, " + ")
}

func short(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func base(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}

func Summary(a *Action) string {
	if a == nil {
		return ""
	}
	switch a.Type {
	case "kbd":
		return orDefault2(RemapText(a), "(no key set)")
	case "hotkey":
		if len(a.Keys) == 0 {
			return "(no keys set)"
		}
		return PrettyKeys(a.Keys)
	case "text":
		s := "\"" + short(a.Text, 16) + "\""
		if a.Enter {
			s += " ⏎"
		}
		return s
	case "media":
		for _, m := range MediaCodes {
			if m.ID == a.Code {
				return m.Name
			}
		}
		return "media"
	case "launch":
		if a.Path == "" {
			return "(no app chosen)"
		}
		return "open " + short(base(a.Path), 18)
	case "website":
		u := strings.TrimPrefix(strings.TrimPrefix(a.URL, "https://"), "http://")
		return short(u, 22)
	case "sound":
		if a.Path == "" {
			return "(no sound chosen)"
		}
		return "♪ " + short(base(a.Path), 18)
	case "sound_stop":
		return "stop all sounds"
	case "jarvis":
		return jarvisSummary(a)
	case "midi":
		return midiSummary(a)
	case "obs_scene":
		return "scene: " + short(a.Scene, 16)
	case "obs_mute":
		return modeWord(a.Mode) + " " + short(a.Input, 14)
	case "obs_stream":
		return map[string]string{"start": "go live", "stop": "end stream"}[a.Mode] + orDefault(a.Mode, "toggle stream")
	case "obs_record":
		return map[string]string{"start": "start rec", "stop": "stop rec", "pause": "pause rec"}[a.Mode] + orDefault(a.Mode, "toggle rec")
	case "obs_replay":
		return "save replay"
	case "obs_source":
		return modeWord(a.Mode) + " " + short(a.Source, 14)
	case "twitch_clip":
		return "make a clip"
	case "twitch_marker":
		if a.Text == "" {
			return "add a marker"
		}
		return "marker: " + short(a.Text, 14)
	case "twitch_ad":
		return fmt.Sprintf("%d s ad", AdLength(a.Secs))
	case "twitch_chat":
		return "chat: \"" + short(a.Text, 14) + "\""
	case "multi":
		return fmt.Sprintf("%d-step action", len(a.Steps))
	case "toggle":
		return "toggle: " + short(Summary(a.A), 10) + " / " + short(Summary(a.B), 10)
	case "page":
		switch a.To {
		case "next":
			return "Next page"
		case "prev":
			return "Previous page"
		}
		return "Go to page " + a.To
	case "profile":
		return "profile: " + short(a.To, 14)
	case "delay":
		return fmt.Sprintf("wait %d ms", a.Ms)
	}
	return ""
}

func orDefault(mode, def string) string {
	if mode == "" || mode == "toggle" {
		return def
	}
	return ""
}

func modeWord(m string) string {
	switch m {
	case "mute":
		return "mute"
	case "unmute":
		return "unmute"
	case "show":
		return "show"
	case "hide":
		return "hide"
	}
	return "toggle"
}

func NewAction(t string) *Action {
	a := &Action{Type: t}
	switch t {
	case "media":
		a.Code = "PLAY_PAUSE"
	case "sound":
		a.Volume = 80
	case "midi":
		a.Mode, a.Num, a.Chan, a.Vel = "note", 60, 1, 100
	case "obs_mute":
		a.Mode, a.Input = "toggle", "Mic/Aux"
	case "obs_stream", "obs_record", "obs_source":
		a.Mode = "toggle"
	case "page":
		a.To = "next"
	case "toggle":
		a.A, a.B = &Action{Type: "hotkey"}, &Action{Type: "hotkey"}
	case "delay":
		a.Ms = 200
	case "twitch_ad":
		a.Secs = 60
	case "jarvis":
		a.Mode = "talk"
	}
	return a
}

func (a *Action) Clone() *Action {
	b, _ := json.Marshal(a)
	var c Action
	json.Unmarshal(b, &c)
	return &c
}

func blankPage(name string) *Page {
	p := &Page{Name: name}
	for i := 0; i < NumKeys; i++ {
		p.Keys = append(p.Keys, &Key{Color: "#555b6b", Action: &Action{Type: "none"}})
	}
	return p
}

func hk(k ...string) *Action { return &Action{Type: "hotkey", Keys: k} }

func DefaultConfig() *Config {
	names := []string{"START", "GAME", "BRB", "END", "MIC OFF", "MIC ON", "GAME OFF", "GAME ON", "REC", "STOP REC", "GO LIVE", "END LIVE"}
	cols := []string{"#ff8a1f", "#ff8a1f", "#ff8a1f", "#ff8a1f", "#ff2a4d", "#f2f2f2", "#ff2a4d", "#f2f2f2", "#ff2a4d", "#f2f2f2", "#ff2a4d", "#ff2a4d"}
	obs := &Page{Name: "OBS"}
	for i := 0; i < NumKeys; i++ {
		obs.Keys = append(obs.Keys, &Key{Label: names[i], Color: cols[i], Action: hk("CTRL", "SHIFT", fmt.Sprintf("F%d", i+1))})
	}
	media := blankPage("Media")
	set := func(i int, label, color string, a *Action) {
		media.Keys[i] = &Key{Label: label, Color: color, Action: a}
	}
	set(0, "PLAY", "#3ddc84", &Action{Type: "media", Code: "PLAY_PAUSE"})
	set(1, "PREV", "#3ddc84", &Action{Type: "media", Code: "PREV"})
	set(2, "NEXT", "#3ddc84", &Action{Type: "media", Code: "NEXT"})
	set(3, "MUTE PC", "#3aa0ff", &Action{Type: "media", Code: "MUTE"})
	set(4, "VOL -", "#3aa0ff", &Action{Type: "media", Code: "VOL_DOWN"})
	set(5, "VOL +", "#3aa0ff", &Action{Type: "media", Code: "VOL_UP"})
	set(8, "TWITCH", "#b05cff", &Action{Type: "website", URL: "https://dashboard.twitch.tv/"})
	set(11, "< OBS", "#555b6b", &Action{Type: "page", To: "1"})
	return &Config{
		Profiles: []*Profile{{Name: "Streaming", Pages: []*Page{obs, media}}},
		Version:  2,
		Settings: Settings{OBSHost: "127.0.0.1", OBSPort: 4455, AutoSwitch: true, CloseToTray: true,
			DeckName: "My Deck", Theme: ThemePresets[0], FlashKeys: true, Notifications: true, CheckUpdates: true},
	}
}

var hexPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// Normalize repairs anything missing so the rest of the app can trust the structure.
func (c *Config) Normalize() {
	// drop nulls a hand-edited or hostile file could contain, so nothing downstream can crash on them
	ps := c.Profiles[:0]
	for _, p := range c.Profiles {
		if p != nil {
			pages := p.Pages[:0]
			for _, pg := range p.Pages {
				if pg != nil {
					pages = append(pages, pg)
				}
			}
			p.Pages = pages
			ps = append(ps, p)
		}
	}
	c.Profiles = ps
	st := &c.Settings
	for _, v := range []struct {
		c    *string
		dflt string
	}{{&st.ScreenBg, "#0b0911"}, {&st.ScreenKeys, "#1f1a2a"}, {&st.ScreenText, "#f2eefa"}, {&st.ScreenMain, "#9b5cff"}} {
		if !hexPattern.MatchString(*v.c) {
			*v.c = v.dflt
		}
	}
	if len(c.Profiles) > 50 {
		c.Profiles = c.Profiles[:50]
	}
	if len(c.Profiles) == 0 { // no usable profiles: start the default ones, but keep the settings
		c.Profiles, c.ActiveProfile = DefaultConfig().Profiles, 0
	}
	for _, p := range c.Profiles {
		if p.Name == "" {
			p.Name = "Profile"
		}
		if len(p.Pages) == 0 {
			p.Pages = []*Page{blankPage("Page 1")}
		}
		if len(p.Pages) > 8 {
			p.Pages = p.Pages[:8]
		}
		for i, pg := range p.Pages {
			if pg.Name == "" {
				pg.Name = fmt.Sprintf("Page %d", i+1)
			}
			for len(pg.Keys) < NumKeys {
				pg.Keys = append(pg.Keys, &Key{Color: "#555b6b", Action: &Action{Type: "none"}})
			}
			pg.Keys = pg.Keys[:NumKeys]
			for i, k := range pg.Keys {
				if k == nil {
					k = &Key{}
					pg.Keys[i] = k
				}
				if k.Action == nil {
					k.Action = &Action{Type: "none"}
				}
				if k.Hold != nil && (k.Hold.Type == "" || k.Hold.Type == "none") {
					k.Hold = nil
				}
				if k.Double != nil && (k.Double.Type == "" || k.Double.Type == "none") {
					k.Double = nil
				}
				if k.Color == "" {
					k.Color = "#555b6b"
				}
				if _, ok := FindKeyIcon(k.Icon); !ok {
					k.Icon = ""
				}
			}
		}
	}
	switch c.Settings.Mode {
	case "", "dark", "light", "tinted-dark", "tinted-light":
	default:
		c.Settings.Mode = ""
	}
	if c.Settings.Wallpaper != "" && !ValidWallpaperName(c.Settings.Wallpaper) {
		c.Settings.Wallpaper = "" // only ever a copy in our own settings folder
	}
	switch c.Settings.WallFit {
	case "fill", "fit", "center", "tile":
	default:
		c.Settings.WallFit = "fill"
	}
	c.Settings.WallDim = clampInt(c.Settings.WallDim, 0, 80)
	c.Settings.WallName = cleanText(c.Settings.WallName, 80)
	if c.ActiveProfile < 0 || c.ActiveProfile >= len(c.Profiles) {
		c.ActiveProfile = 0
	}
	if c.Settings.OBSPort == 0 {
		c.Settings.OBSPort = 4455
	}
	if c.Settings.OBSHost == "" {
		c.Settings.OBSHost = "127.0.0.1"
	}
	if c.Version < 2 { // settings added in 1.1
		c.Version = 2
		c.Settings.FlashKeys, c.Settings.Notifications, c.Settings.CheckUpdates = true, true, true
	}
	if strings.TrimSpace(c.Settings.DeckName) == "" {
		c.Settings.DeckName = "My Deck"
	}
	t := &c.Settings.Theme
	if t.Accent == "" || t.Bg == "" {
		*t = ThemePresets[0]
	}
	if t.Accent2 == "" {
		t.Accent2 = t.Accent
	}
	if t.Panel == "" {
		t.Panel = t.Bg
	}
	if t.Text == "" {
		t.Text = "#f2f2f2"
	}
	c.Settings.Icon.normalize()
	if len(c.Settings.CustomColors) > 8 {
		c.Settings.CustomColors = c.Settings.CustomColors[len(c.Settings.CustomColors)-8:]
	}
	c.Settings.TwitchClientID = strings.ToLower(strings.TrimSpace(c.Settings.TwitchClientID))
	if c.Settings.TwitchClientID != "" && !ValidTwitchClientID(c.Settings.TwitchClientID) {
		c.Settings.TwitchClientID = ""
	}
	if len(c.Settings.TwitchAuth) > 16<<10 {
		c.Settings.TwitchAuth = ""
	}
}

// CompareVersions returns -1, 0 or 1 for dotted versions like "1.2.0" / "v1.10".
func CompareVersions(a, b string) int {
	pa := strings.Split(strings.TrimPrefix(strings.TrimSpace(a), "v"), ".")
	pb := strings.Split(strings.TrimPrefix(strings.TrimSpace(b), "v"), ".")
	for i := 0; i < 4; i++ {
		var x, y int
		if i < len(pa) {
			fmt.Sscanf(pa[i], "%d", &x)
		}
		if i < len(pb) {
			fmt.Sscanf(pb[i], "%d", &y)
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

func ConfigDir() string {
	d, err := os.UserConfigDir() // %APPDATA% on Windows
	if err != nil {
		d = "."
	}
	return filepath.Join(d, AppName)
}

func LoadConfig(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, err
	}
	c.Normalize()
	return &c, nil
}

func SaveConfig(path string, c *Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", " ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ---------- deck (Pico) side ----------

// The deck sends Ctrl+Alt+Shift+F13..F24 for K1..K12. Nothing on a normal PC uses those, and the app
// grabs them as global hotkeys, so they work even while a game is focused.
func DeckSignal(i int) []string { return []string{"CTRL", "ALT", "SHIFT", fmt.Sprintf("F%d", 13+i)} }

// DeckKeysJSON is written to the CIRCUITPY drive (read by firmware v2).
func DeckKeysJSON(labels []string) []byte {
	type dk struct {
		Label  string  `json:"label"`
		Action *Action `json:"action"`
	}
	keys := []dk{}
	for i := 0; i < NumKeys; i++ {
		l := ""
		if i < len(labels) {
			l = labels[i]
		}
		keys = append(keys, dk{Label: l, Action: &Action{Type: "hotkey", Keys: DeckSignal(i)}})
	}
	v := map[string]any{"version": 2, "mode": "pc-app", "pages": []any{map[string]any{"name": "PC", "keys": keys}}}
	b, _ := json.MarshalIndent(v, "", " ")
	return b
}

const FirmwareMarker = "Voltage Deck v2"

// HasFirmwareMarker accepts the current firmware and the BrokenV0lt-branded one (same code).
func HasFirmwareMarker(code []byte) bool {
	return strings.Contains(string(code), FirmwareMarker)
}

func IsPCModeKeysJSON(b []byte) bool {
	return strings.Contains(string(b), `"pc-app"`) && strings.Contains(string(b), `"F13"`)
}

// riskyKeys counts keys (including steps inside multi/toggle actions) that open programs, files or websites —
// shown as a warning before importing profiles from someone else.
func riskyKeys(ps []*Profile) int {
	var risky func(a *Action) bool
	risky = func(a *Action) bool {
		if a == nil {
			return false
		}
		switch a.Type {
		case "launch", "website", "sound", "twitch_chat", "twitch_ad":
			return true
		case "jarvis":
			return a.Mode == "ask"
		}
		for _, s := range a.Steps {
			if risky(s) {
				return true
			}
		}
		return risky(a.A) || risky(a.B)
	}
	n := 0
	for _, p := range ps {
		if p == nil {
			continue
		}
		for _, pg := range p.Pages {
			if pg == nil {
				continue
			}
			for _, k := range pg.Keys {
				if k != nil && (risky(k.Action) || risky(k.Hold) || risky(k.Double)) {
					n++
				}
			}
		}
	}
	return n
}

// WebsiteURL normalizes a website action's address and only allows web links.
func WebsiteURL(raw string) (string, error) {
	u := strings.TrimSpace(raw)
	if u == "" {
		return "", fmt.Errorf("no website address set")
	}
	if i := strings.Index(u, ":"); i > 0 && !strings.Contains(u, "://") {
		// "scheme:..." without slashes (javascript:, ms-settings:, mailto:) — but allow "host:port"
		rest := u[i+1:]
		if rest == "" || rest[0] < '0' || rest[0] > '9' {
			return "", fmt.Errorf("website keys only open http:// or https:// links — use \"Open an app or file\" for anything else")
		}
	}
	if !strings.Contains(u, "://") {
		u = "https://" + u
	}
	low := strings.ToLower(u)
	if !strings.HasPrefix(low, "https://") && !strings.HasPrefix(low, "http://") {
		return "", fmt.Errorf("website keys only open http:// or https:// links — use \"Open an app or file\" for anything else")
	}
	if strings.ContainsAny(u, " \t\r\n\"") {
		return "", fmt.Errorf("that website address has spaces or quotes in it")
	}
	return u, nil
}

// SavedBoard remembers the deck's board for when its drive is hidden (normal use).
type SavedBoard struct {
	ID        string `json:"id"`
	UID       string `json:"uid"`
	CircuitPy string `json:"circuitpython"`
	Name      string `json:"name"`
	Chip      string `json:"chip"`
}

func SaveBoard(b BoardInfo) *SavedBoard {
	return &SavedBoard{ID: b.Model.ID, UID: b.UID, CircuitPy: b.CircuitPy, Name: b.Model.Name, Chip: b.Model.Chip}
}

func (s *SavedBoard) Info(picks map[string]string) BoardInfo {
	if s == nil {
		return BoardInfo{}
	}
	bi := BoardInfo{UID: s.UID, CircuitPy: s.CircuitPy}
	if m, ok := FindBoard(s.ID); ok {
		bi.Model, bi.Detected = m, true
	} else {
		bi.Model = BoardModel{ID: s.ID, Name: s.Name, Chip: s.Chip}
		bi.Detected = s.Name != ""
	}
	return ApplyPick(bi, picks)
}

// ParseProfiles reads an exported profiles file (as made by Export profiles), checked and repaired.
func ParseProfiles(b []byte) ([]*Profile, error) {
	if len(b) > 8<<20 {
		return nil, errors.New("that file is too big to be a profiles file")
	}
	var v struct {
		Profiles []*Profile `json:"profiles"`
	}
	if json.Unmarshal(b, &v) != nil {
		return nil, errors.New("that file doesn't contain any deck profiles")
	}
	ps := []*Profile{}
	for _, p := range v.Profiles {
		if p != nil {
			ps = append(ps, p)
		}
	}
	if len(ps) == 0 {
		return nil, errors.New("that file doesn't contain any deck profiles")
	}
	tmp := &Config{Profiles: ps}
	tmp.Normalize()
	return tmp.Profiles, nil
}
