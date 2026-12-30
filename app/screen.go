package main

import (
	"bytes"
	"compress/zlib"
	_ "embed"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"io"
	"math"
	"strings"
	"unicode/utf8"
)

// Voltage Screen (beta): a wireless touch screen that shows the names of the current page's keys.
// It pairs with Windows as a Bluetooth HID device with one private 63-byte report each way, and keeps every
// page in its own memory. Mirrors screen/fw/main/proto.h.

const (
	vsUsage    = 0x62 // usage page 0xFF60, like the deck's link
	vsReport   = 1
	vsLen      = 63
	vsLabelLen = 16
	vsNameLen  = 32
	vsPages    = 16 // pages the screen has room for

	vsPage     = 0x10
	vsLabels   = 0x11
	vsShow     = 0x12
	vsState    = 0x13
	vsFlash    = 0x14
	vsSet      = 0x15
	vsPing     = 0x16
	vsTheme    = 0x17
	vsPC       = 0x18
	vsUpdBegin = 0x19
	vsUpdData  = 0x1A
	vsUpdEnd   = 0x1B
	vsUpdStop  = 0x1C
	vsTap      = 0x20
	vsGoto     = 0x21
	vsInfo     = 0x22
	vsUpdAck   = 0x23

	vsDeck  = 1
	vsLive  = 2
	vsRec   = 4
	vsMuted = 8

	vsUpdChunk  = 59
	vsUpdWindow = 24 // pieces on their way before waiting for an answer
)

// the screen's answers during an update
const (
	vsUOK = iota
	vsUFailed
	vsUDone
	vsUBattery
	vsUAgain
)

type screenKey struct {
	RGB   [3]byte
	Label string
	Hold  bool // it does something when held
}

type screenPage struct {
	Name string
	Keys [NumKeys]screenKey
}

// ScreenColors is how the screen looks.
type ScreenColors struct {
	Bg, Key, Text, Main [3]byte
	One                 bool // every key's stripe uses the main color
}

// ScreenView is everything the screen shows.
type ScreenView struct {
	Page     int
	Pages    []screenPage
	Colors   ScreenColors
	Lit      uint16
	Flags    byte
	Bright   int
	Flip     bool
	Remember bool
	PC       string
}

func rgbBytes(hex string) [3]byte {
	r, g, b := hexRGB(hex)
	return [3]byte{byte(r + 0.5), byte(g + 0.5), byte(b + 0.5)}
}

// cutText shortens s to n bytes without splitting a character.
func cutText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// ScreenThemeColors is a color way for the small screen. The background is clearly tinted with the theme's color:
// the app's own near-black backgrounds all look the same there.
func ScreenThemeColors(t Theme, mode string) ScreenColors {
	e := EffectiveTheme(t, mode)
	if mode == "light" || (mode == "dark" && !isPreset(t)) { // plain light, or colors someone picked by hand: as they are
		key := e.Panel
		if mode == "dark" {
			key = mixHex(e.Panel, "#ffffff", 0.08)
		}
		return ScreenColors{Bg: rgbBytes(e.Bg), Key: rgbBytes(key), Text: rgbBytes(e.Text), Main: rgbBytes(e.Accent)}
	}
	h := hueOf(t.Accent)
	r, g, b := hexRGB(t.Accent)
	sat := math.Min(1, 1.5*(math.Max(r, math.Max(g, b))-math.Min(r, math.Min(g, b)))/255) // a grey theme stays grey
	bg, key, text := hslHex(h, 0.62*sat, 0.15), hslHex(h, 0.46*sat, 0.26), hslHex(h, 0.35*sat, 0.96)
	if mode == "tinted-light" {
		bg, key, text = hslHex(h, 0.70*sat, 0.82), hslHex(h, 0.70*sat, 0.95), hslHex(h, 0.45*sat, 0.12)
	}
	return ScreenColors{Bg: rgbBytes(bg), Key: rgbBytes(key), Text: rgbBytes(text), Main: rgbBytes(t.Accent)}
}

func isPreset(t Theme) bool {
	for _, p := range ThemePresets {
		if p.Accent == t.Accent && p.Bg == t.Bg && p.Panel == t.Panel {
			return true
		}
	}
	return false
}

func mixHex(a, b string, t float64) string {
	r, g, bl := hexRGB(a)
	r2, g2, b2 := hexRGB(b)
	return fmt.Sprintf("#%02x%02x%02x", int(r+(r2-r)*t+0.5), int(g+(g2-g)*t+0.5), int(bl+(b2-bl)*t+0.5))
}

func bytesHex(c [3]byte) string { return fmt.Sprintf("#%02x%02x%02x", c[0], c[1], c[2]) }

// ScreenColorsFrom is the look from the settings: the app's own colors, or the screen's own.
func ScreenColorsFrom(s *Settings, app ScreenColors) ScreenColors {
	c := app
	if s.ScreenOwn {
		c = ScreenColors{Bg: rgbBytes(s.ScreenBg), Key: rgbBytes(s.ScreenKeys), Text: rgbBytes(s.ScreenText), Main: rgbBytes(s.ScreenMain)}
	}
	c.One = s.ScreenOneColor
	return c
}

// usesGesture says whether holding (or double-tapping) the key does something of its own. Keyboard and MIDI keys never do.
func (k *Key) usesGesture(g Gesture) bool {
	if k == nil || k.Action != nil && (k.Action.Type == "kbd" || k.Action.Type == "midi") {
		return false
	}
	a := k.Hold
	if g == GestureDouble {
		a = k.Double
	}
	return a != nil && a.Type != "" && a.Type != "none"
}

// MakeScreenView describes a profile's pages. live is each key's OBS light on the open page.
func MakeScreenView(p *Profile, page int, s *Settings, colors ScreenColors, live [NumKeys]KeyLive, deck bool, pc string) ScreenView {
	v := ScreenView{Page: page, Colors: colors, Bright: s.ScreenBright, Flip: s.ScreenFlip, Remember: !s.ScreenAnyPC, PC: cutText(pc, vsNameLen)}
	if v.Bright < 5 || v.Bright > 100 {
		v.Bright = 80
	}
	if deck {
		v.Flags |= vsDeck
	}
	for n, pg := range p.Pages {
		sp := screenPage{Name: cutText(pg.Name, vsNameLen)}
		for i, k := range pg.Keys {
			sp.Keys[i] = screenKey{rgbBytes(k.Color), cutText(k.Label, vsLabelLen), k.usesGesture(GestureHold)}
			if k.Label == "" && k.Action != nil && k.Action.Type != "none" {
				sp.Keys[i].Label = cutText(Summary(k.Action), vsLabelLen)
			}
			if n != page {
				continue
			}
			if live[i] == LiveOn || live[i] == LiveAlert {
				v.Lit |= 1 << i
			}
			if live[i] == LiveAlert && k.Action != nil {
				switch k.Action.Type {
				case "obs_stream":
					v.Flags |= vsLive
				case "obs_record":
					v.Flags |= vsRec
				case "obs_mute":
					v.Flags |= vsMuted
				}
			}
		}
		v.Pages = append(v.Pages, sp)
	}
	return v
}

// AddProfiles puts one or more pages after the profile's own ones, with a key for every profile. show is which of them
// is open (1 = the first, 0 = none). The deck doesn't know about these pages.
func (v *ScreenView) AddProfiles(ps []*Profile, active, show int) {
	if len(ps) < 2 {
		return
	}
	own := len(v.Pages)
	for at := 0; at < len(ps) && len(v.Pages) < vsPages; at += NumKeys {
		sp := screenPage{Name: "Profiles"}
		for i := range sp.Keys {
			sp.Keys[i].RGB = v.Colors.Main
			if at+i < len(ps) {
				if sp.Keys[i].Label = cutText(ps[at+i].Name, vsLabelLen); strings.TrimSpace(sp.Keys[i].Label) == "" {
					sp.Keys[i].Label = fmt.Sprintf("Profile %d", at+i+1)
				}
			}
		}
		v.Pages = append(v.Pages, sp)
	}
	if show > 0 && own+show <= len(v.Pages) {
		v.Page, v.Lit = own+show-1, 0
		if i := active - (show-1)*NumKeys; i >= 0 && i < NumKeys {
			v.Lit = 1 << i
		}
	}
}

func vsMsg(b ...byte) []byte {
	m := make([]byte, vsLen)
	copy(m, b)
	return m
}

func boolByte(b bool) byte {
	if b {
		return 1
	}
	return 0
}

func pageMessages(v ScreenView, n int) [][]byte {
	pg := v.Pages[n]
	m := vsMsg(vsPage, byte(n), byte(len(v.Pages)))
	copy(m[3:3+vsNameLen], pg.Name)
	out := [][]byte{m}
	for i := 0; i < NumKeys; i += 3 {
		m := vsMsg(vsLabels, byte(n), byte(i))
		for j := 0; j < 3; j++ {
			k, at := pg.Keys[i+j], 3+j*(3+vsLabelLen)
			copy(m[at:], k.RGB[:])
			copy(m[at+3:at+3+vsLabelLen], k.Label)
			m[60] |= boolByte(k.Hold) << j
		}
		out = append(out, m)
	}
	return out
}

// screenSent remembers what the screen already has, so only changes are sent.
type screenSent map[[3]byte]string

func vsSlot(m []byte) [3]byte {
	switch m[0] {
	case vsPage:
		return [3]byte{m[0], m[1]}
	case vsLabels:
		return [3]byte{m[0], m[1], m[2]}
	}
	return [3]byte{m[0]}
}

func (s screenSent) mark(m []byte) { s[vsSlot(m)] = string(m) }

// missing lists what to send so the screen has v: the look and the open page first, then the other pages.
func (s screenSent) missing(v ScreenView) [][]byte {
	var out [][]byte
	add := func(m []byte) bool {
		if s[vsSlot(m)] == string(m) {
			return false
		}
		out = append(out, m)
		return true
	}
	c := v.Colors
	add(vsMsg(vsTheme, c.Bg[0], c.Bg[1], c.Bg[2], c.Key[0], c.Key[1], c.Key[2], c.Text[0], c.Text[1], c.Text[2], c.Main[0], c.Main[1], c.Main[2], boolByte(c.One)))
	add(vsMsg(vsSet, byte(v.Bright), boolByte(v.Flip), boolByte(v.Remember)))
	changed := false
	for _, m := range pageMessages(v, v.Page) {
		changed = add(m) || changed
	}
	show := vsMsg(vsShow, byte(v.Page))
	if !add(show) && changed {
		out = append(out, show)
	}
	add(vsMsg(vsState, byte(v.Lit), byte(v.Lit>>8), v.Flags, byte(v.Page)))
	pc := vsMsg(vsPC)
	copy(pc[1:1+vsNameLen], v.PC)
	add(pc)
	for i := 1; i < len(v.Pages); i++ { // nearest first: that's where the next swipe goes
		for _, m := range pageMessages(v, (v.Page+i)%len(v.Pages)) {
			add(m)
		}
	}
	return out
}

// ScreenInfo is what the screen says about itself.
type ScreenInfo struct {
	Major, Minor int
	Battery      int // -1 = no battery
	USB          bool
	HasPage      bool
}

func (i *ScreenInfo) Version() string { return fmt.Sprintf("%d.%d", i.Major, i.Minor) }

// TooOld says the screen has the very first software, which can't be updated from here.
func (i *ScreenInfo) TooOld() bool { return i.Major == 0 && i.Minor < 2 }

func parseScreenInfo(m []byte) *ScreenInfo {
	i := &ScreenInfo{Major: int(m[1]), Minor: int(m[2]), Battery: int(m[3]), USB: m[4] == 1, HasPage: m[5] == 1}
	if m[3] > 100 {
		i.Battery = -1
	}
	return i
}

// ---------- updating the screen's software ----------

// The screen's software, packed (screen/build.sh).
//
//go:embed fw/voltage-screen.z
var screenFw []byte

// screenFwInfo unpacks the software once to learn its version and size.
func screenFwInfo(z []byte) (major, minor, size int, err error) {
	r, err := zlib.NewReader(bytes.NewReader(z))
	if err != nil {
		return
	}
	d, err := io.ReadAll(r)
	if err != nil {
		return
	}
	if len(d) < 256 || d[0] != 0xE9 || string(d[80:94]) != "voltage_screen" {
		return 0, 0, 0, fmt.Errorf("not the screen's software")
	}
	_, err = fmt.Sscanf(string(bytes.TrimRight(d[48:80], "\x00")), "%d.%d", &major, &minor)
	return major, minor, len(d), err
}

// ScreenUpload hands the software over piece by piece. The screen says which piece it wants next.
type ScreenUpload struct {
	z              []byte
	size           int
	next, acked    int
	begun, ended   bool
	Done           bool
	Err            string
	silent, resent int
}

func NewScreenUpload(z []byte, size int) *ScreenUpload { return &ScreenUpload{z: z, size: size} }

func (u *ScreenUpload) Percent() int { return u.acked * 100 / len(u.z) }

func (u *ScreenUpload) Active() bool { return !u.Done && u.Err == "" }

// Begin is the first message. Nothing more goes out until it's answered.
func (u *ScreenUpload) Begin() []byte {
	m := vsMsg(vsUpdBegin)
	binary.LittleEndian.PutUint32(m[1:], uint32(len(u.z)))
	binary.LittleEndian.PutUint32(m[5:], uint32(u.size))
	binary.LittleEndian.PutUint32(m[9:], crc32.ChecksumIEEE(u.z))
	return m
}

// Next is the next message to send, or nil to wait for an answer.
func (u *ScreenUpload) Next() []byte {
	switch {
	case !u.Active() || !u.begun || u.ended:
		return nil
	case u.acked >= len(u.z):
		u.ended = true
		return vsMsg(vsUpdEnd)
	case u.next >= len(u.z) || u.next-u.acked >= vsUpdWindow*vsUpdChunk:
		return nil
	}
	m := vsMsg(vsUpdData, byte(u.next), byte(u.next>>8), byte(u.next>>16))
	u.next += copy(m[4:4+vsUpdChunk], u.z[u.next:])
	return m
}

// Ack takes the screen's answer.
func (u *ScreenUpload) Ack(m []byte) {
	if !u.Active() {
		return
	}
	at := int(m[1]) | int(m[2])<<8 | int(m[3])<<16
	u.silent = 0
	switch m[4] {
	case vsUFailed:
		u.Err = "The screen couldn't use the update. It still has its old software."
	case vsUBattery:
		u.Err = "The screen's battery is too low. Charge it to 20% or plug it in first."
	case vsUDone:
		u.acked, u.Done = len(u.z), true
	case vsUOK, vsUAgain:
		if at > len(u.z) || (u.begun && at < u.acked) {
			return
		}
		if at > u.acked {
			u.resent = 0
		}
		u.begun, u.acked = true, at
		if m[4] == vsUAgain || u.next < at {
			u.next = at
		}
	}
}

// Tick is called every second: pieces that got no answer are sent again, a few times.
func (u *ScreenUpload) Tick() {
	if !u.Active() {
		return
	}
	limit := 4
	if u.ended {
		limit = 15 // it's checking the whole thing
	}
	if u.silent++; u.silent < limit {
		return
	}
	u.silent = 0
	if u.resent++; u.ended && u.resent <= 2 {
		u.ended = false // maybe the last message got lost: say it again
		return
	} else if u.resent > 5 || !u.begun || u.ended {
		u.Err = "The screen stopped answering. It still has its old software. Keep it near your PC and try again."
		return
	}
	u.next = u.acked
}
