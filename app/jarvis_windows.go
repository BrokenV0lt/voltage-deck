//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

// jarvisExe is where the Jarvis app is installed on this PC ("" = it isn't).
func jarvisExe() string {
	p := filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Jarvis", "Jarvis.exe")
	if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
		return p
	}
	return ""
}

func runJarvis(a *Action) error {
	args := JarvisArgs(a)
	if args == "" {
		return fmt.Errorf("nothing chosen for Jarvis to do")
	}
	exe := jarvisExe()
	if exe == "" {
		return fmt.Errorf("Jarvis isn't installed on this PC")
	}
	return app.uiDoErr(func() error {
		call(pAllowSetForegroundWindow, ^uintptr(0)) // so he can come to the front
		return shellOpen(exe, args)
	})
}

var pAllowSetForegroundWindow = user32.NewProc("AllowSetForegroundWindow")

// ---------- another app pressing one of our keys ----------

const copyDataRunKey = 0x56444B31 // "VDK1"

// Exit codes of "Voltage Deck.exe --run-key", for the app that started it.
const (
	runKeyDone       = 0
	runKeyChanged    = 3
	runKeyNotRunning = 4
)

// sendRunKey hands a key to the running Voltage Deck and says how that went.
func sendRunKey(w uintptr, want string) int {
	u, err := syscall.UTF16FromString(want)
	if err != nil || len(u) > 1000 {
		return runKeyChanged
	}
	cd := copyDataStruct{Data: copyDataRunKey, Len: uint32(len(u) * 2), Ptr: uintptr(unsafe.Pointer(&u[0]))}
	if call(pSendMessageW, w, 0x004A /*WM_COPYDATA*/, 0, uintptr(unsafe.Pointer(&cd))) == 1 {
		return runKeyDone
	}
	return runKeyChanged
}

// onRunKey runs a saved key by its place and label. It works on any page, without switching to it.
func onRunKey(want string) uintptr {
	k, pr, pg, i := FindRunKey(app.cfg.Profiles, want)
	if k == nil {
		return 0
	}
	act, label, where := k.Action.Clone(), k.Label, fmt.Sprintf("%d/%d/%d", pr, pg, i)
	if pr == app.cfg.ActiveProfile && pg == app.page {
		app.flashKey(i)
	}
	select {
	case app.jobs <- func() {
		if err := run(act, where, 0); err != nil {
			app.toast(fmt.Sprintf("%s: %s", label, err.Error()), true)
		}
	}:
		return 1
	default:
		return 0
	}
}
