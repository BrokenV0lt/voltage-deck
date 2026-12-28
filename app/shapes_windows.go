//go:build windows

package main

import (
	"fmt"
	"math"
	"syscall"
	"unsafe"
)

// Smooth shapes. GDI's own RoundRect and Ellipse have jagged edges, so circles, pills and rounded boxes are
// drawn here as small bitmaps with soft edges. Finished shapes are kept, so a repaint only copies them.

type shapeKey struct {
	w, h, rad, bw int32
	fill, border  uintptr
	ring          bool
}

var (
	shapes  = map[shapeKey]uintptr{}
	shapeDC uintptr
)

// shapeBitmap makes (or finds) a rounded box: rad is the corner diameter, bw the border width.
func shapeBitmap(k shapeKey) uintptr {
	if b := shapes[k]; b != 0 {
		return b
	}
	if len(shapes) > 800 { // theme previews and resizes add up; start over now and then
		for _, b := range shapes {
			call(pDeleteObject, b)
		}
		clear(shapes)
	}
	bits, dib := newDIB(int(k.w), int(k.h))
	if dib == 0 {
		return 0
	}
	fr, fg, fb := splitRGB(k.fill)
	br, bg, bb := splitRGB(k.border)
	w, h, r, bw := float64(k.w), float64(k.h), float64(k.rad)/2, float64(k.bw)
	for y := 0; y < int(k.h); y++ {
		for x := 0; x < int(k.w); x++ {
			px, py := float64(x)+0.5, float64(y)+0.5
			out := roundCoverage(px, py, w, h, r)
			if out <= 0 {
				continue
			}
			in := 0.0
			if px > bw && py > bw && px < w-bw && py < h-bw {
				in = math.Min(out, roundCoverage(px-bw, py-bw, w-2*bw, h-2*bw, math.Max(0, r-bw)))
			}
			edge, fill := out-in, in
			if k.ring {
				fill = 0
			}
			i := (y*int(k.w) + x) * 4
			bits[i] = uint8(bb*edge + fb*fill + 0.5)
			bits[i+1] = uint8(bg*edge + fg*fill + 0.5)
			bits[i+2] = uint8(br*edge + fr*fill + 0.5)
			bits[i+3] = uint8(255*(edge+fill) + 0.5)
		}
	}
	shapes[k] = dib
	return dib
}

// roundCoverage is how much of the pixel at x,y a rounded box covers (0 to 1).
func roundCoverage(x, y, w, h, r float64) float64 {
	r = math.Min(r, math.Min(w, h)/2)
	qx, qy := math.Abs(x-w/2)-(w/2-r), math.Abs(y-h/2)-(h/2-r)
	d := math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - r
	return math.Max(0, math.Min(1, 0.5-d))
}

func newDIB(w, h int) ([]byte, uintptr) {
	bi := struct {
		Size                                uint32
		Width, Height                       int32
		Planes, BitCount                    uint16
		Compression, SizeImage              uint32
		XPels, YPels, ClrUsed, ClrImportant int32
	}{Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32}
	bi.Size = uint32(unsafe.Sizeof(bi))
	var p unsafe.Pointer
	dib := call(pCreateDIBSection, 0, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&p)), 0, 0)
	if dib == 0 || p == nil {
		return nil, 0
	}
	return unsafe.Slice((*byte)(p), w*h*4), dib
}

func (p painter) shape(r RECT, rad int32, fill, border uintptr, bw int32, ring bool) {
	w, h := r.Right-r.Left, r.Bottom-r.Top
	if w <= 0 || h <= 0 {
		return
	}
	if m := min(w, h); rad > m {
		rad = m
	}
	if shapeDC == 0 {
		shapeDC = call(pCreateCompatibleDC, 0)
	}
	blit := func(b uintptr, x, y, sx, sy, w, h int32) {
		old := call(pSelectObject, shapeDC, b)
		call(pAlphaBlend, p.dc, uintptr(x), uintptr(y), uintptr(w), uintptr(h), shapeDC, uintptr(sx), uintptr(sy), uintptr(w), uintptr(h), 255<<16|1<<24)
		call(pSelectObject, shapeDC, old)
	}
	c := max(rad/2+1, bw)
	if w*h <= 40000 || w < 2*c+2 || h < 2*c+2 {
		if b := shapeBitmap(shapeKey{w, h, rad, bw, fill, border, ring}); b != 0 {
			blit(b, r.Left, r.Top, 0, 0, w, h)
		}
		return
	}
	// a big box: smooth corners, plain fills for the rest
	n := 2*c + 2
	b := shapeBitmap(shapeKey{n, n, rad, bw, fill, border, ring})
	if b == 0 {
		return
	}
	blit(b, r.Left, r.Top, 0, 0, c, c)
	blit(b, r.Right-c, r.Top, n-c, 0, c, c)
	blit(b, r.Left, r.Bottom-c, 0, n-c, c, c)
	blit(b, r.Right-c, r.Bottom-c, n-c, n-c, c, c)
	if !ring {
		p.fill(RECT{r.Left + c, r.Top + bw, r.Right - c, r.Bottom - bw}, fill)
		p.fill(RECT{r.Left + bw, r.Top + c, r.Left + c, r.Bottom - c}, fill)
		p.fill(RECT{r.Right - c, r.Top + c, r.Right - bw, r.Bottom - c}, fill)
	}
	p.fill(RECT{r.Left + c, r.Top, r.Right - c, r.Top + bw}, border)
	p.fill(RECT{r.Left + c, r.Bottom - bw, r.Right - c, r.Bottom}, border)
	p.fill(RECT{r.Left, r.Top + c, r.Left + bw, r.Bottom - c}, border)
	p.fill(RECT{r.Right - bw, r.Top + c, r.Right, r.Bottom - c}, border)
}

// round draws a rounded box (rad is the corner diameter, so rad = height makes a pill).
func (p painter) round(r RECT, rad int32, fill, border uintptr, bw int) {
	p.shape(r, rad, fill, border, int32(bw), false)
}

// ring draws only the outline.
func (p painter) ring(r RECT, rad int32, border uintptr, bw int) {
	p.shape(r, rad, 0, border, int32(bw), true)
}

func (p painter) dot(cx, cy, r int32, c uintptr) {
	p.shape(RECT{cx - r, cy - r, cx + r, cy + r}, 2*r, c, c, 0, false)
}

// ---------- small line symbols (drawn, so they're centered and smooth in every font) ----------

type glyph struct {
	w    float64 // line width, in a 24×24 box
	segs [][4]float64
}

var glyphs = map[string]glyph{
	"···": {3.8, [][4]float64{{5, 12, 5, 12}, {12, 12, 12, 12}, {19, 12, 19, 12}}},
	"+":   {2, [][4]float64{{12, 5.5, 12, 18.5}, {5.5, 12, 18.5, 12}}},
	"✕":   {2, [][4]float64{{7, 7, 17, 17}, {17, 7, 7, 17}}},
	"✓":   {2.6, [][4]float64{{6, 12.5, 10.5, 17}, {10.5, 17, 18, 8}}},
	"↑":   {2, [][4]float64{{12, 19, 12, 5}, {6.5, 10.5, 12, 5}, {17.5, 10.5, 12, 5}}},
	"↓":   {2, [][4]float64{{12, 5, 12, 19}, {6.5, 13.5, 12, 19}, {17.5, 13.5, 12, 19}}},
	"→":   {2, [][4]float64{{3, 12, 21, 12}, {15, 6, 21, 12}, {15, 18, 21, 12}}},
	"←":   {2, [][4]float64{{3, 12, 21, 12}, {9, 6, 3, 12}, {9, 18, 3, 12}}},
	"‹":   {2.2, [][4]float64{{14.5, 6, 8.5, 12}, {8.5, 12, 14.5, 18}}},
	"›":   {2.2, [][4]float64{{9.5, 6, 15.5, 12}, {15.5, 12, 9.5, 18}}},
	"⌄":   {2.4, [][4]float64{{6, 9.5, 12, 15.5}, {12, 15.5, 18, 9.5}}},
}

// glyph draws one of the symbols centered in r. It reports false when s isn't one.
func (p painter) glyph(s string, r RECT, size int, color uintptr) bool {
	g, ok := glyphs[s]
	if !ok {
		return false
	}
	key := fmt.Sprintf("glyph:%s/%d", s, size)
	mask := iconMasks[key]
	if mask == nil {
		mask = make([]byte, size*size)
		u := float64(size) / 24
		for i := range mask {
			x, y, best := float64(i%size)+0.5, float64(i/size)+0.5, math.Inf(1)
			for _, s := range g.segs {
				ax, ay, dx, dy := s[0]*u, s[1]*u, (s[2]-s[0])*u, (s[3]-s[1])*u
				t := 0.0
				if l := dx*dx + dy*dy; l > 0 {
					t = math.Max(0, math.Min(1, ((x-ax)*dx+(y-ay)*dy)/l))
				}
				best = math.Min(best, math.Hypot(x-ax-t*dx, y-ay-t*dy))
			}
			mask[i] = byte(255 * math.Max(0, math.Min(1, 0.5+g.w*u/2-best)))
		}
		iconMasks[key] = mask
	}
	drawMask(p, mask, (int(r.Left+r.Right)-size)/2, (int(r.Top+r.Bottom)-size)/2, size, color)
	return true
}

// label is text for a button: one of the symbols above, or plain words.
func (p painter) label(s string, r RECT, font, color uintptr) {
	if !p.glyph(s, r, int(S(18)), color) {
		p.text(s, r, font, color, DT_SINGLELINE|DT_VCENTER|DT_CENTER|DT_END_ELLIPSIS)
	}
}

// ---------- rounded text fields ----------

// field is the rounded box painted behind a borderless Windows control.
type field struct {
	r    RECT
	ctrl uintptr
}

const fieldRad = 22 // corner diameter

// addField registers the box; the control itself sits inside it.
func (e *Editor) addField(x, y, w, h int, ctrl uintptr) {
	e.fields = append(e.fields, field{R(x, y, w, h), ctrl})
}

func (e *Editor) paintFields(p painter) {
	if e == nil {
		return
	}
	focus := call(pGetFocus)
	for _, f := range e.fields {
		if focus == f.ctrl {
			p.round(f.r, S(fieldRad), cInput, cAccInk, int(S(2)))
		} else {
			p.round(f.r, S(fieldRad), cInput, cInput, 0)
		}
	}
}

func (e *Editor) fieldFocus(ctrl uintptr) {
	for _, f := range e.fields {
		if f.ctrl == ctrl {
			call(pInvalidateRect, e.parent, rectPtr(&f.r), 1)
		}
	}
}

// ---------- drop-down lists, drawn to match ----------

var (
	comctl32w             = syscall.NewLazyDLL("comctl32.dll")
	pSetWindowSubclass    = comctl32w.NewProc("SetWindowSubclass")
	pRemoveWindowSubclass = comctl32w.NewProc("RemoveWindowSubclass")
	pDefSubclassProc      = comctl32w.NewProc("DefSubclassProc")
	pGetFocus             = user32.NewProc("GetFocus")
	pIsWindowEnabled      = user32.NewProc("IsWindowEnabled")
	pGetComboBoxInfo      = user32.NewProc("GetComboBoxInfo")
	pExcludeClipRect      = gdi32.NewProc("ExcludeClipRect")
	pGetTextFaceW         = gdi32.NewProc("GetTextFaceW")
	comboCB               uintptr
)

type comboInfo struct {
	Size             uint32
	Item, Button     RECT
	State            uint32
	Combo, Edit, Lst uintptr
}

func comboParts(h uintptr) comboInfo {
	var ci comboInfo
	ci.Size = uint32(unsafe.Sizeof(ci))
	call(pGetComboBoxInfo, h, uintptr(unsafe.Pointer(&ci)))
	return ci
}

// roundCombo gives a combo box the app's rounded look. Windows still does all the work.
func roundCombo(h uintptr, editable bool) {
	if pSetWindowSubclass.Find() != nil {
		return
	}
	if comboCB == 0 {
		comboCB = syscall.NewCallback(comboProc)
	}
	ref := uintptr(0)
	if editable {
		ref = 1
	}
	if call(pSetWindowSubclass, h, comboCB, 1, ref) == 0 {
		return
	}
	call(pSendMessageW, h, 0x0153 /*CB_SETITEMHEIGHT*/, ^uintptr(0), uintptr(S(32)-6))
	call(pSendMessageW, h, 0x0153, 0, uintptr(S(26)))
	ci := comboParts(h)
	corner := int32(3) // small round corners on the open list (Windows 11)
	if ci.Lst != 0 {
		call(pDwmSetWindowAttribute, ci.Lst, 33, uintptr(unsafe.Pointer(&corner)), 4)
	}
	if editable && ci.Edit != 0 && ci.Edit != h {
		var r RECT
		call(pGetClientRect, h, uintptr(unsafe.Pointer(&r)))
		eh := S(20)
		call(pMoveWindow, ci.Edit, uintptr(S(12)), uintptr((r.Bottom-eh)/2), uintptr(r.Right-S(44)), uintptr(eh), 1)
	}
}

func comboProc(h uintptr, msg uint32, wp, lp, id, ref uintptr) uintptr {
	switch msg {
	case WM_PAINT:
		var ps PAINTSTRUCT
		dc := call(pBeginPaint, h, uintptr(unsafe.Pointer(&ps)))
		paintCombo(h, dc, ref == 1)
		call(pEndPaint, h, uintptr(unsafe.Pointer(&ps)))
		return 0
	case 0x0318: // WM_PRINTCLIENT
		paintCombo(h, wp, ref == 1)
		return 0
	case WM_ERASEBKGND:
		return 1
	case 0x0082: // WM_NCDESTROY
		call(pRemoveWindowSubclass, h, comboCB, id)
	}
	res := call(pDefSubclassProc, h, uintptr(msg), wp, lp)
	switch msg { // Windows may draw some of these straight away in its own style
	case 0x0007, 0x0008, 0x000A, 0x0111, 0x014E, 0x014F, 0x0100, 0x0201, 0x0202, 0x020A, 0x02A3:
		call(pInvalidateRect, h, 0, 0)
	}
	return res
}

func paintCombo(h, dc uintptr, editable bool) {
	var r RECT
	call(pGetClientRect, h, uintptr(unsafe.Pointer(&r)))
	if editable {
		if ci := comboParts(h); ci.Edit != 0 && ci.Edit != h {
			var er RECT
			call(pGetWindowRect, ci.Edit, uintptr(unsafe.Pointer(&er)))
			pt := POINT{er.Left, er.Top}
			call(pScreenToClient, h, uintptr(unsafe.Pointer(&pt)))
			call(pExcludeClipRect, dc, uintptr(pt.X), uintptr(pt.Y), uintptr(pt.X+er.Right-er.Left), uintptr(pt.Y+er.Bottom-er.Top))
		}
	}
	mdc := call(pCreateCompatibleDC, dc)
	bmp := call(pCreateCompatibleBitmap, dc, uintptr(r.Right), uintptr(r.Bottom))
	ob := call(pSelectObject, mdc, bmp)
	p := painter{mdc}
	fillBehind(p, h, r)
	f := call(pGetFocus)
	if f != 0 && (f == h || call(pGetParent, f) == h) {
		p.round(r, S(fieldRad), cInput, cAccInk, int(S(2)))
	} else {
		p.round(r, S(fieldRad), cInput, cInput, 0)
	}
	tc := cText
	if call(pIsWindowEnabled, h) == 0 {
		tc = cDim
	}
	p.glyph("⌄", RECT{r.Right - S(32), r.Top, r.Right - S(8), r.Bottom}, int(S(16)), cSteel)
	if !editable {
		if i := int(int32(call(pSendMessageW, h, CB_GETCURSEL, 0, 0))); i >= 0 {
			p.text(comboText(h, i), RECT{r.Left + S(12), r.Top, r.Right - S(32), r.Bottom}, app.fBody, tc, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
		}
	}
	call(pBitBlt, dc, 0, 0, uintptr(r.Right), uintptr(r.Bottom), mdc, 0, 0, 0x00CC0020)
	call(pSelectObject, mdc, ob)
	call(pDeleteObject, bmp)
	call(pDeleteDC, mdc)
}

// ---------- fonts ----------

// hasFont says whether Windows has a font family (it quietly swaps in another when it doesn't).
func hasFont(face string) bool {
	f := call(pCreateFontW, uintptr(uint32(0xFFFFFFF0)), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0, wptr(face))
	dc := call(pCreateCompatibleDC, 0)
	old := call(pSelectObject, dc, f)
	buf := make([]uint16, 64)
	call(pGetTextFaceW, dc, 64, uintptr(unsafe.Pointer(&buf[0])))
	call(pSelectObject, dc, old)
	call(pDeleteDC, dc)
	call(pDeleteObject, f)
	return syscall.UTF16ToString(buf) == face
}
