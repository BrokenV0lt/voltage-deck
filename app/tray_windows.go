//go:build windows

package main

import (
	"fmt"
	"syscall"
	"time"
	"unsafe"
)

// ---------- tray ----------

func trayData() NOTIFYICONDATA {
	n := NOTIFYICONDATA{HWnd: app.hwnd, UID: 1, UFlags: NIF_MESSAGE | NIF_ICON | NIF_TIP, UCallbackMessage: WM_TRAY, HIcon: app.iconSm}
	n.CbSize = uint32(unsafe.Sizeof(n))
	tip := fmt.Sprintf("%s — %s / %s", app.cfg.Settings.DeckName, app.prof().Name, app.curPage().Name)
	copy(n.SzTip[:127], syscall.StringToUTF16(tip))
	return n
}
func addTray() {
	n := trayData()
	call(pShellNotifyIconW, NIM_ADD, uintptr(unsafe.Pointer(&n)))
}
func updateTrayTip() {
	n := trayData()
	call(pShellNotifyIconW, NIM_MODIFY, uintptr(unsafe.Pointer(&n)))
}
func removeTray() {
	n := trayData()
	call(pShellNotifyIconW, NIM_DELETE, uintptr(unsafe.Pointer(&n)))
}
func balloon(title, msg string) {
	n := trayData()
	n.UFlags = NIF_INFO
	copy(n.SzInfoTitle[:63], syscall.StringToUTF16(title))
	copy(n.SzInfo[:255], syscall.StringToUTF16(msg))
	n.DwInfoFlags = 4 // user icon
	call(pShellNotifyIconW, NIM_MODIFY, uintptr(unsafe.Pointer(&n)))
}
func trayMenu() {
	m := call(pCreatePopupMenu)
	for i, pg := range app.prof().Pages {
		f := uintptr(MF_STRING)
		if i == app.page {
			f |= MF_CHECKED
		}
		call(pAppendMenuW, m, f, uintptr(200+i), wptr("Page: "+pg.Name))
	}
	if len(app.prof().Pages) > 1 {
		call(pAppendMenuW, m, MF_STRING, 5, wptr("Next page"))
	}
	call(pAppendMenuW, m, MF_SEPARATOR, 0, 0)
	if len(app.cfg.Profiles) > 1 {
		sub := call(pCreatePopupMenu)
		for i, p := range app.cfg.Profiles {
			f := uintptr(MF_STRING)
			if i == app.cfg.ActiveProfile {
				f |= MF_CHECKED
			}
			call(pAppendMenuW, sub, f, uintptr(100+i), wptr(p.Name))
		}
		call(pAppendMenuW, m, MF_POPUP, sub, wptr("Profile"))
		call(pAppendMenuW, m, MF_SEPARATOR, 0, 0)
	}
	call(pAppendMenuW, m, MF_STRING, 1, wptr("Open "+AppName))
	call(pAppendMenuW, m, MF_STRING, 4, wptr("Settings…"))
	f := uintptr(MF_STRING)
	if app.cfg.Settings.StartWithWindows {
		f |= MF_CHECKED
	}
	call(pAppendMenuW, m, f, 2, wptr("Start with Windows"))
	call(pAppendMenuW, m, MF_SEPARATOR, 0, 0)
	call(pAppendMenuW, m, MF_STRING, 3, wptr("Quit"))
	var pt POINT
	call(pGetCursorPos, uintptr(unsafe.Pointer(&pt)))
	call(pSetForegroundWindow, app.hwnd)
	cmd := call(pTrackPopupMenu, m, TPM_RETURNCMD|TPM_RIGHTBUTTON|TPM_BOTTOMALIGN, uintptr(pt.X), uintptr(pt.Y), 0, app.hwnd, 0)
	call(pDestroyMenu, m)
	switch {
	case cmd == 1:
		showMain()
	case cmd == 2:
		app.cfg.Settings.StartWithWindows = !app.cfg.Settings.StartWithWindows
		setStartWithWindows(app.cfg.Settings.StartWithWindows)
		app.save()
	case cmd == 4:
		openSettings("")
	case cmd == 5:
		app.gotoPage("next")
	case cmd == 3:
		showMain()
		app.confirmLeave(func() { call(pDestroyWindow, app.hwnd) })
	case cmd >= 200 && int(cmd-200) < len(app.prof().Pages):
		app.gotoPage(fmt.Sprint(cmd - 199))
	case cmd >= 100 && int(cmd-100) < len(app.cfg.Profiles):
		app.gotoProfile(int(cmd-100), true)
	}
}

// ---------- key recording (low-level keyboard hook, only while recording) ----------

// modifiers held while recording, tracked from the hook's own events (GetAsyncKeyState isn't reliable here)
var hookMods = map[string]bool{}

func modName(vk uint16) string {
	switch vk {
	case 0x11, 0xA2, 0xA3:
		return "CTRL"
	case 0x10, 0xA0, 0xA1:
		return "SHIFT"
	case 0x12, 0xA4, 0xA5:
		return "ALT"
	case 0x5B, 0x5C:
		return "WIN"
	}
	return ""
}

var hookCB = syscall.NewCallback(func(code, wp, lp uintptr) uintptr {
	if int32(code) < 0 {
		return call(pCallNextHookEx, 0, code, wp, lp)
	}
	kb := (*KBDLLHOOKSTRUCT)(unsafe.Pointer(lp))
	vk := uint16(kb.VkCode)
	down := wp == WM_KEYDOWN || wp == WM_SYSKEYDOWN
	if m := modName(vk); m != "" {
		hookMods[m] = down
		return call(pCallNextHookEx, 0, code, wp, lp) // let modifiers through so nothing gets stuck
	}
	if !down {
		return call(pCallNextHookEx, 0, code, wp, lp)
	}
	mods := []string{}
	for _, m := range []string{"CTRL", "SHIFT", "ALT", "WIN"} {
		if hookMods[m] {
			mods = append(mods, m)
		}
	}
	name := nameByVK[vk]
	if vk == 0x1B && len(mods) == 0 {
		app.recorded = nil // Esc cancels
	} else if name != "" {
		app.recorded = append(mods, name)
	} else {
		return 1 // a key we can't name: ignore it and keep listening
	}
	call(pPostMessageW, app.hwnd, WM_RECORDED, 0, 0)
	return 1 // the recorded key doesn't reach other apps
})

var recordSeq uintptr

func startRecording(cb func([]string)) {
	stopRecording()
	app.recordCB = cb
	app.recorded = nil
	hookMods = map[string]bool{"CTRL": keyHeld(0x11), "SHIFT": keyHeld(0x10), "ALT": keyHeld(0x12), "WIN": keyHeld(0x5B) || keyHeld(0x5C)}
	app.recordHook = call(pSetWindowsHookExW, 13 /*WH_KEYBOARD_LL*/, hookCB, app.inst, 0)
	recordSeq++
	seq := recordSeq
	// never hold the keyboard for long: give up after 15 seconds
	time.AfterFunc(15*time.Second, func() { call(pPostMessageW, app.hwnd, WM_RECORDED, 1, seq) })
}
func stopRecording() {
	if app.recordHook != 0 {
		call(pUnhookWindowsHookEx, app.recordHook)
		app.recordHook = 0
	}
}
