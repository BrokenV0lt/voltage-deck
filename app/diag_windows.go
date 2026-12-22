//go:build windows

package main

// "Copy diagnostics": a short, secret-free summary to paste when asking for help.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

var ntdll = syscall.NewLazyDLL("ntdll.dll")

var (
	pOpenClipboard    = user32.NewProc("OpenClipboard")
	pCloseClipboard   = user32.NewProc("CloseClipboard")
	pEmptyClipboard   = user32.NewProc("EmptyClipboard")
	pSetClipboardData = user32.NewProc("SetClipboardData")
	pGlobalAlloc      = kernel32.NewProc("GlobalAlloc")
	pGlobalLock       = kernel32.NewProc("GlobalLock")
	pGlobalUnlock     = kernel32.NewProc("GlobalUnlock")
	pGlobalFree       = kernel32.NewProc("GlobalFree")
	pRtlGetVersion    = ntdll.NewProc("RtlGetVersion")
)

func windowsBuild() string {
	var v struct {
		Size, Major, Minor, Build, Platform uint32
		CSD                                 [128]uint16
	}
	v.Size = uint32(unsafe.Sizeof(v))
	if pRtlGetVersion.Find() != nil {
		return "unknown"
	}
	call(pRtlGetVersion, uintptr(unsafe.Pointer(&v)))
	return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Build)
}

// Diagnostics never includes passwords, tokens, key labels, actions, file paths or OBS host names.
func Diagnostics() string {
	var b strings.Builder
	st := app.cfg.Settings
	fmt.Fprintf(&b, "%s %s (%s/%s)\n", AppName, AppVersion, runtime.GOOS, runtime.GOARCH)
	fmt.Fprintf(&b, "Windows %s, text size %.0f%%, mode %s\n", windowsBuild(), windowsTextScale()*100, orDefault2(st.Mode, "dark"))
	fmt.Fprintf(&b, "Deck: %s\n", deckStatusText())
	bd := app.board
	if bd.Model.Name != "" {
		fmt.Fprintf(&b, "Board: %s (%s, %s)", bd.Model.Name, bd.Model.Chip, orDefault2(bd.Model.Connector, "?"))
		if bd.CircuitPy != "" {
			fmt.Fprintf(&b, ", CircuitPython %s", bd.CircuitPy)
		}
		if bd.Firmware != "" {
			fmt.Fprintf(&b, ", %s", bd.Firmware)
		}
		b.WriteString("\n")
	}
	if linkUp() {
		fw := linkInfo()
		fmt.Fprintf(&b, "Voltage firmware %s on %s, %d keys, link up\n", fw.Version(), fw.Chip, fw.Keys)
	}
	fmt.Fprintf(&b, "Key codes taken by other programs: %d\n", app.hotkeyFails)
	if st.OBSEnabled {
		c := "not connected"
		if app.obs.Connected() {
			c = "connected"
		} else if e := app.obs.LastError(); e != "" {
			c += " (" + e + ")"
		}
		fmt.Fprintf(&b, "OBS: %s\n", c)
	} else {
		b.WriteString("OBS: off\n")
	}
	if twitchReady() {
		b.WriteString("Twitch: signed in\n")
	} else {
		b.WriteString("Twitch: off\n")
	}
	pages, holds := 0, 0
	for _, p := range app.cfg.Profiles {
		pages += len(p.Pages)
		for _, pg := range p.Pages {
			for _, k := range pg.Keys {
				if k.Hold != nil || k.Double != nil {
					holds++
				}
			}
		}
	}
	fmt.Fprintf(&b, "Profiles: %d, pages: %d, keys with hold/double: %d\n", len(app.cfg.Profiles), pages, holds)
	fmt.Fprintf(&b, "Wallpaper: %v, auto backups: %v\n", st.Wallpaper != "", !st.NoAutoBackup)
	if fi, err := os.Stat(filepath.Join(ConfigDir(), "crash.txt")); err == nil && fi.Size() > 0 {
		fmt.Fprintf(&b, "Crash log: %d bytes (crash.txt in the settings folder; %s)\n", fi.Size(), fi.ModTime().Format("2006-01-02 15:04"))
	}
	return b.String()
}

func setClipboardText(hwnd uintptr, s string) error {
	u, err := syscall.UTF16FromString(strings.ReplaceAll(s, "\n", "\r\n"))
	if err != nil {
		return err
	}
	if call(pOpenClipboard, hwnd) == 0 {
		return errors.New("the clipboard is busy — try again")
	}
	defer call(pCloseClipboard)
	call(pEmptyClipboard)
	h := call(pGlobalAlloc, 0x0002 /*GMEM_MOVEABLE*/, uintptr(len(u)*2))
	if h == 0 {
		return errors.New("out of memory")
	}
	p := call(pGlobalLock, h)
	copy(unsafe.Slice((*uint16)(unsafe.Pointer(p)), len(u)), u)
	call(pGlobalUnlock, h)
	if call(pSetClipboardData, 13 /*CF_UNICODETEXT*/, h) == 0 {
		call(pGlobalFree, h)
		return errors.New("couldn't copy")
	}
	return nil
}

func copyDiagnostics() {
	if err := setClipboardText(app.hwnd, Diagnostics()); err != nil {
		app.toast("Couldn't copy: "+err.Error(), true)
		return
	}
	app.toast("Diagnostics copied — paste them where you're asking for help. No passwords or keys are included.", false)
}
