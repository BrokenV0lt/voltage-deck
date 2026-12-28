//go:build windows

package main

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
	"unsafe"
)

// The app's connection to a Voltage Screen. Only runs while it's turned on in Settings → Deck → Screen.

var screen struct {
	mu    sync.Mutex
	stop  chan struct{} // nil = off
	poke  chan struct{} // something on show may have changed
	press chan byte     // a deck key was pressed
	info  *ScreenInfo   // nil = not connected
	up    *ScreenUpload // an update on its way (only the connection's goroutine touches what's inside)
	pct   int
	note  string // shown while the screen restarts
}

func screenStatus() string {
	screen.mu.Lock()
	defer screen.mu.Unlock()
	switch {
	case screen.stop == nil:
		return "Off"
	case screen.up != nil && screen.up.Active():
		return fmt.Sprintf("Updating %d%%. Keep the screen near your PC.", screen.pct)
	case screen.info == nil && screen.note != "":
		return screen.note
	case screen.info == nil:
		return "Looking for the screen…"
	case screen.info.Battery < 0:
		return "Connected"
	}
	s := fmt.Sprintf("Connected, battery %d%%", screen.info.Battery)
	if screen.info.USB {
		s += ", charging"
	}
	return s
}

// screenUpdateState says what the Update button should offer: "" (nothing connected), "new", "same", "usb" or "busy".
func screenUpdateState() (state, have, next string) {
	fwOnce.Do(func() { fwMajor, fwMinor, fwSize, fwErr = screenFwInfo(screenFw) })
	next = fmt.Sprintf("%d.%d", fwMajor, fwMinor)
	screen.mu.Lock()
	defer screen.mu.Unlock()
	if screen.up != nil && screen.up.Active() {
		return "busy", "", next
	}
	i := screen.info
	if i == nil || fwErr != nil {
		return "", "", next
	}
	switch {
	case i.TooOld():
		state = "usb"
	case fwMajor > i.Major || (fwMajor == i.Major && fwMinor > i.Minor):
		state = "new"
	default:
		state = "same"
	}
	return state, i.Version(), next
}

var (
	fwOnce                   sync.Once
	fwMajor, fwMinor, fwSize int
	fwErr                    error
)

// screenStartUpdate sends the bundled software to the connected screen.
func screenStartUpdate() {
	if st, _, _ := screenUpdateState(); st != "new" && st != "same" {
		return
	}
	screen.mu.Lock()
	screen.up, screen.pct = NewScreenUpload(screenFw, fwSize), 0
	screen.mu.Unlock()
	screenPoke()
	screenUITick()
}

// screenApply starts or stops the connection to match the settings.
func screenApply(on bool) {
	screen.mu.Lock()
	defer screen.mu.Unlock()
	if on && screen.stop == nil {
		screen.stop, screen.poke, screen.press = make(chan struct{}), make(chan struct{}, 1), make(chan byte, 8)
		go screenLoop(screen.stop, screen.poke, screen.press)
	} else if !on && screen.stop != nil {
		close(screen.stop)
		screen.stop, screen.info = nil, nil
	}
}

// screenPoke says the page, a name or a light may have changed. Cheap, call it freely.
func screenPoke() {
	screen.mu.Lock()
	defer screen.mu.Unlock()
	if screen.stop != nil {
		select {
		case screen.poke <- struct{}{}:
		default:
		}
	}
}

func screenPress(i int) {
	screen.mu.Lock()
	defer screen.mu.Unlock()
	if screen.stop != nil {
		select {
		case screen.press <- byte(i):
		default:
		}
	}
}

// appScreenColors is the app's color way and mode, for the screen.
func appScreenColors() ScreenColors {
	return ScreenThemeColors(wallSettings().Theme, ResolveMode(themeMode, themeMatch, themeMatch && windowsUsesLight()))
}

func (a *App) screenView() ScreenView {
	var live [NumKeys]KeyLive
	if liveShown == [2]int{a.cfg.ActiveProfile, a.page} {
		live = keyLive
	}
	s := wallSettings() // changes in the Settings window show on the screen right away
	pc, _ := os.Hostname()
	return MakeScreenView(a.prof(), a.page, s, ScreenColorsFrom(s, appScreenColors()), live, linkUp() || a.deckState == DeckReady, pc)
}

func findScreenPath() string {
	for _, p := range hidPaths() {
		h := call(pCreateFileW, wptr(p), 0, 0x1|0x2, 0, 3, 0, 0)
		if h == ^uintptr(0) {
			continue
		}
		var pp uintptr
		ok := false
		if call(pHidD_GetPreparsedData, h, uintptr(unsafe.Pointer(&pp))) != 0 {
			var caps hidpCaps
			if call(pHidP_GetCaps, pp, uintptr(unsafe.Pointer(&caps))) == 0x110000 {
				ok = caps.UsagePage == vdLinkUsagePage && caps.Usage == vsUsage && caps.OutputLen == vsLen+1 && caps.InputLen == vsLen+1
			}
			call(pHidD_FreePreparsedData, pp)
		}
		call(pCloseHandle, h)
		if ok {
			return p
		}
	}
	return ""
}

func screenLoop(stop, poke chan struct{}, press chan byte) {
	for {
		if p := findScreenPath(); p != "" {
			screenTalk(p, stop, poke, press)
			screen.mu.Lock()
			if screen.stop == stop {
				screen.info = nil
				app.later(screenUITick)
			}
			screen.mu.Unlock()
		}
		select {
		case <-stop:
			return
		case <-time.After(4 * time.Second): // looking opens every HID device, so not too often
		}
	}
}

// screenTalk runs one connection until the screen goes away or the feature is turned off.
func screenTalk(path string, stop, poke chan struct{}, press chan byte) {
	const rw = 0x80000000 | 0x40000000
	rd := call(pCreateFileW, wptr(path), rw, 0x1|0x2, 0, 3, 0, 0)
	if rd == ^uintptr(0) {
		return
	}
	wr := call(pCreateFileW, wptr(path), rw, 0x1|0x2, 0, 3, 0, 0)
	if wr == ^uintptr(0) {
		call(pCloseHandle, rd)
		return
	}
	in, gone := make(chan []byte, 16), make(chan struct{})
	go func() {
		defer close(gone)
		buf := make([]byte, vsLen+1)
		for {
			var n uint32
			if call(pReadFile, rd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&n)), 0) == 0 || n < 7 {
				return
			}
			select {
			case in <- append([]byte(nil), buf[1:n]...):
			default:
			}
		}
	}()
	defer func() {
		call(pCancelIoEx, rd, 0)
		call(pCloseHandle, rd)
		call(pCloseHandle, wr)
	}()
	send := func(m []byte) bool {
		pkt := append([]byte{vsReport}, m...)
		var n uint32
		return call(pWriteFile, wr, uintptr(unsafe.Pointer(&pkt[0])), uintptr(len(pkt)), uintptr(unsafe.Pointer(&n)), 0) != 0
	}
	sent := screenSent{}
	var todo [][]byte
	known := false // it answered, so we know which software it has
	old := false
	look := func() { // work out what the screen is missing
		if !known || old {
			return
		}
		var v ScreenView
		app.uiDo(func() { v = app.screenView() })
		if len(v.Pages) > 0 {
			todo = sent.missing(v)
		}
	}
	upload := func() *ScreenUpload {
		screen.mu.Lock()
		defer screen.mu.Unlock()
		if screen.up != nil && screen.up.Active() {
			return screen.up
		}
		return nil
	}
	begun := (*ScreenUpload)(nil)
	progress := func(u *ScreenUpload) {
		screen.mu.Lock()
		tell := screen.pct != u.Percent() || !u.Active()
		screen.pct = u.Percent()
		screen.mu.Unlock()
		if tell {
			app.later(screenUITick)
		}
		if u.Done {
			screen.mu.Lock()
			screen.note = "Updated. The screen is restarting…"
			screen.mu.Unlock()
			app.toast("The screen has the new software. It restarts by itself.", false)
		} else if u.Err != "" {
			app.toast(u.Err, true)
		}
	}
	defer func() {
		if u := upload(); u != nil {
			if u.begun {
				screen.mu.Lock()
				u.Err = "The connection was lost during the update. The screen still has its old software. Try again."
				screen.mu.Unlock()
				app.toast(u.Err, true)
			}
			app.later(screenUITick)
		}
	}()
	ping := time.NewTicker(5 * time.Second)
	defer ping.Stop()
	second := time.NewTicker(time.Second) // catches changes nobody poked about
	defer second.Stop()
	go_ := make(chan struct{})
	close(go_)
	if !send(vsMsg(vsPing)) {
		return
	}
	for {
		var more chan struct{} // ready when there's something to send
		var next []byte
		u := upload()
		if u != nil && begun != u {
			begun = u
			next = u.Begin()
		} else if u != nil {
			screen.mu.Lock()
			next = u.Next()
			screen.mu.Unlock()
		} else if len(todo) > 0 {
			next = todo[0]
		}
		if next != nil && u != nil { // an update has the line to itself
			if !send(next) {
				return
			}
			select {
			case <-stop:
				return
			case <-gone:
				return
			case m := <-in:
				if m[0] == vsUpdAck {
					screen.mu.Lock()
					u.Ack(m)
					screen.mu.Unlock()
					progress(u)
				}
			default:
			}
			continue
		}
		if next != nil {
			more = go_
		}
		ok := true
		select {
		case <-stop:
			return
		case <-gone:
			return
		case <-more:
			if ok = send(next); ok {
				sent.mark(next)
				todo = todo[1:]
			}
		case <-poke:
			look()
		case <-second.C:
			if u != nil {
				screen.mu.Lock()
				u.Tick()
				screen.mu.Unlock()
				if !u.Active() {
					ok = send(vsMsg(vsUpdStop))
					progress(u)
				}
			} else {
				look()
			}
		case <-ping.C:
			if u == nil {
				ok = send(vsMsg(vsPing))
			}
		case k := <-press:
			if u == nil && !old {
				ok = send(vsMsg(vsFlash, k))
			}
		case m := <-in:
			switch m[0] {
			case vsTap:
				if k, pg := int(m[1]), int(m[2]); k < NumKeys && !old {
					app.later(func() {
						if pg != app.page && pg < len(app.prof().Pages) { // tapped right after a swipe
							app.gotoPage(fmt.Sprint(pg + 1))
						}
						app.pressKey(k)
					})
				}
			case vsGoto:
				if !old {
					app.later(func() { app.gotoPage(fmt.Sprint(int(m[1]) + 1)) })
				}
			case vsUpdAck:
				if u != nil {
					screen.mu.Lock()
					u.Ack(m)
					screen.mu.Unlock()
					progress(u)
				}
			case vsInfo:
				i := parseScreenInfo(m)
				screen.mu.Lock()
				first := screen.info == nil
				if screen.stop == stop {
					screen.info, screen.note = i, ""
				}
				screen.mu.Unlock()
				if first {
					app.later(screenUITick)
				}
				known, old = true, i.TooOld()
				if !i.HasPage && len(todo) == 0 { // it's new here, or it restarted
					clear(sent)
					look()
				}
			}
		}
		if !ok {
			return
		}
	}
}

// ---------- Settings → Deck → Screen (beta) and Screen colors ----------

// screenUI is the open Screen settings page, refreshed while things happen.
var screenUI struct {
	pop     *Popup
	box     uintptr
	shows   string
	rebuild func()
}

func screenUITick() {
	u := &screenUI
	if u.pop == nil || app.popup != u.pop || u.box == 0 || call(pIsWindow, u.box) == 0 {
		return
	}
	if st, have, _ := screenUpdateState(); st+have != u.shows {
		u.rebuild()
		return
	}
	if t := screenStatus(); app.cfg.Settings.Screen && t != getText(u.box) {
		setText(u.box, t)
	}
}

func settingsScreen(ed *Editor, ws *Settings, rebuild func()) {
	ed.toggleAt("Use a Voltage Screen", ed.x, ed.y, 300, ws.Screen, func(on bool) { ws.Screen = on; rebuild() })
	ed.y += 40
	ed.note("A small Bluetooth touch screen that shows what each key does. Tap to press a key, swipe to change pages. It runs on a Waveshare ESP32-S3-Touch-LCD-1.69.", 2)
	if !ws.Screen {
		return
	}
	ed.y += 2
	ed.caption("Status")
	status := screenStatus()
	if !app.cfg.Settings.Screen {
		status = "Press Save to turn it on"
	}
	box := ed.box(status, 34)
	st, have, next := screenUpdateState()
	screenUI.pop, screenUI.box, screenUI.shows, screenUI.rebuild = app.popup, box, st+have, rebuild
	switch st {
	case "new":
		ed.buttonAt("Update to "+next, ed.x, ed.y, 150, 34, "primary", screenStartUpdate)
		ed.noteAt("It has version "+have+". Takes a few minutes over Bluetooth.", ed.x+164, ed.y+9, ed.w-164)
	case "same":
		ed.buttonAt("Install again", ed.x, ed.y, 130, 34, "normal", screenStartUpdate)
		ed.noteAt("Up to date (version "+have+").", ed.x+144, ed.y+9, ed.w-144)
	case "usb":
		ed.noteAt("This screen has the first software. Install the new one once over USB; after that it updates here.", ed.x, ed.y+2, ed.w)
	case "busy":
		ed.noteAt("The screen restarts by itself when it's done.", ed.x, ed.y+2, ed.w)
	default:
		ed.noteAt("First time: Windows Settings → Bluetooth → Add device → Bluetooth → Voltage Screen.", ed.x, ed.y+2, ed.w)
	}
	ed.y += 48
	ed.caption("Brightness")
	names, vals, sel := []string{}, []int{20, 40, 60, 80, 100}, 3
	for i, v := range vals {
		names = append(names, fmt.Sprintf("%d%%", v))
		if v == ws.ScreenBright {
			sel = i
		}
	}
	ed.comboAt(ed.x, ed.y, 120, names, sel, false, func(i int, _ string) {
		if i >= 0 {
			ws.ScreenBright = vals[i]
			screenPoke()
		}
	})
	ed.y += 44
	ed.toggleAt("Remember this PC", ed.x, ed.y, 300, !ws.ScreenAnyPC, func(on bool) { ws.ScreenAnyPC = !on; screenPoke() })
	ed.y += 36
	ed.note("The screen goes back to the last PC it was connected to and isn't offered to others. For another PC, hold its power button and tap Connect another PC.", 2)
	ed.toggleAt("Turn the picture upside down", ed.x, ed.y, 300, ws.ScreenFlip, func(on bool) { ws.ScreenFlip = on; screenPoke() })
	ed.y += 40
	ed.note("Hold the screen's power button to shut it down. It dims after 45 seconds and turns off after 3 minutes; touch it, change pages or press a deck key to wake it.", 2)
}

// settingsScreenColors is the look of the screen: the app's colors, or its own. The screen keeps them when it's off.
func settingsScreenColors(ed *Editor, ws *Settings, rebuild func()) {
	px, top := ed.x+ed.w-196, ed.y
	ed.toggleAt("Sync with the app's colors", ed.x, ed.y, 310, !ws.ScreenOwn, func(on bool) {
		ws.ScreenOwn = !on
		screenPoke()
		rebuild()
	})
	ed.y += 40
	var prev uintptr
	changed := func() {
		call(pInvalidateRect, prev, 0, 0)
		screenPoke()
	}
	w := ed.w
	ed.w = 320
	if !ws.ScreenOwn {
		ed.note("The screen always looks like the app. Change the app's colors under Appearance, or turn this off to give the screen its own.", 3)
	} else {
		ed.caption("Theme")
		for i, t := range ThemePresets {
			c := ScreenThemeColors(t, "tinted-dark")
			h := ed.buttonAt(t.Preset, ed.x+(i%2)*164, ed.y+(i/2)*40, 156, 34, "chip", func() {
				ws.ScreenBg, ws.ScreenKeys, ws.ScreenText, ws.ScreenMain = bytesHex(c.Bg), bytesHex(c.Key), bytesHex(c.Text), bytesHex(c.Main)
				screenPoke()
				rebuild()
			})
			buttons[h].color, buttons[h].color2 = hexColor(t.Accent), hexColor(t.Accent2)
			buttons[h].on = strings.EqualFold(ws.ScreenMain, t.Accent) && strings.EqualFold(ws.ScreenBg, bytesHex(c.Bg))
		}
		ed.y += (len(ThemePresets)+1)/2*40 + 8
		ed.caption("Make it your own")
		for _, r := range []struct {
			name string
			v    *string
		}{{"Main color", &ws.ScreenMain}, {"Background", &ws.ScreenBg}, {"Keys", &ws.ScreenKeys}, {"Text", &ws.ScreenText}} {
			r := r
			ed.create("STATIC", r.name, SS_LEFT|0x200, 0, ed.x, ed.y, 120, 30, nil)
			sw := ed.buttonAt("", ed.x+130, ed.y, 64, 30, "swatch", func() {
				if c := pickColor(app.popup.hwnd, *r.v); c != "" {
					*r.v = c
					screenPoke()
					rebuild()
				}
			})
			buttons[sw].color = hexColor(*r.v)
			h := ed.editAt(*r.v, ed.x+204, ed.y, 110, 30, 0, func(s string) {
				if c, ok := validHex(s); ok && c != *r.v {
					*r.v = c
					buttons[sw].color = hexColor(c)
					call(pInvalidateRect, sw, 0, 1)
					changed()
				}
			})
			call(pSendMessageW, h, EM_SETLIMITTEXT, 7, 0)
			ed.y += 36
		}
		ed.y += 4
	}
	ed.toggleAt("Main color on every key", ed.x, ed.y, 310, ws.ScreenOneColor, func(on bool) { ws.ScreenOneColor = on; changed() })
	ed.y += 36
	ed.note("Off: each key keeps its own color. Changes show on the screen right away. Save keeps them, on the screen too.", 2)
	prev = ed.buttonAt("", px, top+4, 196, 168, "scrprev", nil)
	ed.w = w
}

// drawScreenPreview is a small picture of the screen.
func drawScreenPreview(p painter, r RECT) {
	s := wallSettings()
	c := ScreenColorsFrom(s, appScreenColors())
	col := func(b [3]byte) uintptr { return rgb(b[0], b[1], b[2]) }
	bg, key, text, main := col(c.Bg), col(c.Key), col(c.Text), col(c.Main)
	p.round(r, S(40), bg, cLine, int(S(1)))
	pg := app.curPage()
	p.text(pg.Name, RECT{r.Left + S(16), r.Top + S(6), r.Left + S(110), r.Top + S(26)}, app.fTitle, text, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
	p.text("82%", RECT{r.Right - S(70), r.Top + S(6), r.Right - S(16), r.Top + S(26)}, app.fKeySmall, mix(text, bg, 0.35), DT_SINGLELINE|DT_VCENTER|DT_RIGHT)
	p.round(RECT{r.Left + S(118), r.Top + S(14), r.Left + S(128), r.Top + S(18)}, S(4), main, main, 0)
	for i, k := range pg.Keys {
		x, y := r.Left+S(5+i%4*47), r.Top+S(29+i/4*45)
		kr := RECT{x, y, x + S(45), y + S(43)}
		if k.Label == "" && !usable(k.Action) {
			f := mix(bg, key, 0.4)
			p.round(kr, S(20), f, f, 0)
			continue
		}
		stripe := hexColor(k.Color)
		if c.One {
			stripe = main
		}
		p.round(kr, S(20), key, key, 0)
		tc := text
		if contrast(text, key) < 2.5 {
			tc = readableOn(key)
		}
		p.text(k.Label, RECT{kr.Left + S(2), kr.Top + S(6), kr.Right - S(2), kr.Bottom - S(12)}, app.fTiny, tc, DT_CENTER|DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
		p.round(RECT{kr.Left + S(14), kr.Bottom - S(8), kr.Right - S(14), kr.Bottom - S(5)}, S(3), stripe, stripe, 0)
	}
}
