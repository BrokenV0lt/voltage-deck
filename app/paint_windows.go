//go:build windows

package main

import (
	"fmt"
	"strings"
	"syscall"
	"unsafe"
)

// ---------- painting ----------

type painter struct{ dc uintptr }

func (p painter) fill(r RECT, c uintptr) {
	b := call(pCreateSolidBrush, c)
	call(pFillRect, p.dc, uintptr(unsafe.Pointer(&r)), b)
	call(pDeleteObject, b)
}
func (p painter) round(r RECT, rad int32, fill, border uintptr, bw int) {
	b := call(pCreateSolidBrush, fill)
	pen := call(pCreatePen, 0, uintptr(bw), border)
	ob := call(pSelectObject, p.dc, b)
	op := call(pSelectObject, p.dc, pen)
	call(pRoundRect, p.dc, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom), uintptr(rad), uintptr(rad))
	call(pSelectObject, p.dc, ob)
	call(pSelectObject, p.dc, op)
	call(pDeleteObject, b)
	call(pDeleteObject, pen)
}

// ring draws only a rounded outline.
func (p painter) ring(r RECT, rad int32, border uintptr, bw int) {
	pen := call(pCreatePen, 0, uintptr(bw), border)
	ob := call(pSelectObject, p.dc, call(pGetStockObject, 5 /*NULL_BRUSH*/))
	op := call(pSelectObject, p.dc, pen)
	call(pRoundRect, p.dc, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom), uintptr(rad), uintptr(rad))
	call(pSelectObject, p.dc, ob)
	call(pSelectObject, p.dc, op)
	call(pDeleteObject, pen)
}

func (p painter) text(s string, r RECT, font, color uintptr, flags uintptr) {
	call(pSelectObject, p.dc, font)
	call(pSetTextColor, p.dc, color)
	call(pSetBkMode, p.dc, 1)
	u, _ := syscall.UTF16FromString(s)
	call(pDrawTextW, p.dc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&r)), flags|DT_NOPREFIX)
}
func (p painter) width(s string, font uintptr) int32 {
	call(pSelectObject, p.dc, font)
	u, _ := syscall.UTF16FromString(s)
	var sz SIZE
	call(pGetTextExtentPoint32W, p.dc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&sz)))
	return sz.CX
}
func (p painter) poly(pts []POINT, fill uintptr) {
	b := call(pCreateSolidBrush, fill)
	pen := call(pCreatePen, 5 /*NULL*/, 0, 0)
	ob := call(pSelectObject, p.dc, b)
	op := call(pSelectObject, p.dc, pen)
	call(pPolygon, p.dc, uintptr(unsafe.Pointer(&pts[0])), uintptr(len(pts)))
	call(pSelectObject, p.dc, ob)
	call(pSelectObject, p.dc, op)
	call(pDeleteObject, b)
	call(pDeleteObject, pen)
}
func (p painter) line(pts []POINT, color uintptr, w int32) {
	pen := call(pCreatePen, 0, uintptr(w), color)
	op := call(pSelectObject, p.dc, pen)
	call(pPolyline, p.dc, uintptr(unsafe.Pointer(&pts[0])), uintptr(len(pts)))
	call(pSelectObject, p.dc, op)
	call(pDeleteObject, pen)
}
func (p painter) dot(cx, cy, r int32, c uintptr) {
	b := call(pCreateSolidBrush, c)
	pen := call(pCreatePen, 5, 0, 0)
	ob := call(pSelectObject, p.dc, b)
	op := call(pSelectObject, p.dc, pen)
	call(pEllipse, p.dc, uintptr(cx-r), uintptr(cy-r), uintptr(cx+r), uintptr(cy+r))
	call(pSelectObject, p.dc, ob)
	call(pSelectObject, p.dc, op)
	call(pDeleteObject, b)
	call(pDeleteObject, pen)
}

func R(x, y, w, h int) RECT { return RECT{S(x), S(y), S(x + w), S(y + h)} }

var headerBolt = [][]float32{boltFull}
var headerBoltTop = [][]float32{boltUpper}

// drawBolt paints the Voltage bolt in the theme's colors (main color, highlight on the upper facet).
func drawBolt(p painter, x, y, size int) {
	px := int(S(size))
	drawIcon(p, headerBolt, 100, int(S(x)), int(S(y)), px, cAcc)
	drawIcon(p, headerBoltTop, 100, int(S(x)), int(S(y)), px, cAcc2)
}

func maxi32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}

// layout of the main window (logical pixels; scaled with S)
const (
	leftX, leftW    = 32, 680
	rightX, rightW  = 728, 440
	panelY, panelH  = 80, 680
	keySize, keyGap = 120, 16
	gridX, gridY    = leftX + (leftW-4*keySize-3*keyGap)/2, 216
)

// keyColorShown is a key's color as drawn: very light colors are toned down on light modes so they stay visible.
func keyColorShown(hex string) uintptr {
	c := hexColor(hex)
	if themeIsLight && luminance(c) > 0.7 {
		return cSteel
	}
	return c
}

func iconTile() uintptr {
	if themeIsLight {
		return mix(cText, cBg, 0.06)
	}
	return cKeySel
}

func paintMain(hwnd uintptr) {
	var ps PAINTSTRUCT
	hdc := call(pBeginPaint, hwnd, uintptr(unsafe.Pointer(&ps)))
	var cr RECT
	call(pGetClientRect, hwnd, uintptr(unsafe.Pointer(&cr)))
	mdc := call(pCreateCompatibleDC, hdc)
	bmp := call(pCreateCompatibleBitmap, hdc, uintptr(cr.Right), uintptr(cr.Bottom))
	ob := call(pSelectObject, mdc, bmp)
	p := painter{mdc}

	if ensureWall(cr.Right, cr.Bottom) {
		blitWall(mdc, cr, 0, 0)
	} else {
		p.fill(cr, cBg)
	}

	// header: the Voltage bolt on an app-icon tile, the deck's name, status bar, gear
	tile := R(32, 16, 44, 44)
	p.round(tile, S(12), iconTile(), iconTile(), 1)
	drawBolt(p, 37, 21, 34)
	name := strings.TrimSpace(app.cfg.Settings.DeckName)
	if name == "" {
		name = AppName
	}
	p.text(name, R(90, 14, 520, 30), app.fName, cText, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
	p.text(AppName, R(91, 42, 300, 18), app.fSmall, cSteel, DT_SINGLELINE|DT_VCENTER)

	app.gearRect = R(1128, 18, 40, 40)
	drawGear(p, app.gearRect)
	right := app.gearRect.Left - S(8)

	type seg struct {
		text string
		dot  uintptr
		out  *RECT
		hot  bool
	}
	var segs []seg
	app.updRect, app.pillOBS, app.pillDeck = RECT{}, RECT{}, RECT{}
	switch app.deckState {
	case DeckMissing:
		segs = append(segs, seg{"Deck not connected", cDim, &app.pillDeck, false})
	case DeckInstallMode:
		segs = append(segs, seg{"Deck needs CircuitPython", cAcc2, &app.pillDeck, true})
	case DeckNeedsSetup:
		segs = append(segs, seg{"Deck needs setup", cAcc2, &app.pillDeck, true})
	default:
		segs = append(segs, seg{"Deck connected", cGreen, &app.pillDeck, false})
	}
	if app.cfg.Settings.OBSEnabled {
		if app.obs.Connected() {
			segs = append(segs, seg{"OBS", cGreen, &app.pillOBS, false})
		} else {
			segs = append(segs, seg{"OBS offline", cAcc2, &app.pillOBS, false})
		}
	}
	if app.update != nil {
		segs = append(segs, seg{"Update " + app.update.Version, cAcc2, &app.updRect, true})
	}
	total := S(8)
	for _, sg := range segs {
		total += p.width(sg.text, app.fSmall) + S(30)
	}
	bar := RECT{right - total, S(20), right, S(56)}
	p.round(bar, S(36), cPanel, cPanel, 1)
	x := bar.Left + S(4)
	for _, sg := range segs {
		w := p.width(sg.text, app.fSmall) + S(30)
		r := RECT{x, bar.Top, x + w, bar.Bottom}
		p.dot(r.Left+S(14), (r.Top+r.Bottom)/2, S(4), sg.dot)
		tc := cText
		if sg.hot {
			tc = cAccInk
		}
		p.text(sg.text, RECT{r.Left + S(24), r.Top, r.Right, r.Bottom}, app.fSmall, tc, DT_SINGLELINE|DT_VCENTER)
		*sg.out = r
		x += w
	}

	// panels
	if !wall.glass { // see-through panels are already in the wallpaper bitmap
		p.round(R(leftX, panelY, leftW, panelH), S(18), cPanel, cPanel, 1)
		p.round(R(rightX, panelY, rightW, panelH), S(18), cPanel, cPanel, 1)
	}
	p.text("Profile", R(64, 104, 56, 32), app.fSmall, cSteel, DT_SINGLELINE|DT_VCENTER)
	if apps := app.prof().Apps; len(apps) > 0 {
		p.text("Switches with "+strings.TrimSuffix(apps[0], ".exe"), R(400, 104, 288, 32), app.fSmall, cDim, DT_SINGLELINE|DT_VCENTER|DT_RIGHT|DT_END_ELLIPSIS)
	}

	// page tabs: text with an underline on the open page
	app.tabRects = nil
	pages := app.prof().Pages
	tx := S(64)
	limit := S(640)
	for i, pg := range pages {
		w := p.width(pg.Name, app.fBody) + S(28)
		if mw := (limit - S(64)) / int32(len(pages)+1); w > mw {
			w = mw
		}
		r := RECT{tx, S(150), tx + w, S(192)}
		tc := cSteel
		if i == app.page {
			tc = cText
			p.fill(RECT{r.Left + S(6), S(190), r.Right - S(6), S(192)}, cAccInk)
		}
		p.text(pg.Name, RECT{r.Left + S(6), r.Top, r.Right - S(6), r.Bottom - S(4)}, app.fBody, tc, DT_SINGLELINE|DT_VCENTER|DT_CENTER|DT_END_ELLIPSIS)
		app.tabRects = append(app.tabRects, r)
		tx = r.Right
	}
	app.addTabRect = RECT{}
	if len(pages) < 8 {
		r := RECT{tx, S(150), tx + S(36), S(192)}
		p.text("+", RECT{r.Left, r.Top, r.Right, r.Bottom - S(4)}, app.fName, cDim, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
		app.addTabRect = r
	}
	p.fill(R(64, 192, 624, 1), cLine)

	// the keys
	pg := app.curPage()
	for i := 0; i < NumKeys; i++ {
		r := R(gridX+(i%4)*(keySize+keyGap), gridY+(i/4)*(keySize+keyGap), keySize, keySize)
		app.keyRects[i] = r
		k := pg.Keys[i]
		isDraft := app.draft != nil && app.edP == app.cfg.ActiveProfile && app.edPg == app.page && app.edK == i
		if isDraft {
			k = app.draft
		}
		fill, border, bw := cKey, cLine, 1
		switch {
		case i == app.flash:
			fill, border, bw = cKeyHi, cAcc2, 2
		case app.dragging && i == app.dragOver && i != app.dragFrom:
			fill, border, bw = cKeySel, cAcc2, 2
		case isDraft:
			fill, border, bw = cKeySel, cAccInk, 2
		}
		if wall.glass && fill != cKeyHi && !(app.dragging && i == app.dragOver) {
			p.ring(r, S(16), border, bw) // the key's soft glass is in the wallpaper bitmap
		} else {
			p.round(r, S(16), fill, border, bw)
		}
		p.text(fmt.Sprintf("K%d", i+1), RECT{r.Left + S(10), r.Top + S(7), r.Right, r.Top + S(22)}, app.fKeySmall, cDim, DT_SINGLELINE)
		if isDraft && app.dirty {
			p.dot(r.Right-S(12), r.Top+S(13), S(4), cAcc2)
		}
		if lc, ok := liveLight(i); ok {
			x := r.Right - S(12)
			if isDraft && app.dirty {
				x -= S(14)
			}
			p.dot(x, r.Top+S(13), S(5), lc)
		}
		if k.Hold != nil || k.Double != nil {
			p.text("··", RECT{r.Left + S(10), r.Bottom - S(30), r.Left + S(30), r.Bottom - S(16)}, app.fKeySmall, cDim, DT_SINGLELINE)
		}
		col := keyColorShown(k.Color)
		lbl, lc := k.Label, cText
		if lbl == "" {
			lbl, lc = "—", cDim
		}
		if ic, ok := FindKeyIcon(k.Icon); ok {
			sz := int(S(24))
			drawKeyIcon(p, ic, int((r.Left+r.Right)/2)-sz/2, int(r.Top+S(30)), sz, col)
			p.text(lbl, RECT{r.Left + S(6), r.Top + S(60), r.Right - S(6), r.Top + S(94)}, app.fKey, lc, DT_CENTER|DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
		} else {
			lr := RECT{r.Left + S(8), r.Top + S(26), r.Right - S(8), r.Top + S(96)}
			calc := lr
			call(pSelectObject, p.dc, app.fKey)
			u, _ := syscall.UTF16FromString(lbl)
			call(pDrawTextW, p.dc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&calc)), DT_CENTER|DT_WORDBREAK|DT_CALCRECT|DT_NOPREFIX)
			h := calc.Bottom - calc.Top
			if h < lr.Bottom-lr.Top {
				lr.Top += (lr.Bottom - lr.Top - h) / 2
			}
			p.text(lbl, lr, app.fKey, lc, DT_CENTER|DT_WORDBREAK|DT_END_ELLIPSIS)
		}
		p.round(RECT{r.Left + S(28), r.Bottom - S(14), r.Right - S(28), r.Bottom - S(11)}, S(3), col, col, 1)
	}

	// bottom line: a hint, or what the deck needs
	app.hintRect = RECT{}
	switch app.deckState {
	case DeckInstallMode:
		app.hintRect = R(64, 702, 500, 36)
		p.text("Your deck's board needs its firmware — click here to set it up.", app.hintRect, app.fBody, cAccInk, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
	case DeckNeedsSetup:
		app.hintRect = R(64, 702, 500, 36)
		p.text("Your deck needs a one-time setup — click here.", app.hintRect, app.fBody, cAccInk, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
	default:
		p.text("Click a key to change it. Right-click to copy or swap, or drag keys around.", R(64, 702, 520, 36), app.fSmall, cDim, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
	}

	// editor header
	p.text(fmt.Sprintf("K%d", app.edK+1), R(752, 98, 60, 32), app.fHead, cText, DT_SINGLELINE|DT_VCENTER)
	edName := ""
	if app.edP < len(app.cfg.Profiles) && app.edPg < len(app.cfg.Profiles[app.edP].Pages) {
		edName = app.cfg.Profiles[app.edP].Pages[app.edPg].Name + " page"
		if app.edP != app.cfg.ActiveProfile {
			edName = app.cfg.Profiles[app.edP].Name + " · " + edName
		}
	}
	kw := p.width(fmt.Sprintf("K%d", app.edK+1), app.fHead)
	p.text(edName, RECT{S(752) + kw + S(10), S(100), S(1040), S(130)}, app.fSmall, cDim, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
	if app.dirty {
		r := R(1060, 102, 84, 24)
		p.round(r, S(24), cPanel2, cPanel2, 1)
		p.dot(r.Left+S(12), (r.Top+r.Bottom)/2, S(3), cAcc2)
		p.text("Unsaved", RECT{r.Left + S(20), r.Top, r.Right, r.Bottom}, app.fSmall, cText, DT_SINGLELINE|DT_VCENTER)
	}

	// toast
	app.toastMu.Lock()
	tm, te := app.toastMsg, app.toastErr
	app.toastMu.Unlock()
	if tm != "" {
		r := R(32, 766, 1136, 28)
		dc := cAcc2
		if te {
			dc = cDanger
		}
		p.round(r, S(28), cPanel2, cPanel2, 1)
		p.dot(r.Left+S(16), (r.Top+r.Bottom)/2, S(4), dc)
		p.text(tm, RECT{r.Left + S(30), r.Top, r.Right - S(14), r.Bottom}, app.fSmall, cText, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
	}

	call(pBitBlt, hdc, 0, 0, uintptr(cr.Right), uintptr(cr.Bottom), mdc, 0, 0, 0x00CC0020)
	call(pSelectObject, mdc, ob)
	call(pDeleteObject, bmp)
	call(pDeleteDC, mdc)
	call(pEndPaint, hwnd, uintptr(unsafe.Pointer(&ps)))
}

// ---------- drawing helpers ----------

// drawDeckName paints the deck's name. "BrokenV0lt" keeps its multi-color logo; any other name uses the theme.
func drawDeckName(p painter, name string, x, y, h int32) {
	name = strings.TrimSpace(name)
	segs := []struct {
		t string
		c uintptr
	}{}
	if strings.EqualFold(name, "BrokenV0lt") {
		segs = append(segs, struct {
			t string
			c uintptr
		}{"BROKEN", cAcc2}, struct {
			t string
			c uintptr
		}{"V", cAcc}, struct {
			t string
			c uintptr
		}{"0", cText}, struct {
			t string
			c uintptr
		}{"LT", cAcc})
	} else {
		segs = append(segs, struct {
			t string
			c uintptr
		}{strings.ToUpper(name), cText})
	}
	for _, sg := range segs {
		wd := p.width(sg.t, app.fHuge)
		if x+wd > S(600) {
			wd = S(600) - x
		}
		p.text(sg.t, RECT{x, y, x + wd + S(4), y + h}, app.fHuge, sg.c, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
		x += wd
	}
}

func drawGear(p painter, r RECT) {
	size := int(S(22))
	col := cSteel
	if app.update != nil {
		col = cAcc2
	}
	drawIcon(p, gearPolys, 24, int((r.Left+r.Right)/2)-size/2, int((r.Top+r.Bottom)/2)-size/2, size, col)
	if app.update != nil {
		p.dot(r.Right-S(7), r.Top+S(7), S(4), cAcc2)
	}
}

var (
	msimg32           = syscall.NewLazyDLL("msimg32.dll")
	pAlphaBlend       = msimg32.NewProc("AlphaBlend")
	pCreateDIBSection = gdi32.NewProc("CreateDIBSection")
	iconMasks         = map[string][]byte{}
)

// drawIcon paints an anti-aliased vector icon in one color (alpha-blended onto whatever is underneath).
func drawIcon(p painter, polys [][]float32, box float32, x, y, size int, color uintptr) {
	key := fmt.Sprintf("%p/%d", &polys[0][0], size)
	mask, ok := iconMasks[key]
	if !ok {
		mask = rasterize(polys, box, size)
		iconMasks[key] = mask
	}
	drawMask(p, mask, x, y, size, color)
}

// drawKeyIcon paints one of the key icons.
func drawKeyIcon(p painter, ic KeyIcon, x, y, size int, color uintptr) {
	if size <= 0 {
		return
	}
	key := "key:" + ic.ID + "/" + fmt.Sprint(size)
	mask, ok := iconMasks[key]
	if !ok {
		mask = ic.IconMask(size)
		iconMasks[key] = mask
	}
	drawMask(p, mask, x, y, size, color)
}

// drawMask alpha-blends a size×size coverage mask in one color.
func drawMask(p painter, mask []byte, x, y, size int, color uintptr) {
	type bmiHeader struct {
		Size                                uint32
		Width, Height                       int32
		Planes, BitCount                    uint16
		Compression, SizeImage              uint32
		XPels, YPels, ClrUsed, ClrImportant int32
	}
	bi := bmiHeader{Width: int32(size), Height: -int32(size), Planes: 1, BitCount: 32}
	bi.Size = uint32(unsafe.Sizeof(bi))
	var bits unsafe.Pointer
	dib := call(pCreateDIBSection, p.dc, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if dib == 0 {
		return
	}
	defer call(pDeleteObject, dib)
	cr, cg, cb := splitRGB(color)
	px := unsafe.Slice((*byte)(bits), size*size*4)
	for i, a := range mask { // premultiplied BGRA
		px[i*4+0] = byte(cb * float64(a) / 255)
		px[i*4+1] = byte(cg * float64(a) / 255)
		px[i*4+2] = byte(cr * float64(a) / 255)
		px[i*4+3] = a
	}
	mdc := call(pCreateCompatibleDC, p.dc)
	old := call(pSelectObject, mdc, dib)
	blend := uintptr(0) | uintptr(0)<<8 | uintptr(255)<<16 | uintptr(1)<<24 // AC_SRC_OVER, alpha 255, AC_SRC_ALPHA
	call(pAlphaBlend, p.dc, uintptr(x), uintptr(y), uintptr(size), uintptr(size), mdc, 0, 0, uintptr(size), uintptr(size), blend)
	call(pSelectObject, mdc, old)
	call(pDeleteDC, mdc)
}
