//go:build windows

package main

import (
	"fmt"
	"image"
	"image/color"
	"path/filepath"
	"unsafe"
)

// The wallpaper behind the main window: drawn once into a bitmap (picture, dim, and the soft see-through
// panels and keys), then copied in on every paint. Controls on the panels take their background from it too.

var wall struct {
	srcName string
	src     *image.RGBA
	key     string
	bmp     uintptr // the finished background at the window's size
	brush   uintptr // a pattern brush of bmp, for text labels on the panels
	glass   bool    // panels are see-through (drawn into bmp)
	on      bool
	ink     uintptr // the header text color that reads best on the picture
	inkSoft uintptr
}

// wallPreview is the Settings window's copy of the settings while it's open, so changes show right away.
var wallPreview *Settings

func wallSettings() *Settings {
	if wallPreview != nil {
		return wallPreview
	}
	return &app.cfg.Settings
}

// wallSource loads (once) the picture a settings value names.
func wallSource(name string) *image.RGBA {
	if name == "" || !ValidWallpaperName(name) {
		wall.srcName, wall.src = "", nil // let the picture's memory go
		return nil
	}
	if wall.srcName == name {
		return wall.src
	}
	wall.srcName, wall.src = name, nil
	if img, err := LoadWallpaper(filepath.Join(ConfigDir(), name)); err == nil {
		wall.src = img
	}
	return wall.src
}

func rgbaOf(c uintptr) color.RGBA {
	r, g, b := splitRGB(c)
	return color.RGBA{uint8(r), uint8(g), uint8(b), 255}
}

// ensureWall makes sure the background bitmap matches the window and settings. It reports whether a wallpaper is on.
func ensureWall(w, h int32) bool {
	s := wallSettings()
	src := wallSource(s.Wallpaper)
	if src == nil || w <= 0 || h <= 0 {
		freeWall()
		return false
	}
	key := fmt.Sprint(s.Wallpaper, s.WallFit, s.WallDim, s.WallSolid, w, h, cBg, cPanel, cKey, app.scale, app.view)
	if key == wall.key && wall.bmp != 0 {
		return true
	}
	freeWall()
	img := RenderWallpaper(src, int(w), int(h), s.WallFit, s.WallDim, rgbaOf(cBg))
	// the header sits right on the picture, so its text goes light or dark to suit it
	var sum [3]float64
	n := 0.0
	for y := 0; y < min(int(S(72)), int(h)); y += 4 {
		for x := 0; x < min(int(S(480)), int(w)); x += 4 {
			for c := range sum {
				sum[c] += float64(img.Pix[y*img.Stride+x*4+c])
			}
			n++
		}
	}
	avg := rgb(byte(sum[0]/n), byte(sum[1]/n), byte(sum[2]/n))
	wall.ink, wall.inkSoft = cText, cSteel
	if contrast(cText, avg) < 4.5 {
		wall.ink = readableOn(avg)
		wall.inkSoft = mix(wall.ink, avg, 0.25)
	}
	glass := !s.WallSolid
	if glass {
		soft := Blurred(img, 24)
		pa, ka := 0.55, 0.6
		if themeIsLight {
			pa, ka = 0.82, 0.75
		}
		rect := func(r RECT) image.Rectangle { return image.Rect(int(r.Left), int(r.Top), int(r.Right), int(r.Bottom)) }
		for _, r := range panelRects() {
			GlassRect(img, soft, rect(r), int(S(panelRad)/2), rgbaOf(cPanel), pa)
		}
		if app.view == viewDeck { // the Remap view draws solid keys, there are a lot of them
			for i := 0; i < NumKeys; i++ {
				GlassRect(img, nil, rect(deckKeyRect(i)), int(S(keyRad)/2), rgbaOf(cKey), ka)
			}
		}
	}
	wall.bmp = dibFromRGBA(img)
	if wall.bmp == 0 {
		return false
	}
	wall.brush = call(pCreatePatternBrush, wall.bmp)
	wall.key, wall.glass, wall.on = key, glass, true
	return true
}

func freeWall() {
	if wall.brush != 0 {
		call(pDeleteObject, wall.brush)
	}
	if wall.bmp != 0 {
		call(pDeleteObject, wall.bmp)
	}
	wall.bmp, wall.brush, wall.key, wall.glass, wall.on = 0, 0, "", false, false
}

// dibFromRGBA turns a picture into a Windows bitmap.
func dibFromRGBA(img *image.RGBA) uintptr {
	type bmiHeader struct {
		Size                                uint32
		Width, Height                       int32
		Planes, BitCount                    uint16
		Compression, SizeImage              uint32
		XPels, YPels, ClrUsed, ClrImportant int32
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	bi := bmiHeader{Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32}
	bi.Size = uint32(unsafe.Sizeof(bi))
	var bits unsafe.Pointer
	dib := call(pCreateDIBSection, 0, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if dib == 0 || bits == nil {
		return 0
	}
	px := unsafe.Slice((*byte)(bits), w*h*4)
	for y := 0; y < h; y++ {
		row := img.Pix[y*img.Stride : y*img.Stride+w*4]
		o := y * w * 4
		for x := 0; x < w*4; x += 4 {
			px[o+x], px[o+x+1], px[o+x+2], px[o+x+3] = row[x+2], row[x+1], row[x], 255
		}
	}
	return dib
}

// blitWall copies part of the background bitmap into a DC.
func blitWall(dc uintptr, dst RECT, srcX, srcY int32) {
	if wall.bmp == 0 {
		return
	}
	mdc := call(pCreateCompatibleDC, dc)
	old := call(pSelectObject, mdc, wall.bmp)
	call(pBitBlt, dc, uintptr(dst.Left), uintptr(dst.Top), uintptr(dst.Right-dst.Left), uintptr(dst.Bottom-dst.Top), mdc, uintptr(srcX), uintptr(srcY), 0x00CC0020)
	call(pSelectObject, mdc, old)
	call(pDeleteDC, mdc)
}

// ctrlPos is a child control's top-left corner in the main window.
func ctrlPos(h uintptr) (int32, int32) {
	var r RECT
	call(pGetWindowRect, h, uintptr(unsafe.Pointer(&r)))
	pt := POINT{r.Left, r.Top}
	call(pScreenToClient, app.hwnd, uintptr(unsafe.Pointer(&pt)))
	return pt.X, pt.Y
}

// onGlass says whether a control sits on the main window's see-through panels.
func onGlass(h uintptr) bool {
	return wall.glass && wall.bmp != 0 && h != 0 && call(pGetParent, h) == app.hwnd
}

// fillBehind paints a control's background: the panel color, or the wallpaper behind it.
func fillBehind(p painter, h uintptr, r RECT) {
	if onGlass(h) {
		x, y := ctrlPos(h)
		blitWall(p.dc, r, x+r.Left, y+r.Top)
		return
	}
	p.fill(r, parentBG(h))
}

// drawWallPreview draws the small preview in Settings → Appearance → Wallpaper.
func drawWallPreview(p painter, r RECT) {
	s := wallSettings()
	src := wallSource(s.Wallpaper)
	if src == nil {
		p.round(r, S(28), cPanel2, cPanel2, 1)
		p.text("No picture yet", r, app.fBody, cDim, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
		return
	}
	w, h := int(r.Right-r.Left), int(r.Bottom-r.Top)
	img := RenderWallpaper(src, w, h, s.WallFit, s.WallDim, rgbaOf(cBg))
	if !s.WallSolid {
		soft := Blurred(img, 16)
		a := 0.55
		if themeIsLight {
			a = 0.82
		}
		GlassRect(img, soft, image.Rect(w*5/100, h*45/100, w*60/100, h*93/100), int(S(10)), rgbaOf(cPanel), a)
		GlassRect(img, soft, image.Rect(w*63/100, h*45/100, w*95/100, h*93/100), int(S(10)), rgbaOf(cPanel), a)
	} else {
		GlassRect(img, nil, image.Rect(w*5/100, h*45/100, w*60/100, h*93/100), int(S(10)), rgbaOf(cPanel), 1)
		GlassRect(img, nil, image.Rect(w*63/100, h*45/100, w*95/100, h*93/100), int(S(10)), rgbaOf(cPanel), 1)
	}
	bg := rgbaOf(cPanel)
	for y := 0; y < h; y++ { // round the picture's corners
		for x := 0; x < w; x++ {
			if c := roundCoverage(float64(x)+0.5, float64(y)+0.5, float64(w), float64(h), float64(S(16))); c < 1 {
				i := y*img.Stride + x*4
				for n, v := range [3]uint8{bg.R, bg.G, bg.B} {
					img.Pix[i+n] = uint8(float64(img.Pix[i+n])*c + float64(v)*(1-c))
				}
			}
		}
	}
	dib := dibFromRGBA(img)
	if dib == 0 {
		return
	}
	mdc := call(pCreateCompatibleDC, p.dc)
	old := call(pSelectObject, mdc, dib)
	call(pBitBlt, p.dc, uintptr(r.Left), uintptr(r.Top), uintptr(w), uintptr(h), mdc, 0, 0, 0x00CC0020)
	call(pSelectObject, mdc, old)
	call(pDeleteDC, mdc)
	call(pDeleteObject, dib)
}
