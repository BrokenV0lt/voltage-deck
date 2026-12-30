//go:build windows

package main

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

// The app's connection to a Voltage Screen. Only runs while it's turned on in Settings → Deck → Screen.

var screen struct {
	mu      sync.Mutex
	stop    chan struct{} // nil = off
	poke    chan struct{} // something on show may have changed
	press   chan byte     // a deck key was pressed
	look    chan struct{} // Windows says a device came or went
	info    *ScreenInfo   // nil = not connected
	up      *ScreenUpload // an update on its way (only the connection's goroutine touches what's inside)
	pct     int
	note    string // shown while the screen restarts
	wired   bool   // connected over the cable
	quiet   int    // boards on a cable that don't answer: without the software, or with an old version
	failed  string // why the last update or install didn't work
	install int    // over USB: 0 = no, 1 = asked for, 2 = busy
}

func screenStatus() string {
	screen.mu.Lock()
	defer screen.mu.Unlock()
	switch {
	case screen.stop == nil:
		return "Off"
	case screen.install != 0:
		return fmt.Sprintf("Installing %d%%. Don't unplug the screen.", screen.pct)
	case screen.up != nil && screen.up.Active() && screen.wired:
		return fmt.Sprintf("Updating %d%%. Don't unplug the screen.", screen.pct)
	case screen.up != nil && screen.up.Active():
		return fmt.Sprintf("Updating %d%%. Keep the screen near your PC.", screen.pct)
	case screen.info == nil && screen.note != "":
		return screen.note
	case screen.info == nil && screen.quiet > 0:
		return "Plugged in, but it needs the screen software"
	case screen.info == nil:
		return "No screen connected"
	}
	how := "Connected over Bluetooth"
	if screen.wired {
		how = "Connected over USB"
	}
	if screen.info.Battery < 0 {
		return how
	}
	s := fmt.Sprintf("%s, battery %d%%", how, screen.info.Battery)
	if screen.info.USB {
		s += ", charging"
	}
	return s
}

// screenUpdateState says what the Update button should offer: "" (nothing connected), "new", "same", "usb" (plug it in first),
// "cable" (plugged in, without software that answers) or "busy".
func screenUpdateState() (state, have, next string) {
	fwOnce.Do(func() { fwMajor, fwMinor, fwSize, fwErr = screenFwInfo(screenFw) })
	next = fmt.Sprintf("%d.%d", fwMajor, fwMinor)
	screen.mu.Lock()
	defer screen.mu.Unlock()
	if screen.install != 0 || (screen.up != nil && screen.up.Active()) {
		return "busy", "", next
	}
	i := screen.info
	if screen.quiet > 0 && (i == nil || i.TooOld()) {
		return "cable", "", next
	}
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
	screen.up, screen.pct, screen.failed = NewScreenUpload(screenFw, fwSize), 0, ""
	screen.mu.Unlock()
	screenPoke()
	screenUITick()
}

// screenApply starts or stops the connection to match the settings.
func screenApply(on bool) {
	screen.mu.Lock()
	defer screen.mu.Unlock()
	if on && screen.stop == nil {
		screen.stop, screen.poke, screen.press, screen.look = make(chan struct{}), make(chan struct{}, 1), make(chan byte, 8), make(chan struct{}, 1)
		go screenLoop(screen.stop, screen.poke, screen.look, screen.press)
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
	if screen.stop != nil && screenProfiles.Load() == 0 {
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

// screenProfiles is which of the screen's Profiles pages is open (0 = none, it shows the deck's page).
var screenProfiles atomic.Int32

// onScreenGoto handles a swipe to a page: one of the profile's own, or the list of profiles after them.
func (a *App) onScreenGoto(pg int) {
	if own := len(a.prof().Pages); pg >= own {
		if len(a.cfg.Profiles) > 1 {
			screenProfiles.Store(int32(pg - own + 1))
		}
		screenPoke()
		return
	}
	a.gotoPage(fmt.Sprint(pg + 1))
}

// onScreenKey handles a tap on key k of page pg.
func (a *App) onScreenKey(k, pg int, held bool) {
	if own := len(a.prof().Pages); pg >= own {
		screenProfiles.Store(0) // back to the deck's page, also when it's the same profile
		a.gotoProfile((pg-own)*NumKeys+k, true)
		screenPoke()
		return
	}
	if pg != a.page || screenProfiles.Load() != 0 { // tapped right after a swipe
		a.gotoPage(fmt.Sprint(pg + 1))
	}
	a.onScreenTap(k, held)
}

func (a *App) screenView() ScreenView {
	var live [NumKeys]KeyLive
	if liveShown == [2]int{a.cfg.ActiveProfile, a.page} {
		live = keyLive
	}
	s := wallSettings() // changes in the Settings window show on the screen right away
	pc, _ := os.Hostname()
	v := MakeScreenView(a.prof(), a.page, s, ScreenColorsFrom(s, appScreenColors()), live, linkUp() || a.deckState == DeckReady, pc)
	v.AddProfiles(a.cfg.Profiles, a.cfg.ActiveProfile, int(screenProfiles.Load()))
	return v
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

// screenLink is one open connection, over Bluetooth or the cable.
type screenLink struct {
	send  func(m []byte) bool
	in    chan []byte
	gone  chan struct{} // closed when the screen went away
	close func()
	wired bool
}

// cable is what's known about boards on USB cables. Only the loop's goroutine changes it, under screen.mu.
type cableState struct {
	tries map[string]int       // ports that didn't answer, and how often they were asked
	last  map[string]time.Time // when
	quiet int                  // how many of them look like boards without the screen's software
}

// Looking for a screen opens every HID device, so it's not done all the time: only a few looks when the app starts and
// when Windows says a device came or went. A device may need a few seconds before it answers.
const (
	screenLooks    = 4
	screenLookGap  = 2 * time.Second
	screenBackWait = 5 * time.Second // a paired screen that's off or away: Windows doesn't tell when it's back, so ask that one
)

func screenLoop(stop, poke, look chan struct{}, press chan byte) {
	cable := &cableState{tries: map[string]int{}, last: map[string]time.Time{}}
	known := ""         // the paired screen
	left := screenLooks // looks to go
	for {
		if screenInstallWanted() {
			screenInstall()
			clear(cable.tries)
			clear(cable.last)
			left = screenLooks
		}
		var l *screenLink
		if left > 0 {
			left--
			if l = cable.find(); l == nil {
				known = findScreenPath()
			}
		}
		if l == nil && known != "" {
			l = openScreenHID(known)
		}
		if l != nil {
			talked := screenTalk(l, cable, stop, poke, look, press)
			l.close()
			screen.mu.Lock()
			if screen.stop == stop {
				screen.info, screen.wired = nil, false
				app.later(screenUITick)
			}
			screen.mu.Unlock()
			if talked {
				left = screenLooks // it may be restarting, or moving to the cable
			}
		}
		var next <-chan time.Time // nil = wait for Windows
		switch {
		case left > 0:
			next = time.After(screenLookGap)
		case known != "":
			next = time.After(screenBackWait)
		}
		for wait := true; wait; {
			select {
			case <-stop:
				return
			case <-poke: // maybe an install; otherwise there's nobody to tell
				wait = !screenInstallWanted()
			case <-look:
				left, wait = screenLooks, false
				time.Sleep(300 * time.Millisecond) // these come in bunches
			case <-next:
				wait = false
			}
		}
	}
}

// screenLook looks for a screen: at the start, and when Windows says a device came or went.
func screenLook() {
	screen.mu.Lock()
	on, look := screen.stop != nil, screen.look
	screen.mu.Unlock()
	if on {
		select {
		case look <- struct{}{}:
		default:
		}
		return
	}
	if s := &app.cfg.Settings; !s.Screen && !s.ScreenOff {
		select {
		case screenFindAsk <- struct{}{}:
		default:
		}
		screenFindOnce.Do(func() { go screenFinder() })
	}
}

var (
	screenFindAsk  = make(chan struct{}, 1)
	screenFindOnce sync.Once
)

// screenFinder turns the screen on the first time one shows up on this PC. It sleeps until screenLook wakes it.
func screenFinder() {
	asked := map[string]int{} // boards on a cable, so another kind of ESP32 board isn't bothered again and again
	for range screenFindAsk {
		for i := 0; i < screenLooks; i++ {
			if i > 0 {
				time.Sleep(screenLookGap)
			}
			wanted := false
			app.uiDo(func() { wanted = !app.cfg.Settings.Screen && !app.cfg.Settings.ScreenOff })
			if !wanted {
				break
			}
			if findScreenPath() == "" && !screenOnCable(asked) {
				continue
			}
			app.uiDo(func() {
				if s := &app.cfg.Settings; !s.Screen && !s.ScreenOff {
					s.Screen = true
					app.save() // starts the connection too
					app.toast("Found your Voltage Screen and turned it on.", false)
				}
			})
			break
		}
	}
}

// screenOnCable asks each newly plugged-in board of the right kind whether it's a Voltage Screen, a few times at most.
func screenOnCable(asked map[string]int) bool {
	ports := screenPorts()
	for p := range asked {
		if !slices.Contains(ports, p) {
			delete(asked, p)
		}
	}
	for _, p := range ports {
		if asked[p] >= 3 {
			continue
		}
		asked[p]++
		if l := openScreenCable(p); l != nil {
			l.close()
			return true
		}
	}
	return false
}

// due lists the ports worth asking now. onlyNew leaves out the ones that never answer.
func (c *cableState) due(onlyNew bool) []string {
	ports := screenPorts()
	quiet := 0
	for p := range c.tries {
		found := false
		for _, q := range ports {
			found = found || p == q
		}
		if !found {
			delete(c.tries, p)
			delete(c.last, p)
		} else if c.tries[p] >= 2 {
			quiet++
		}
	}
	screen.mu.Lock()
	changed := screen.quiet != quiet
	screen.quiet = quiet
	if quiet > 0 && quiet == len(ports) {
		screen.note = "" // it had its chance to restart
	}
	screen.mu.Unlock()
	if changed {
		app.later(screenUITick)
	}
	var out []string
	for _, p := range ports {
		if time.Since(c.last[p]) >= time.Second && !(onlyNew && c.tries[p] >= 3) {
			out = append(out, p)
		}
	}
	return out
}

// find looks for a screen that answers on a cable.
func (c *cableState) find() *screenLink {
	for _, p := range c.due(false) {
		c.last[p] = time.Now()
		if l := openScreenCable(p); l != nil {
			delete(c.tries, p)
			delete(c.last, p)
			return l
		}
		c.tries[p]++
	}
	return nil
}

// openScreenCable opens a port and returns a link if a Voltage Screen answers on it.
func openScreenCable(path string) *screenLink {
	c, err := openCom(path)
	if err != nil {
		return nil
	}
	l := &screenLink{in: make(chan []byte, 64), gone: make(chan struct{}), wired: true}
	quit := make(chan struct{})
	done := make(chan struct{})
	l.close = func() {
		close(quit)
		<-done
		c.Close()
	}
	l.send = func(m []byte) bool { return c.Write(wirePack(m)) == nil }
	go func() {
		defer close(done)
		var ps wireParser
		for {
			select {
			case <-quit:
				return
			default:
			}
			d, err := c.Read(100 * time.Millisecond)
			if err != nil {
				close(l.gone)
				return
			}
			for _, m := range ps.Feed(d) {
				select {
				case l.in <- m:
				case <-quit:
					return
				}
			}
		}
	}()
	for try := 0; try < 3; try++ {
		if !l.send(vsMsg(vsPing)) {
			break
		}
		select {
		case m := <-l.in:
			if m[0] == vsInfo {
				l.in <- m // the session wants to see it too
				return l
			}
		case <-l.gone:
			try = 3
		case <-time.After(500 * time.Millisecond):
		}
	}
	l.close()
	return nil
}

func openScreenHID(path string) *screenLink {
	const rw = 0x80000000 | 0x40000000
	rd := call(pCreateFileW, wptr(path), rw, 0x1|0x2, 0, 3, 0, 0)
	if rd == ^uintptr(0) {
		return nil
	}
	wr := call(pCreateFileW, wptr(path), rw, 0x1|0x2, 0, 3, 0, 0)
	if wr == ^uintptr(0) {
		call(pCloseHandle, rd)
		return nil
	}
	l := &screenLink{in: make(chan []byte, 16), gone: make(chan struct{})}
	go func() {
		defer close(l.gone)
		buf := make([]byte, vsLen+1)
		for {
			var n uint32
			if call(pReadFile, rd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&n)), 0) == 0 || n < 7 {
				return
			}
			select {
			case l.in <- append([]byte(nil), buf[1:n]...):
			default:
			}
		}
	}()
	l.close = func() {
		call(pCancelIoEx, rd, 0)
		call(pCloseHandle, rd)
		call(pCloseHandle, wr)
	}
	l.send = func(m []byte) bool {
		pkt := append([]byte{vsReport}, m...)
		var n uint32
		return call(pWriteFile, wr, uintptr(unsafe.Pointer(&pkt[0])), uintptr(len(pkt)), uintptr(unsafe.Pointer(&n)), 0) != 0
	}
	return l
}

func screenInstallWanted() bool {
	screen.mu.Lock()
	defer screen.mu.Unlock()
	return screen.install == 1
}

// screenInstall puts the software on the one board on a cable, with the chip's own loader.
func screenInstall() {
	fail := func(t string) {
		screen.mu.Lock()
		screen.install, screen.failed = 0, t
		screen.mu.Unlock()
		app.toast(t, true)
		app.later(screenUITick)
	}
	ports := screenPorts()
	if len(ports) != 1 {
		if len(ports) == 0 {
			fail("No screen found on USB. Use a cable that carries data, not a charge-only one.")
		} else {
			fail("There's more than one board like this plugged in. Leave only the screen connected.")
		}
		return
	}
	screen.mu.Lock()
	screen.install, screen.pct = 2, 0
	screen.mu.Unlock()
	app.later(screenUITick)
	c, err := openCom(ports[0])
	if err == nil {
		err = InstallScreenUSB(c, func(p int) {
			screen.mu.Lock()
			tell := p != screen.pct
			screen.pct = p
			screen.mu.Unlock()
			if tell {
				app.later(screenUITick)
			}
		})
		c.Close()
	}
	if err != nil {
		fail(upperFirst(err.Error()) + ".")
		return
	}
	screen.mu.Lock()
	screen.install, screen.note = 0, "Installed. The screen is starting…"
	screen.mu.Unlock()
	app.toast("The screen's software is installed. It starts by itself.", false)
	app.later(screenUITick)
	time.Sleep(2 * time.Second)
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + strings.TrimSuffix(s[1:], ".")
}

// screenStartInstall installs over USB.
func screenStartInstall() {
	screen.mu.Lock()
	screen.install, screen.pct, screen.failed = 1, 0, ""
	screen.mu.Unlock()
	screenPoke()
	screenUITick()
}

// screenTalk runs one connection until the screen goes away or the feature is turned off.
// It returns whether the screen answered.
func screenTalk(l *screenLink, cable *cableState, stop, poke, look chan struct{}, press chan byte) (talked bool) {
	send, in, gone := l.send, l.in, l.gone
	heard := time.Now()
	sent := screenSent{}
	var todo [][]byte
	plugged := 0   // looks for a new cable to go
	known := false // it answered, so we know which software it has
	old := false
	check := func() { // work out what the screen is missing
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
		defer func() {
			if tell {
				app.later(screenUITick)
			}
		}()
		if u.Done {
			screen.mu.Lock()
			screen.note = "Updated. The screen is restarting…"
			screen.mu.Unlock()
			app.toast("The screen has the new software. It restarts by itself.", false)
		} else if u.Err != "" {
			screen.mu.Lock()
			screen.failed = u.Err
			screen.mu.Unlock()
			app.toast(u.Err, true)
		}
	}
	defer func() {
		if u := upload(); u != nil {
			if u.begun {
				screen.mu.Lock()
				u.Err = "The connection was lost during the update. The screen still has its old software. Try again."
				screen.failed = u.Err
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
		if u == nil && begun != nil && begun.Done && l.wired {
			return // it restarts, and a cable doesn't show that by itself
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
			if screenInstallWanted() {
				return
			}
			check()
		case <-look:
			if !l.wired {
				plugged = 2
			}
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
				check()
			}
		case <-ping.C:
			if u == nil {
				if l.wired && time.Since(heard) > 12*time.Second {
					return // the port is there but the screen isn't talking: it restarted, or it's off
				}
				if plugged > 0 {
					plugged--
					if len(cable.due(true)) > 0 {
						return // something was plugged in: the cable goes first
					}
				}
				ok = send(vsMsg(vsPing))
			}
		case k := <-press:
			if u == nil && !old {
				ok = send(vsMsg(vsFlash, k))
			}
		case m := <-in:
			switch m[0] {
			case vsTap:
				if k, pg, held := int(m[1]), int(m[2]), m[3] == 1; k < NumKeys && !old {
					app.later(func() { app.onScreenKey(k, pg, held) })
				}
			case vsGoto:
				if !old {
					app.later(func() { app.onScreenGoto(int(m[1])) })
				}
			case vsUpdAck:
				if u != nil {
					screen.mu.Lock()
					u.Ack(m)
					screen.mu.Unlock()
					progress(u)
				}
			case vsInfo:
				heard = time.Now()
				i := parseScreenInfo(m)
				screen.mu.Lock()
				first := screen.info == nil
				if screen.stop == stop {
					screen.info, screen.note, screen.wired = i, "", l.wired
				}
				screen.mu.Unlock()
				if first {
					app.later(screenUITick)
				}
				known, talked, old = true, true, i.TooOld()
				if !i.HasPage && len(todo) == 0 { // it's new here, or it restarted
					clear(sent)
					check()
				}
			}
		}
		if !ok {
			return
		}
	}
}

// ---------- Settings → Deck → Screen (beta) and Screen colors ----------

func settingsScreen(ed *Editor, ws *Settings, rebuild func()) {
	ed.toggleAt("Use a Voltage Screen", ed.x, ed.y, 300, ws.Screen, func(on bool) { ws.Screen, ws.ScreenOff = on, !on; rebuild() })
	ed.y += 40
	ed.note("A small touch screen that shows what each key does, over Bluetooth or a USB cable. Tap to press a key, swipe to change pages. After the last page you can pick another profile. It turns on by itself when it's found. Made for the Waveshare ESP32-S3-Touch-LCD-1.69.", 3)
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
	screenShow(box, rebuild, func() string {
		if !app.cfg.Settings.Screen {
			return status
		}
		return screenStatus()
	})
	switch st {
	case "new":
		ed.buttonAt("Update to "+next, ed.x, ed.y, 150, 34, "primary", showScreenUpdatePopup)
		ed.noteAt("It has version "+have+". See what's new first, then update.", ed.x+164, ed.y+9, ed.w-164)
	case "same":
		ed.noteAt("Screen software "+have+", up to date. More under Screen updates.", ed.x, ed.y+2, ed.w)
	case "usb":
		ed.noteAt("This screen has very old software. Plug it in with a USB cable to update it.", ed.x, ed.y+2, ed.w)
	case "cable":
		ed.buttonAt("Install "+next+" over USB", ed.x, ed.y, 180, 34, "primary", showScreenUpdatePopup)
		ed.noteAt("Takes about a minute. Your pairing and colors stay.", ed.x+194, ed.y+9, ed.w-194)
	case "busy":
		ed.noteAt("The screen restarts by itself when it's done.", ed.x, ed.y+2, ed.w)
	default:
		ed.noteAt("Plug it in with a USB data cable, or pair it: Windows Settings → Bluetooth → Add device.", ed.x+130, ed.y+2, ed.w-130)
		ed.buttonAt("Look again", ed.x, ed.y, 116, 32, "normal", screenLook)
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
