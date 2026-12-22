//go:build windows

package main

import (
	"fmt"
	"math"
	"strings"
	"unsafe"
)

// Live colors (COLORREF). Recomputed from Settings.Theme by applyTheme.
var (
	cBg, cHeader, cPanel, cPanel2, cInput, cLine   uintptr
	cAcc, cAcc2, cText, cSteel, cDim, cKey, cKeyHi uintptr
	cOnAcc, cOnAcc2                                uintptr // readable text on top of the accents
	cGreen                                         = rgb(0x3d, 0xdc, 0x84)
	cDanger                                        = rgb(0xff, 0x6b, 0x7f)
)

func splitRGB(c uintptr) (r, g, b float64) {
	return float64(c & 0xff), float64((c >> 8) & 0xff), float64((c >> 16) & 0xff)
}

// mix returns a + (b-a)*t
func mix(a, b uintptr, t float64) uintptr {
	ar, ag, ab := splitRGB(a)
	br, bg, bb := splitRGB(b)
	f := func(x, y float64) byte {
		v := x + (y-x)*t
		if v < 0 {
			v = 0
		}
		if v > 255 {
			v = 255
		}
		return byte(v + 0.5)
	}
	return rgb(f(ar, br), f(ag, bg), f(ab, bb))
}

func luminance(c uintptr) float64 {
	r, g, b := splitRGB(c)
	return (0.2126*r + 0.7152*g + 0.0722*b) / 255
}

func readableOn(c uintptr) uintptr {
	if luminance(c) > 0.55 {
		return rgb(0x10, 0x10, 0x12)
	}
	return rgb(0xff, 0xff, 0xff)
}

func toHex(c uintptr) string {
	r, g, b := splitRGB(c)
	return fmt.Sprintf("#%02x%02x%02x", int(r), int(g), int(b))
}

func validHex(s string) (string, bool) {
	s = strings.TrimSpace(strings.ToLower(s))
	if !strings.HasPrefix(s, "#") {
		s = "#" + s
	}
	if len(s) != 7 {
		return "", false
	}
	for _, ch := range s[1:] {
		if !strings.ContainsRune("0123456789abcdef", ch) {
			return "", false
		}
	}
	return s, true
}

// the mode being shown (from Settings, or from the Settings window while previewing)
var themeMode string
var themeMatch bool
var themeIsLight bool
var cAccInk uintptr // the accent where it marks things (selected key, active tab); darker on light modes
var cKeySel uintptr

// applySettingsTheme shows the color way and mode of these settings.
func applySettingsTheme(s *Settings) {
	themeMode, themeMatch = s.Mode, s.MatchWindows
	applyTheme(s.Theme)
}

// windowsUsesLight reads Windows' "app mode" (Settings → Personalization → Colors).
func windowsUsesLight() bool {
	return regDword(`Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, "AppsUseLightTheme", 0) == 1
}

// windowsTextScale is Windows' text size setting (Accessibility → Text size) as a factor, 1.0–2.25.
func windowsTextScale() float64 {
	v := regDword(`Software\Microsoft\Accessibility`, "TextScaleFactor", 100)
	if v < 100 || v > 225 {
		return 1
	}
	return float64(v) / 100
}

func regDword(path, name string, def uint32) uint32 {
	var hk uintptr
	if call(pRegOpenKeyExW, HKEY_CURRENT_USER, wptr(path), 0, 0x20019 /*KEY_READ*/, uintptr(unsafe.Pointer(&hk))) != 0 {
		return def
	}
	defer call(pRegCloseKey, hk)
	var v, typ uint32
	n := uint32(4)
	if call(pRegQueryValueExW, hk, wptr(name), 0, uintptr(unsafe.Pointer(&typ)), uintptr(unsafe.Pointer(&v)), uintptr(unsafe.Pointer(&n))) != 0 || typ != 4 {
		return def
	}
	return v
}

func applyTheme(base Theme) {
	mode := ResolveMode(themeMode, themeMatch, themeMatch && windowsUsesLight())
	t := EffectiveTheme(base, mode)
	cBg = hexColor(t.Bg)
	cPanel = hexColor(t.Panel)
	cText = hexColor(t.Text)
	cAcc = hexColor(t.Accent)
	cAcc2 = hexColor(t.Accent2)
	light := luminance(cPanel) > 0.5
	themeIsLight = light
	toward := rgb(255, 255, 255)
	if light {
		toward = rgb(0, 0, 0)
	}
	cHeader = cBg
	if light {
		cPanel2 = mix(cPanel, toward, 0.055)
		cInput = mix(cPanel, toward, 0.045)
		cLine = mix(cPanel, toward, 0.10)
		cKey = mix(cPanel, cBg, 0.6)
		cKeySel = cPanel
		cSteel = mix(cText, cPanel, 0.28)
		cDim = mix(cText, cPanel, 0.40)
	} else {
		cPanel2 = mix(cPanel, toward, 0.07)
		cInput = mix(cPanel, toward, 0.055)
		cLine = mix(cPanel, toward, 0.075)
		cKey = mix(cPanel, toward, 0.045)
		cKeySel = mix(cPanel, toward, 0.08)
		cSteel = mix(cText, cPanel, 0.33)
		cDim = mix(cText, cPanel, 0.48)
	}
	cKeyHi = mix(cKey, cAcc2, 0.22)
	cAccInk = cAcc
	if light && contrast(cAcc, cPanel) < 3 {
		cAccInk = hexColor(hslHex(hueOf(t.Accent), 0.85, 0.40))
	}
	cOnAcc = readableOn(cAcc)
	cOnAcc2 = readableOn(cAcc2)

	for _, b := range []uintptr{app.bBg, app.bPanel, app.bPanel2, app.bInput} {
		if b != 0 {
			call(pDeleteObject, b)
		}
	}
	app.bBg = call(pCreateSolidBrush, cBg)
	app.bPanel = call(pCreateSolidBrush, cPanel)
	app.bPanel2 = call(pCreateSolidBrush, cPanel2)
	app.bInput = call(pCreateSolidBrush, cInput)
	if app.profileCombo != 0 {
		themeControl(app.profileCombo, "DarkMode_CFD")
	}
	if app.hwnd != 0 {
		styleTitleBar(app.hwnd)
		repaintAll(app.hwnd)
		if app.popup != nil {
			styleTitleBar(app.popup.hwnd)
			repaintAll(app.popup.hwnd)
		}
	}
}

// contrast is the WCAG contrast ratio of two colors.
func contrast(a, b uintptr) float64 {
	lin := func(c uintptr) float64 {
		r, g, bl := splitRGB(c)
		f := func(v float64) float64 {
			v /= 255
			if v <= 0.03928 {
				return v / 12.92
			}
			return math.Pow((v+0.055)/1.055, 2.4)
		}
		return 0.2126*f(r) + 0.7152*f(g) + 0.0722*f(bl)
	}
	la, lb := lin(a), lin(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// styleTitleBar makes the window's title bar match the app: dark or light, in the background color (Windows 11).
func styleTitleBar(h uintptr) {
	dark := int32(1)
	if themeIsLight {
		dark = 0
	}
	call(pDwmSetWindowAttribute, h, 20, uintptr(unsafe.Pointer(&dark)), 4)
	cap := uint32(cBg)
	call(pDwmSetWindowAttribute, h, 35 /*CAPTION_COLOR*/, uintptr(unsafe.Pointer(&cap)), 4)
	txt := uint32(cText)
	call(pDwmSetWindowAttribute, h, 36 /*TEXT_COLOR*/, uintptr(unsafe.Pointer(&txt)), 4)
}

var pRedrawWindow = user32.NewProc("RedrawWindow")

func repaintAll(h uintptr) {
	call(pRedrawWindow, h, 0, 0, 0x0001|0x0004|0x0080|0x0100) // INVALIDATE|ERASE|ALLCHILDREN|UPDATENOW
}

// ---------- Windows color picker ----------

var pChooseColorW = comdlg32.NewProc("ChooseColorW")

type chooseColor struct {
	Size         uint32
	Owner        uintptr
	Instance     uintptr
	Result       uint32
	CustColors   *[16]uint32
	Flags        uint32
	CustData     uintptr
	Hook         uintptr
	TemplateName *uint16
}

var custColors [16]uint32

// pickColor opens the standard Windows color dialog. Returns "" if cancelled.
func pickColor(owner uintptr, initial string) string {
	for i, c := range app.cfg.Settings.CustomColors {
		if i < 16 {
			custColors[i] = uint32(hexColor(c))
		}
	}
	cc := chooseColor{Owner: owner, Result: uint32(hexColor(initial)), CustColors: &custColors, Flags: 0x1 | 0x2 /*RGBINIT|FULLOPEN*/}
	cc.Size = uint32(unsafe.Sizeof(cc))
	var ok uintptr
	modal(func() { ok = call(pChooseColorW, uintptr(unsafe.Pointer(&cc))) })
	if ok == 0 {
		return ""
	}
	return toHex(uintptr(cc.Result))
}
