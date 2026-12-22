//go:build windows

package main

import (
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// The tray pop-up: click the tray icon to see the open page's 12 keys and press one without opening the app.

const (
	flyPad, flyCell, flyGap = 16, 76, 8
	flyHead, flyFoot        = 52, 44
	flyW                    = flyPad*2 + 4*flyCell + 3*flyGap
	flyH                    = flyHead + 3*flyCell + 2*flyGap + 12 + flyFoot
)

var (
	flyHwnd            uintptr
	flyKeys            [NumKeys]RECT
	flyPrev, flyNext   RECT
	flyOpen            RECT
	flyHidden          time.Time // when it last closed (a click on the tray icon that closed it shouldn't reopen it)
	flyClassRegistered bool
)

// rememberForeground notes the last app in front that isn't ours or the taskbar,
// so keys pressed from the pop-up go to the app you were using.
func rememberForeground() {
	w := call(pGetForegroundWindow)
	if w == 0 || w == app.hwnd || w == flyHwnd {
		return
	}
	var pid uint32
	call(pGetWindowThreadProcessId, w, uintptr(unsafe.Pointer(&pid)))
	if pid == uint32(call(pGetCurrentProcessId)) {
		return
	}
	buf := make([]uint16, 64)
	call(pGetClassNameW, w, uintptr(unsafe.Pointer(&buf[0])), 64)
	switch syscall.UTF16ToString(buf) {
	case "Shell_TrayWnd", "Shell_SecondaryTrayWnd", "NotifyIconOverflowWindow", "TopLevelWindowForOverflowXamlIsland", "Progman", "WorkerW":
		return
	}
	app.lastFg = w
}

func showFlyout() {
	if flyHwnd != 0 && call(pIsWindowVisible, flyHwnd) != 0 {
		hideFlyout()
		return
	}
	if time.Since(flyHidden) < 300*time.Millisecond {
		return // this click is the one that just closed it
	}
	if !flyClassRegistered {
		wc := WNDCLASSEX{Style: 0x8 | 0x00020000 /*DROPSHADOW*/, WndProc: syscall.NewCallback(flyProc), Instance: app.inst,
			Cursor: call(pLoadCursorW, 0, IDC_ARROW), ClassName: wstr("VoltageDeckFlyout")}
		wc.Size = uint32(unsafe.Sizeof(wc))
		call(pRegisterClassExW, uintptr(unsafe.Pointer(&wc)))
		flyClassRegistered = true
	}
	w, h := S(flyW), S(flyH)
	var wa RECT
	call(pSystemParametersInfoW, 0x30, 0, uintptr(unsafe.Pointer(&wa)), 0)
	var pt POINT
	call(pGetCursorPos, uintptr(unsafe.Pointer(&pt)))
	x := pt.X - w/2
	if x+w > wa.Right-S(12) {
		x = wa.Right - S(12) - w
	}
	if x < wa.Left+S(12) {
		x = wa.Left + S(12)
	}
	y := wa.Bottom - S(12) - h
	if pt.Y < wa.Top { // taskbar at the top
		y = wa.Top + S(12)
	}
	if flyHwnd == 0 {
		flyHwnd = call(pCreateWindowExW, WS_EX_TOOLWINDOW|0x8 /*TOPMOST*/, wptr("VoltageDeckFlyout"), wptr(AppName),
			WS_POPUP, uintptr(x), uintptr(y), uintptr(w), uintptr(h), app.hwnd, 0, app.inst, 0)
		corner := int32(2) // round
		call(pDwmSetWindowAttribute, flyHwnd, 33, uintptr(unsafe.Pointer(&corner)), 4)
	}
	border := uint32(cLine)
	call(pDwmSetWindowAttribute, flyHwnd, 34, uintptr(unsafe.Pointer(&border)), 4)
	call(pSetWindowPos, flyHwnd, ^uintptr(0) /*HWND_TOPMOST*/, uintptr(x), uintptr(y), uintptr(w), uintptr(h), 0x40 /*SHOWWINDOW*/)
	call(pSetForegroundWindow, flyHwnd)
	call(pInvalidateRect, flyHwnd, 0, 0)
}

func hideFlyout() {
	if flyHwnd != 0 && call(pIsWindowVisible, flyHwnd) != 0 {
		call(pShowWindow, flyHwnd, SW_HIDE)
		flyHidden = time.Now()
	}
}

func flyProc(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	switch msg {
	case WM_PAINT:
		paintFlyout(hwnd)
		return 0
	case WM_ERASEBKGND:
		return 1
	case 0x0006: // WM_ACTIVATE
		if loword(wp) == 0 {
			hideFlyout()
		}
		return 0
	case WM_KEYDOWN:
		if wp == 0x1B { // Esc
			hideFlyout()
		}
		return 0
	case WM_SETCURSOR:
		var p POINT
		call(pGetCursorPos, uintptr(unsafe.Pointer(&p)))
		cp := struct{ X, Y int32 }{p.X, p.Y}
		user32.NewProc("ScreenToClient").Call(hwnd, uintptr(unsafe.Pointer(&cp)))
		for _, r := range append(flyKeys[:], flyPrev, flyNext, flyOpen) {
			if inRect(r, cp.X, cp.Y) {
				call(pSetCursor, call(pLoadCursorW, 0, IDC_HAND))
				return 1
			}
		}
	case WM_LBUTTONUP:
		x, y := getXLParam(lp), getYLParam(lp)
		switch {
		case inRect(flyPrev, x, y):
			app.gotoPage("prev")
			call(pInvalidateRect, hwnd, 0, 0)
		case inRect(flyNext, x, y):
			app.gotoPage("next")
			call(pInvalidateRect, hwnd, 0, 0)
		case inRect(flyOpen, x, y):
			hideFlyout()
			showMain()
		default:
			for i, r := range flyKeys {
				if inRect(r, x, y) {
					hideFlyout()
					target := app.lastFg
					if target != 0 && call(pIsWindow, target) != 0 {
						call(pSetForegroundWindow, target)
					}
					go func() {
						time.Sleep(150 * time.Millisecond)
						app.later(func() { app.pressKey(i) })
					}()
					return 0
				}
			}
		}
		return 0
	}
	return call(pDefWindowProcW, hwnd, uintptr(msg), wp, lp)
}

func paintFlyout(hwnd uintptr) {
	var ps PAINTSTRUCT
	hdc := call(pBeginPaint, hwnd, uintptr(unsafe.Pointer(&ps)))
	var cr RECT
	call(pGetClientRect, hwnd, uintptr(unsafe.Pointer(&cr)))
	mdc := call(pCreateCompatibleDC, hdc)
	bmp := call(pCreateCompatibleBitmap, hdc, uintptr(cr.Right), uintptr(cr.Bottom))
	ob := call(pSelectObject, mdc, bmp)
	p := painter{mdc}
	p.fill(cr, cPanel)

	// header: bolt, profile · page, page arrows
	drawBolt(p, flyPad, 14, 24)
	pages := app.prof().Pages
	title := app.curPage().Name
	if len(app.cfg.Profiles) > 1 {
		title = app.prof().Name + "  ·  " + title
	}
	p.text(title, R(flyPad+32, 12, flyW-flyPad*2-32-80, 28), app.fTitle, cText, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
	flyPrev, flyNext = RECT{}, RECT{}
	if len(pages) > 1 {
		flyPrev, flyNext = R(flyW-flyPad-72, 10, 34, 32), R(flyW-flyPad-34, 10, 34, 32)
		p.round(flyPrev, S(8), cPanel2, cPanel2, 1)
		p.round(flyNext, S(8), cPanel2, cPanel2, 1)
		p.text("‹", flyPrev, app.fHead, cText, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
		p.text("›", flyNext, app.fHead, cText, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
	}

	flyShown = [2]int{app.cfg.ActiveProfile, app.page}
	pg := app.curPage()
	for i := 0; i < NumKeys; i++ {
		r := R(flyPad+(i%4)*(flyCell+flyGap), flyHead+(i/4)*(flyCell+flyGap), flyCell, flyCell)
		flyKeys[i] = r
		k := pg.Keys[i]
		p.round(r, S(12), cKey, cLine, 1)
		if lc, ok := liveLight(i); ok {
			p.dot(r.Right-S(9), r.Top+S(9), S(4), lc)
		}
		col := keyColorShown(k.Color)
		lbl, lc := k.Label, cText
		if lbl == "" {
			lbl, lc = "—", cDim
		}
		if ic, ok := FindKeyIcon(k.Icon); ok {
			sz := int(S(20))
			drawKeyIcon(p, ic, int((r.Left+r.Right)/2)-sz/2, int(r.Top+S(12)), sz, col)
			p.text(lbl, RECT{r.Left + S(4), r.Top + S(36), r.Right - S(4), r.Top + S(60)}, app.fCaption, lc, DT_CENTER|DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
		} else {
			p.text(lbl, RECT{r.Left + S(4), r.Top + S(8), r.Right - S(4), r.Top + S(62)}, app.fCaption, lc, DT_CENTER|DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
		}
		p.round(RECT{r.Left + S(20), r.Bottom - S(9), r.Right - S(20), r.Bottom - S(6)}, S(3), col, col, 1)
	}

	// footer
	fy := flyHead + 3*flyCell + 2*flyGap + 12
	p.fill(R(flyPad, fy, flyW-flyPad*2, 1), cLine)
	hint := "Click a key to run it"
	if len(app.cfg.Profiles) > 0 && app.deckState == DeckMissing {
		hint = "Deck not connected · keys still work here"
	}
	p.text(hint, R(flyPad, fy+6, 220, flyFoot-10), app.fSmall, cDim, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
	open := "Open " + strings.TrimSpace(AppName)
	ow := p.width(open, app.fSmall) + S(20)
	flyOpen = RECT{S(flyW-flyPad) - ow, S(fy + 8), S(flyW - flyPad), S(fy + flyFoot - 8)}
	p.round(flyOpen, S(8), cPanel2, cPanel2, 1)
	p.text(open, flyOpen, app.fSmall, cText, DT_SINGLELINE|DT_VCENTER|DT_CENTER)

	call(pBitBlt, hdc, 0, 0, uintptr(cr.Right), uintptr(cr.Bottom), mdc, 0, 0, 0x00CC0020)
	call(pSelectObject, mdc, ob)
	call(pDeleteObject, bmp)
	call(pDeleteDC, mdc)
	call(pEndPaint, hwnd, uintptr(unsafe.Pointer(&ps)))
}

// refreshFlyout repaints the pop-up if it's open (page or profile changed).
var flyShown [2]int

func refreshFlyout() {
	now := [2]int{app.cfg.ActiveProfile, app.page}
	if flyHwnd != 0 && call(pIsWindowVisible, flyHwnd) != 0 && now != flyShown {
		call(pInvalidateRect, flyHwnd, 0, 0)
	}
}
