//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	WM_TRAY           = WM_APP + 1
	WM_UICALL         = WM_APP + 2
	WM_SHOWMAIN       = WM_APP + 3
	WM_RECORDED       = WM_APP + 4
	WM_REFRESH        = WM_APP + 5
	WM_TOAST          = WM_APP + 6
	WM_FILLCOMBO      = WM_APP + 7
	WM_REMOTE         = WM_APP + 8 // from a jump-list launch: wp 1=page lp, 2=next page, 3=profile lp
	WM_QUITFORUPGRADE = WM_APP + 9

	SHORTCUT_BASE = 300

	TIMER_STATUS = 1
	TIMER_FG     = 2
	TIMER_FLASH  = 3
	TIMER_TOAST  = 4

	HOTKEY_BASE = 100
	BaseW       = 1200
	BaseH       = 800
)

type App struct {
	hwnd, inst                                              uintptr
	scale                                                   float64
	cfg                                                     *Config
	cfgPath                                                 string
	page, sel                                               int
	flash                                                   int
	view                                                    int // viewDeck or viewRemap
	obs                                                     *OBS
	deckState                                               DeckState
	deckDrive                                               string
	board                                                   BoardInfo
	deckHidden                                              bool
	toastMsg                                                string
	toastErr                                                bool
	toastMu                                                 sync.Mutex
	fTitle, fBody, fSmall, fKey, fKeySmall, fTiny, fCaption uintptr
	fName, fHead                                            uintptr
	hintRect                                                RECT
	moreBtn, profMenuBtn, pageMenuBtn                       uintptr

	// dragging one key onto another
	dragFrom, dragOver int
	dragging, dragDown bool
	dragX, dragY       int32

	undo                         []undoStep
	lastFg                       uintptr // the last window in front that isn't ours (for keys run from the tray pop-up)
	bBg, bPanel, bPanel2, bInput uintptr
	editor                       *Editor
	profileCombo                 uintptr
	uiMu                         sync.Mutex
	uiCalls                      map[uintptr]func()
	uiSeq                        uintptr
	manualProfile                int
	recordHook                   uintptr
	recordCB                     func([]string)
	recorded                     []string
	icon, iconSm                 uintptr
	taskbarCreated               uint32
	tabRects                     []RECT
	addTabRect                   RECT
	keyRects                     [NumKeys]RECT
	pillDeck, pillOBS            RECT
	handlers                     map[uint16]func(code uint16)
	nextID                       uint16
	popup                        *Popup
	jobs                         chan func()
	comboFill                    map[uintptr][]string
	hotkeyFails                  int
	startHidden                  bool

	// key being edited: an unsaved copy until the user clicks Save
	draft                        *Key
	dirty                        bool
	edP, edPg, edK               int
	saveBtn, discardBtn, undoBtn uintptr

	mutex       uintptr
	gearRect    RECT
	updRect     RECT
	scrRect     RECT // the screen's update badge
	update      *UpdateInfo
	justUpdated string
}

var app = &App{}

func S(v int) int32 { return int32(float64(v)*app.scale + 0.5) }

func (a *App) prof() *Profile { return a.cfg.Profiles[a.cfg.ActiveProfile] }
func (a *App) curPage() *Page {
	p := a.prof()
	if a.page >= len(p.Pages) {
		a.page = len(p.Pages) - 1
	}
	if a.page < 0 {
		a.page = 0
	}
	return p.Pages[a.page]
}
func (a *App) save() {
	// the OBS password is written encrypted (DPAPI), never as plain text
	st := &a.cfg.Settings
	pw := st.OBSPassword
	st.OBSPasswordProtected = protectString(pw)
	if st.OBSPasswordProtected != "" {
		st.OBSPassword = ""
	}
	err := SaveConfig(a.cfgPath, a.cfg)
	st.OBSPassword = pw
	a.wantDeckKeys() // keep the deck's own keys (used without the app) in step
	screenApply(st.Screen)
	screenPoke()
	if err != nil {
		a.toast("Couldn't save settings: "+err.Error(), true)
		return
	}
	autoBackupNow()
}

// ---------- cross-thread helpers ----------

func (a *App) uiDo(f func()) {
	done := make(chan struct{})
	a.uiMu.Lock()
	a.uiSeq++
	id := a.uiSeq
	a.uiCalls[id] = func() { f(); close(done) }
	a.uiMu.Unlock()
	call(pPostMessageW, a.hwnd, WM_UICALL, id, 0)
	select {
	case <-done:
	case <-time.After(8 * time.Second):
	}
}

// later runs f on the UI thread once the current message is finished (never destroy the control being clicked
// from inside its own click: Windows can then swallow the next click).
var (
	modalDepth   int
	modalPending []func()
)

// modal runs a Windows dialog; app callbacks that arrive meanwhile wait until it closes.
func modal(run func()) {
	modalDepth++
	defer func() {
		modalDepth--
		if modalDepth == 0 && len(modalPending) > 0 {
			p := modalPending
			modalPending = nil
			for _, f := range p {
				app.later(f)
			}
		}
	}()
	run()
}

func (a *App) later(f func()) {
	a.uiMu.Lock()
	a.uiSeq++
	id := a.uiSeq
	a.uiCalls[id] = f
	a.uiMu.Unlock()
	call(pPostMessageW, a.hwnd, WM_UICALL, id, 0)
}

func (a *App) uiDoErr(f func() error) error {
	var err error
	a.uiDo(func() { err = f() })
	return err
}
func (a *App) toast(msg string, isErr bool) {
	a.toastMu.Lock()
	a.toastMsg, a.toastErr = msg, isErr
	a.toastMu.Unlock()
	call(pPostMessageW, a.hwnd, WM_TOAST, 0, 0)
}

// ---------- startup ----------

func runApp() {
	runtime.LockOSThread()
	if hasArg("--uninstall") {
		call(pCoInitializeEx, 0, 2)
		runUninstall()
		return
	}
	if argValue("--run-key") == "" && maybeInstall() { // pressing a key for another app never installs anything
		return
	}
	call(pSetAppUserModelID, wptr(AppUserModelID))
	waitForOld := hasArg("--installed")
	for i, arg := range os.Args[1:] {
		switch arg {
		case "--tray":
			app.startHidden = true
		case "--updated":
			if i+2 < len(os.Args) {
				app.justUpdated = os.Args[i+2]
			} else {
				app.justUpdated = AppVersion
			}
		}
	}
	cleanupAfterUpdate()
	// single instance: bring the existing window forward instead (after an update, wait for the old one to exit)
	for tries := 0; ; tries++ {
		h, _, merr := pCreateMutexW.Call(0, 0, wptr("VoltageDeckSingleInstance"))
		if en, ok := merr.(syscall.Errno); ok && en == 183 /*ERROR_ALREADY_EXISTS*/ {
			if (app.justUpdated != "" || waitForOld) && tries < 50 {
				call(pCloseHandle, h)
				time.Sleep(100 * time.Millisecond)
				continue
			}
			if w := call(pFindWindowW, wptr("VoltageDeckMain"), 0); w != 0 {
				// launched from the taskbar jump list: pass the command to the running app
				var n int
				switch {
				case argValue("--run-key") != "":
					os.Exit(sendRunKey(w, argValue("--run-key")))
				case argValue("--import") != "":
					call(pSetForegroundWindow, w) // let the running copy take the foreground
					sendImportToRunning(w, argValue("--import"))
				case argValue("--page") != "":
					fmt.Sscanf(argValue("--page"), "%d", &n)
					call(pPostMessageW, w, WM_REMOTE, 1, uintptr(n))
				case hasArg("--next-page"):
					call(pPostMessageW, w, WM_REMOTE, 2, 0)
				case argValue("--profile") != "":
					fmt.Sscanf(argValue("--profile"), "%d", &n)
					call(pPostMessageW, w, WM_REMOTE, 3, uintptr(n))
				default:
					call(pPostMessageW, w, WM_SHOWMAIN, 0, 0)
				}
			}
			return
		}
		if argValue("--run-key") != "" { // only a running Voltage Deck presses keys
			os.Exit(runKeyNotRunning)
		}
		app.mutex = h
		break
	}
	call(pCoInitializeEx, 0, 2)
	if waitForOld {
		finishInstall()
		cleanupOriginal(argValue("--cleanup"))
	}
	call(pSetProcessDPIAware)
	call(pSetErrorMode, 0x0001) // don't pop "no disk" dialogs while scanning drives
	icc := struct{ Size, ICC uint32 }{8, 0x000000FF}
	call(pInitCommonControlsEx, uintptr(unsafe.Pointer(&icc)))
	enableDarkMenus()

	app.inst = call(pGetModuleHandleW, 0)
	app.handlers = map[uint16]func(uint16){}
	app.uiCalls = map[uintptr]func(){}
	app.comboFill = map[uintptr][]string{}
	app.nextID = 1000
	app.flash = -1
	app.jobs = make(chan func(), 64)
	go func() {
		for j := range app.jobs {
			func() { defer func() { recover() }(); j() }()
		}
	}()

	app.cfgPath = filepath.Join(ConfigDir(), "config.json")
	if c, err := LoadConfig(app.cfgPath); err == nil {
		app.cfg = c
	} else {
		app.cfg = DefaultConfig()
		app.save()
	}
	app.manualProfile = app.cfg.ActiveProfile
	if st := &app.cfg.Settings; st.OBSPasswordProtected != "" {
		st.OBSPassword = unprotectString(st.OBSPasswordProtected)
	} else if st.OBSPassword != "" {
		app.save() // upgrade a plain-text password from older versions
	}

	// DPI scale, but never taller than the screen's work area
	dc := call(pGetDC, 0)
	dpi := call(pGetDeviceCaps, dc, 90 /*LOGPIXELSY*/)
	call(pReleaseDC, 0, dc)
	app.scale = float64(dpi) / 96
	if !app.cfg.Settings.FixedTextSize {
		app.scale *= windowsTextScale() // Windows' text size setting makes the whole app bigger
	}
	var wa RECT
	call(pSystemParametersInfoW, 0x30 /*SPI_GETWORKAREA*/, 0, uintptr(unsafe.Pointer(&wa)), 0)
	if maxS := float64(wa.Bottom-wa.Top-50) / BaseH; app.scale > maxS && maxS > 0.6 {
		app.scale = maxS
	}
	if maxS := float64(wa.Right-wa.Left-24) / BaseW; app.scale > maxS && maxS > 0.6 {
		app.scale = maxS
	}
	makeResources()
	app.flash, app.dragFrom, app.dragOver, remap.hover = -1, -1, -1, -1
	applySettingsTheme(&app.cfg.Settings)

	app.icon = call(pLoadImageW, app.inst, 1, IMAGE_ICON, uintptr(call(pGetSystemMetrics, 11)), uintptr(call(pGetSystemMetrics, 12)), 0)
	app.iconSm = call(pLoadImageW, app.inst, 1, IMAGE_ICON, uintptr(call(pGetSystemMetrics, 49)), uintptr(call(pGetSystemMetrics, 50)), 0)
	if app.icon == 0 {
		app.icon = call(pLoadIconW, 0, 32512)
		app.iconSm = app.icon
	}
	if app.cfg.Settings.Icon.IsCustom() {
		loadCustomIcons(app.cfg.Settings.Icon)
	}

	wc := WNDCLASSEX{Style: 0x8 /*DBLCLKS*/, WndProc: syscall.NewCallback(mainProc), Instance: app.inst,
		Icon: app.icon, IconSm: app.iconSm, Cursor: call(pLoadCursorW, 0, IDC_ARROW), ClassName: wstr("VoltageDeckMain")}
	wc.Size = uint32(unsafe.Sizeof(wc))
	call(pRegisterClassExW, uintptr(unsafe.Pointer(&wc)))
	pc := WNDCLASSEX{Style: 0x8, WndProc: syscall.NewCallback(popupProc), Instance: app.inst, Icon: app.icon, IconSm: app.iconSm,
		Cursor: call(pLoadCursorW, 0, IDC_ARROW), ClassName: wstr("VoltageDeckPopup")}
	pc.Size = uint32(unsafe.Sizeof(pc))
	call(pRegisterClassExW, uintptr(unsafe.Pointer(&pc)))

	style := uintptr(WS_OVERLAPPED | WS_CAPTION | WS_SYSMENU | WS_MINIMIZEBOX | WS_CLIPCHILDREN)
	r := RECT{0, 0, S(BaseW), S(BaseH)}
	call(pAdjustWindowRectEx, uintptr(unsafe.Pointer(&r)), style, 0, 0)
	w, h := r.Right-r.Left, r.Bottom-r.Top
	x := wa.Left + (wa.Right-wa.Left-w)/2
	y := wa.Top + (wa.Bottom-wa.Top-h)/2
	app.hwnd = call(pCreateWindowExW, WS_EX_CONTROLPARENT, wptr("VoltageDeckMain"), wptr(AppName), style,
		uintptr(x), uintptr(y), uintptr(w), uintptr(h), 0, 0, app.inst, 0)
	darkTitleBar(app.hwnd)
	app.taskbarCreated = uint32(call(pRegisterWindowMessageW, wptr("TaskbarCreated")))

	app.obs = NewOBS()
	app.obs.OnStatus = func(bool, string) { call(pPostMessageW, app.hwnd, WM_REFRESH, 0, 0) }
	if app.cfg.Settings.OBSEnabled {
		app.obs.Start(app.cfg.Settings.OBSHost, app.cfg.Settings.OBSPort, app.cfg.Settings.OBSPassword)
	}

	buildTopControls()
	app.rebuildEditor()
	registerHotkeys()
	if n := registerShortcuts(); n > 0 {
		app.toast(fmt.Sprintf("%d page shortcut(s) are taken by another program — pick different ones in Settings → Shortcuts.", n), true)
	}
	addTray()
	updateJumpList()
	if st := &app.cfg.Settings; st.Icon.IsCustom() {
		// Put the chosen icon back on the shortcuts after an install or update (the taskbar takes its icon from
		// them), or if the icon file went missing. Only then, so Explorer isn't asked to redraw on every start.
		mark := AppVersion + "|" + iconFileName(st.Icon)
		if _, err := os.Stat(appIconPath()); err != nil || st.IconApplied != mark {
			app.later(func() {
				applyAppIcon(st.Icon)
				st.IconApplied = mark
				app.save()
			})
		}
	}
	startLink()
	screenApply(app.cfg.Settings.Screen)
	screenLook()
	startTwitch()
	app.refreshBoard()
	if f := argValue("--import"); f != "" && strings.EqualFold(filepath.Ext(f), ShareExt) {
		app.later(func() { importShareFile(f) })
	}
	call(pSetTimer, app.hwnd, TIMER_STATUS, 1500, 0)
	call(pSetTimer, app.hwnd, TIMER_FG, 700, 0)

	if !app.startHidden {
		call(pShowWindow, app.hwnd, SW_SHOWNORMAL)
		call(pUpdateWindow, app.hwnd)
		call(pSetForegroundWindow, app.hwnd)
		if app.hotkeyFails > 0 {
			app.toast(fmt.Sprintf("%d deck key code(s) are taken by another program — those keys won't work until it's closed.", app.hotkeyFails), true)
		}
	}
	updateWindowTitle()
	if app.justUpdated != "" {
		showMain()
		app.toast("Updated to version "+AppVersion+". Enjoy!", false)
	}
	if !app.cfg.Settings.FirstRunDone {
		showMain()
		openWelcome()
	}
	startUpdateChecks()

	var m MSG
	for call(pGetMessageW, uintptr(unsafe.Pointer(&m)), 0, 0, 0) > 0 {
		if app.popup != nil && call(pIsDialogMessageW, app.popup.hwnd, uintptr(unsafe.Pointer(&m))) != 0 {
			continue
		}
		call(pTranslateMessage, uintptr(unsafe.Pointer(&m)))
		call(pDispatchMessageW, uintptr(unsafe.Pointer(&m)))
	}
}

func makeResources() {
	font := func(h int, weight int, face string) uintptr {
		return call(pCreateFontW, uintptr(uint32(-S(h))), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 5 /*CLEARTYPE*/, 0, wptr(face))
	}
	// Windows 11's own font when it's there, plain Segoe UI otherwise
	text, semi, head := "Segoe UI", "Segoe UI Semibold", "Segoe UI Semibold"
	if hasFont("Segoe UI Variable Text") && hasFont("Segoe UI Variable Text Semibold") {
		text, semi, head = "Segoe UI Variable Text", "Segoe UI Variable Text Semibold", "Segoe UI Variable Text Semibold"
		if hasFont("Segoe UI Variable Display Semib") {
			head = "Segoe UI Variable Display Semib"
		}
	}
	app.fTitle = font(14, 600, semi)
	app.fBody = font(14, 400, text)
	app.fSmall = font(12, 400, text)
	app.fCaption = font(12, 600, semi)
	app.fKey = font(14, 600, semi)
	app.fKeySmall = font(11, 400, text)
	app.fTiny = font(8, 600, semi)
	app.fName = font(22, 600, head)
	app.fHead = font(20, 600, head)
}

// ---------- hotkeys from the deck ----------

func registerHotkeys() {
	app.hotkeyFails = 0
	for i := 0; i < NumKeys; i++ {
		if call(pRegisterHotKey, app.hwnd, uintptr(HOTKEY_BASE+i), MOD_CONTROL|MOD_ALT|MOD_SHIFT|MOD_NOREPEAT, uintptr(0x7C+i)) == 0 {
			app.hotkeyFails++
		}
	}
}

func (a *App) pressKey(i int) { a.pressKeyGesture(i, GestureTap) }

// flashKey lights the key in the window for a moment.
func (a *App) flashKey(i int) {
	screenPress(i)
	if a.cfg.Settings.FlashKeys {
		a.flash = i
		call(pSetTimer, a.hwnd, TIMER_FLASH, 220, 0)
		call(pInvalidateRect, a.hwnd, 0, 0)
	}
}

func (a *App) pressKeyGesture(i int, g Gesture) {
	if i < 0 || i >= NumKeys {
		return
	}
	a.flashKey(i)
	k := a.curPage().Keys[i] // always the SAVED key — unsaved edits never fire
	src := k.ActionFor(g)
	if src == nil {
		return
	}
	act := src.Clone()
	where := fmt.Sprintf("%d/%d/%d", a.cfg.ActiveProfile, a.page, i)
	if g != GestureTap {
		where += "/" + g.String()
	}
	label := k.Label
	select {
	case a.jobs <- func() {
		if err := run(act, where, 0); err != nil {
			a.toast(fmt.Sprintf("K%d %s: %s", i+1, label, err.Error()), true)
		}
	}:
	default:
	}
}

// confirmLeave runs next() now if nothing is unsaved, otherwise asks Save / Don't save / Cancel first.

// ---------- pages & profiles ----------

func (a *App) gotoPage(to string) {
	screenProfiles.Store(0)
	n := len(a.prof().Pages)
	switch to {
	case "next":
		a.page = (a.page + 1) % n
	case "prev":
		a.page = (a.page - 1 + n) % n
	default:
		var v int
		fmt.Sscanf(to, "%d", &v)
		if v >= 1 && v <= n {
			a.page = v - 1
		}
	}
	screenPoke()
	a.rebuildEditor() // keeps an unsaved draft bound to its own key
	updateTrayTip()
	updateJumpList()
	call(pInvalidateRect, a.hwnd, 0, 0)
}

func (a *App) gotoProfile(i int, manual bool) {
	if i < 0 || i >= len(a.cfg.Profiles) {
		return
	}
	if manual {
		a.manualProfile = i
	}
	if i == a.cfg.ActiveProfile {
		return
	}
	a.cfg.ActiveProfile = i
	a.page = 0
	screenProfiles.Store(0)
	call(pSendMessageW, a.profileCombo, CB_SETCURSEL, uintptr(i), 0)
	a.rebuildEditor()
	a.save()
	updateTrayTip()
	updateJumpList()
	call(pInvalidateRect, a.hwnd, 0, 0)
}

func (a *App) gotoProfileByName(name string, manual bool) {
	for i, p := range a.cfg.Profiles {
		if strings.EqualFold(p.Name, name) {
			a.gotoProfile(i, manual)
			return
		}
	}
	a.toast("No profile called \""+name+"\"", true)
}

func (a *App) autoSwitch() {
	if !a.cfg.Settings.AutoSwitch || a.popup != nil {
		return
	}
	exe := foregroundExe()
	if exe == "" || exe == "self" {
		return
	}
	target := a.manualProfile
	for i, p := range a.cfg.Profiles {
		for _, ap := range p.Apps {
			if strings.EqualFold(strings.TrimSpace(ap), exe) {
				target = i
			}
		}
	}
	if target != a.cfg.ActiveProfile && target < len(a.cfg.Profiles) {
		a.gotoProfile(target, false)
		if a.cfg.Settings.Notifications {
			a.toast("Switched to profile \""+a.prof().Name+"\" ("+exe+")", false)
		}
	}
}

func refreshProfileCombo() {
	call(pSendMessageW, app.profileCombo, CB_RESETCONTENT, 0, 0)
	for _, p := range app.cfg.Profiles {
		call(pSendMessageW, app.profileCombo, CB_ADDSTRING, 0, wptr(p.Name))
	}
	call(pSendMessageW, app.profileCombo, CB_SETCURSEL, uintptr(app.cfg.ActiveProfile), 0)
}

// ---------- window procedure ----------

func mainProc(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	switch msg {
	case WM_PAINT:
		paintMain(hwnd)
		return 0
	case WM_ERASEBKGND:
		return 1
	case WM_COMMAND:
		if h := app.handlers[loword(wp)]; h != nil && lp != 0 {
			h(hiword(wp))
		}
		return 0
	case WM_DRAWITEM:
		drawButton((*DRAWITEMSTRUCT)(unsafe.Pointer(lp)))
		return 1
	case WM_CTLCOLOREDIT, WM_CTLCOLORLISTBOX:
		call(pSetTextColor, wp, cText)
		call(pSetBkColor, wp, cInput)
		return app.bInput
	case WM_CTLCOLORSTATIC:
		if isBoxStatic(lp) {
			call(pSetTextColor, wp, cText)
			call(pSetBkColor, wp, cInput)
			return app.bInput
		}
		call(pSetTextColor, wp, cSteel)
		if onGlass(lp) && wall.brush != 0 { // a label on a see-through panel: the wallpaper shows behind it
			x, y := ctrlPos(lp)
			call(pSetBrushOrgEx, wp, uintptr(-x), uintptr(-y), 0)
			call(pSetBkMode, wp, 1)
			return wall.brush
		}
		call(pSetBkColor, wp, cPanel)
		return app.bPanel
	case WM_LBUTTONDOWN, WM_LBUTTONDBLCLK:
		x, y, dbl := getXLParam(lp), getYLParam(lp), msg == WM_LBUTTONDBLCLK
		onMouseDown(x, y)
		app.later(func() { onClick(x, y, dbl) }) // after the click is fully handled, so popups get the next click
		return 0
	case WM_MOUSEMOVE:
		onMouseMove(getXLParam(lp), getYLParam(lp))
		remapHover(getXLParam(lp), getYLParam(lp))
		return 0
	case WM_LBUTTONUP:
		onMouseUp(getXLParam(lp), getYLParam(lp))
		return 0
	case 0x0215: // WM_CAPTURECHANGED
		if app.dragDown && lp != hwnd {
			app.dragDown, app.dragging, app.dragFrom, app.dragOver = false, false, -1, -1
			call(pInvalidateRect, hwnd, 0, 0)
		}
		return 0
	case WM_RBUTTONUP:
		x, y := getXLParam(lp), getYLParam(lp)
		if i := keyAt(x, y); i >= 0 {
			pt := POINT{x, y}
			call(pClientToScreen, hwnd, uintptr(unsafe.Pointer(&pt)))
			app.later(func() { app.keyMenu(i, pt.X, pt.Y) })
		}
		return 0
	case 0x001A: // WM_SETTINGCHANGE: Windows switched light/dark
		if lp != 0 && app.cfg.Settings.MatchWindows && utf16PtrToString(lp) == "ImmersiveColorSet" {
			applySettingsTheme(&app.cfg.Settings)
		}
		return 0
	case 0x0219: // WM_DEVICECHANGE: something was plugged in, paired or removed
		if wp == 0x0007 || wp == 0x8000 {
			screenLook()
		}
	case 0x0218: // WM_POWERBROADCAST: the PC woke up
		if wp == 0x0012 {
			screenLook()
		}
	case WM_SETCURSOR:
		if loword(lp) == 1 && overClickable() {
			call(pSetCursor, call(pLoadCursorW, 0, IDC_HAND))
			return 1
		}
	case WM_HOTKEY:
		if id := int(wp) - HOTKEY_BASE; id >= 0 && id < NumKeys {
			app.pressKey(id)
		} else if id := int(wp) - SHORTCUT_BASE; id >= 0 && id < len(ShortcutSlots) {
			runShortcut(ShortcutSlots[id].ID)
		}
		return 0
	case 0x004A: // WM_COPYDATA: a .voltagedeck file opened while the app is running
		return onCopyData(lp)
	case WM_REMOTE:
		switch wp {
		case 1:
			app.gotoPage(fmt.Sprint(lp))
		case 2:
			app.gotoPage("next")
		case 3:
			app.gotoProfile(int(lp)-1, true)
		}
		if app.cfg.Settings.Notifications {
			app.toast("Page: "+app.curPage().Name, false)
		}
		return 0
	case WM_QUITFORUPGRADE:
		if app.dirty {
			app.saveDraft()
		}
		app.popup = nil
		call(pDestroyWindow, hwnd)
		return 0
	case WM_TIMER:
		switch wp {
		case TIMER_STATUS:
			oldS, oldD, oldB, oldH := app.deckState, app.deckDrive, app.board, app.deckHidden
			app.refreshBoard()
			app.pollLive()
			screenUITick()
			if oldS != app.deckState || oldD != app.deckDrive || oldB != app.board || oldH != app.deckHidden {
				call(pInvalidateRect, hwnd, 0, 0)
				setupRefresh()
			} else if !setupDone.IsZero() && time.Since(setupDone) < 25*time.Second {
				setupRefresh() // let "Restarting…" time out
			}
		case TIMER_FG:
			rememberForeground()
			app.autoSwitch()
			refreshFlyout()
		case TIMER_FLASH:
			call(pKillTimer, hwnd, TIMER_FLASH)
			app.flash = -1
			call(pInvalidateRect, hwnd, 0, 0)
		case TIMER_TOAST:
			call(pKillTimer, hwnd, TIMER_TOAST)
			app.toastMu.Lock()
			app.toastMsg = ""
			app.toastMu.Unlock()
			call(pInvalidateRect, hwnd, 0, 0)
		}
		return 0
	case WM_UICALL:
		app.uiMu.Lock()
		f := app.uiCalls[wp]
		delete(app.uiCalls, wp)
		app.uiMu.Unlock()
		if f != nil {
			if modalDepth > 0 {
				// a Windows dialog (file or color picker) is open on top of one of our handlers: run this after it
				// closes, so nothing rebuilds the window underneath the dialog
				modalPending = append(modalPending, f)
				return 0
			}
			f()
		}
		return 0
	case WM_TOAST:
		call(pSetTimer, hwnd, TIMER_TOAST, 4500, 0)
		call(pInvalidateRect, hwnd, 0, 0)
		return 0
	case WM_REFRESH:
		call(pInvalidateRect, hwnd, 0, 0)
		return 0
	case WM_FILLCOMBO:
		fillPendingCombo(wp)
		return 0
	case WM_RECORDED:
		if wp == 1 { // timeout
			if lp != recordSeq || app.recordHook == 0 {
				return 0
			}
			app.recorded = nil
		}
		stopRecording()
		if app.recordCB != nil {
			cb := app.recordCB
			app.recordCB = nil
			cb(app.recorded)
		}
		return 0
	case WM_SHOWMAIN:
		showMain()
		return 0
	case WM_TRAY:
		switch uint32(lp) {
		case WM_LBUTTONUP:
			showFlyout() // the open page's keys, to press without opening the app
		case WM_RBUTTONUP:
			trayMenu()
		case WM_LBUTTONDBLCLK:
			showMain()
		}
		return 0
	case WM_CLOSE:
		if app.cfg.Settings.CloseToTray {
			call(pShowWindow, hwnd, SW_HIDE)
			if !app.cfg.Settings.TrayTipShown {
				app.cfg.Settings.TrayTipShown = true
				app.save()
				if app.cfg.Settings.Notifications {
					balloon(AppName+" is still running", "Your deck keeps working. Open it again from the tray icon by the clock.")
				}
			}
			return 0
		}
		call(pDestroyWindow, hwnd)
		return 0
	case WM_DESTROY:
		for i := 0; i < NumKeys; i++ {
			call(pUnregisterHotKey, hwnd, uintptr(HOTKEY_BASE+i))
		}
		removeTray()
		kbReleaseAll()
		screenApply(false)
		stopLink()
		stopRecording()
		stopAllSounds()
		app.save()
		call(pPostQuitMessage, 0)
		return 0
	}
	if app.taskbarCreated != 0 && msg == app.taskbarCreated {
		addTray()
		return 0
	}
	return call(pDefWindowProcW, hwnd, uintptr(msg), wp, lp)
}

func showMain() {
	call(pShowWindow, app.hwnd, SW_SHOW)
	if call(pIsIconic, app.hwnd) != 0 {
		call(pShowWindow, app.hwnd, SW_RESTORE)
	}
	call(pSetForegroundWindow, app.hwnd)
}

// ---------- clicks on painted parts ----------

func inRect(r RECT, x, y int32) bool { return x >= r.Left && x < r.Right && y >= r.Top && y < r.Bottom }

func overClickable() bool {
	var p POINT
	call(pGetCursorPos, uintptr(unsafe.Pointer(&p)))
	cp := struct{ X, Y int32 }{p.X, p.Y}
	user32.NewProc("ScreenToClient").Call(app.hwnd, uintptr(unsafe.Pointer(&cp)))
	for _, r := range app.keyRects {
		if inRect(r, cp.X, cp.Y) {
			return true
		}
	}
	for _, r := range app.tabRects {
		if inRect(r, cp.X, cp.Y) {
			return true
		}
	}
	if capAt(cp.X, cp.Y) >= 0 {
		return true
	}
	for _, r := range []RECT{remap.view[0], remap.view[1], app.addTabRect, app.pillDeck, app.pillOBS, app.gearRect, app.updRect, app.scrRect, app.hintRect} {
		if inRect(r, cp.X, cp.Y) {
			return true
		}
	}
	return false
}

func onClick(x, y int32, dbl bool) {
	for i, r := range remap.view {
		if inRect(r, x, y) {
			app.setView(i)
			return
		}
	}
	if i := capAt(x, y); i >= 0 {
		id := KeyboardCaps[i].ID
		_, mods := RemapOf(app.curPage().Keys[app.sel].Action)
		if isModifier(id) || strings.HasPrefix(id, "M:") {
			mods = nil
		}
		app.remapTo(id, mods)
		return
	}
	for i, r := range app.keyRects {
		if inRect(r, x, y) {
			app.selectKey(i)
			call(pInvalidateRect, app.hwnd, 0, 0)
			return
		}
	}
	for i, r := range app.tabRects {
		if inRect(r, x, y) {
			if dbl {
				renamePage()
				return
			}
			if i != app.page {
				app.confirmLeave(func() { app.gotoPage(fmt.Sprint(i + 1)) })
			}
			return
		}
	}
	switch {
	case inRect(app.hintRect, x, y):
		setupDeckFlow()
	case inRect(app.addTabRect, x, y):
		app.confirmLeave(addPage)
	case inRect(app.gearRect, x, y):
		openSettings("")
	case inRect(app.updRect, x, y):
		showUpdatePopup()
	case inRect(app.scrRect, x, y):
		showScreenUpdatePopup()
	case inRect(app.pillDeck, x, y):
		if app.deckState == DeckReady {
			openSettings("System")
		} else {
			setupDeckFlow()
		}
	case inRect(app.pillOBS, x, y):
		openSettings("OBS")
	}
}
