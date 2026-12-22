//go:build windows

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"strings"
	"unsafe"
)

var (
	pCreateIconFromResourceEx = user32.NewProc("CreateIconFromResourceEx")
	pSetClassLongPtrW         = user32.NewProc("SetClassLongPtrW")
	pSHChangeNotify           = shell32.NewProc("SHChangeNotify")
	pDestroyIcon              = user32.NewProc("DestroyIcon")
)

// pinnedShortcut is the shortcut Windows keeps for the app when it's pinned to the taskbar.
func pinnedShortcut() string {
	return filepath.Join(os.Getenv("APPDATA"), `Microsoft\Internet Explorer\Quick Launch\User Pinned\TaskBar`, "Voltage Deck.lnk")
}

func iconDir() string { return filepath.Join(ConfigDir(), "icons") }

func iconFileName(st IconStyle) string {
	b, _ := json.Marshal(st)
	h := sha256.Sum256(b)
	return "voltage-deck-" + hex.EncodeToString(h[:5]) + ".ico" // a new name per look, so Windows' icon cache can't show the old one
}

// appIconPath is what shortcuts and Settings → Apps point at: the custom .ico, or the exe's built-in icon.
func appIconPath() string {
	if app.cfg != nil {
		if app.cfg.Settings.Icon.IsCustom() {
			return filepath.Join(iconDir(), iconFileName(app.cfg.Settings.Icon))
		}
		return exePath()
	}
	// the installer runs before settings are loaded: use the saved icon if its file is there
	if c, err := LoadConfig(filepath.Join(ConfigDir(), "config.json")); err == nil && c.Settings.Icon.IsCustom() {
		if p := filepath.Join(iconDir(), iconFileName(c.Settings.Icon)); func() bool { _, e := os.Stat(p); return e == nil }() {
			return p
		}
	}
	return exePath()
}

func hiconFromPNG(b []byte, size int) uintptr {
	if len(b) == 0 {
		return 0
	}
	return call(pCreateIconFromResourceEx, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), 1, 0x00030000, uintptr(size), uintptr(size), 0)
}

// loadCustomIcons swaps the window, taskbar and tray icons for the chosen look.
func loadCustomIcons(st IconStyle) {
	big := int(call(pGetSystemMetrics, 11))
	small := int(call(pGetSystemMetrics, 49))
	hb, hs := hiconFromPNG(IconPNG(st, big), big), hiconFromPNG(IconPNG(st, small), small)
	if hb == 0 || hs == 0 {
		return
	}
	app.icon, app.iconSm = hb, hs
}

func setWindowIcons(h uintptr) {
	call(pSendMessageW, h, 0x0080 /*WM_SETICON*/, 1, app.icon)
	call(pSendMessageW, h, 0x0080, 0, app.iconSm)
	call(pSetClassLongPtrW, h, ^uintptr(13) /*GCLP_HICON = -14*/, app.icon)
	call(pSetClassLongPtrW, h, ^uintptr(33) /*GCLP_HICONSM = -34*/, app.iconSm)
}

// applyAppIcon writes the .ico for this look and points every place Windows shows the app at it.
func applyAppIcon(st IconStyle) {
	old1, old2 := app.icon, app.iconSm
	if st.IsCustom() {
		os.MkdirAll(iconDir(), 0o755)
		path := filepath.Join(iconDir(), iconFileName(st))
		if err := os.WriteFile(path, BuildICO(st), 0o644); err != nil {
			app.toast("Couldn't save the icon: "+err.Error(), true)
			return
		}
		loadCustomIcons(st)
	} else {
		big, small := call(pGetSystemMetrics, 11), call(pGetSystemMetrics, 49)
		app.icon = call(pLoadImageW, app.inst, 1, IMAGE_ICON, big, big, 0)
		app.iconSm = call(pLoadImageW, app.inst, 1, IMAGE_ICON, small, small, 0)
	}
	// tidy up icon files for looks that are no longer used
	if m, _ := filepath.Glob(filepath.Join(iconDir(), "voltage-deck-*.ico")); len(m) > 0 {
		keep := ""
		if st.IsCustom() {
			keep = iconFileName(st)
		}
		for _, f := range m {
			if !strings.EqualFold(filepath.Base(f), keep) {
				os.Remove(f)
			}
		}
	}
	setWindowIcons(app.hwnd)
	if app.popup != nil {
		setWindowIcons(app.popup.hwnd)
	}
	n := trayData()
	call(pShellNotifyIconW, NIM_MODIFY, uintptr(unsafe.Pointer(&n)))
	if old1 != app.icon && old1 != 0 {
		call(pDestroyIcon, old1)
	}
	if old2 != app.iconSm && old2 != 0 {
		call(pDestroyIcon, old2)
	}
	// shortcuts (only rewrite ones that exist — a portable copy has none)
	exe := exePath()
	for _, lnk := range []string{desktopShortcut(), startShortcut(), pinnedShortcut()} {
		if _, err := os.Stat(lnk); err == nil {
			createShortcut(lnk, exe, "Customize and run your Voltage Deck")
		}
	}
	if samePath(exe, installedExe()) {
		registerUninstall(exe)
	}
	updateJumpList()
	call(pSHChangeNotify, 0x08000000 /*SHCNE_ASSOCCHANGED*/, 0, 0, 0) // ask Explorer to redraw icons
}

// ---------- preview in Settings ----------

var previewImages = map[uintptr]*image.RGBA{}

// drawRGBA alpha-blends a premultiplied RGBA image onto a DC.
func drawRGBA(dc uintptr, img *image.RGBA, x, y int) {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	type bmiHeader struct {
		Size                                uint32
		Width, Height                       int32
		Planes, BitCount                    uint16
		Compression, SizeImage              uint32
		XPels, YPels, ClrUsed, ClrImportant int32
	}
	bi := bmiHeader{Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32}
	bi.Size = uint32(unsafe.Sizeof(bi))
	var bits unsafe.Pointer
	dib := call(pCreateDIBSection, dc, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if dib == 0 {
		return
	}
	defer call(pDeleteObject, dib)
	px := unsafe.Slice((*byte)(bits), w*h*4)
	for i := 0; i < w*h; i++ { // RGBA → BGRA (both premultiplied)
		px[i*4+0], px[i*4+1], px[i*4+2], px[i*4+3] = img.Pix[i*4+2], img.Pix[i*4+1], img.Pix[i*4+0], img.Pix[i*4+3]
	}
	mdc := call(pCreateCompatibleDC, dc)
	old := call(pSelectObject, mdc, dib)
	call(pAlphaBlend, dc, uintptr(x), uintptr(y), uintptr(w), uintptr(h), mdc, 0, 0, uintptr(w), uintptr(h), uintptr(255)<<16|uintptr(1)<<24)
	call(pSelectObject, mdc, old)
	call(pDeleteDC, mdc)
}
