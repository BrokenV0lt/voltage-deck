//go:build windows

package main

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unsafe"
)

type Popup struct {
	hwnd     uintptr
	ed       *Editor
	w, h     int
	okText   string
	onOK     func() bool
	onCancel func()
	build    func(ed *Editor)
	okDone   bool
	closeTxt string // label of the dismiss button ("Cancel" when empty)
}

// nextCloseText is picked up by the next openPopup (used by openInfo).
var nextCloseText string

func openPopup(title string, w, h int, okText string, build func(ed *Editor), onOK func() bool) *Popup {
	if app.popup != nil {
		closePopup()
	}
	showMain()
	style := uintptr(WS_POPUP | WS_CAPTION | WS_SYSMENU | WS_CLIPCHILDREN)
	r := RECT{0, 0, S(w), S(h)}
	call(pAdjustWindowRectEx, uintptr(unsafe.Pointer(&r)), style, 0, WS_EX_DLGMODALFRAME)
	var mr RECT
	call(pGetWindowRect, app.hwnd, uintptr(unsafe.Pointer(&mr)))
	pw, ph := r.Right-r.Left, r.Bottom-r.Top
	x, y := mr.Left+(mr.Right-mr.Left-pw)/2, mr.Top+(mr.Bottom-mr.Top-ph)/2
	p := &Popup{w: w, h: h, onOK: onOK, okText: okText, build: build, closeTxt: nextCloseText}
	nextCloseText = ""
	app.popup = p
	p.hwnd = call(pCreateWindowExW, WS_EX_DLGMODALFRAME|WS_EX_CONTROLPARENT, wptr("VoltageDeckPopup"), wptr(title), style,
		uintptr(x), uintptr(y), uintptr(pw), uintptr(ph), app.hwnd, 0, app.inst, 0)
	darkTitleBar(p.hwnd)
	p.fill()
	call(pEnableWindow, app.hwnd, 0)
	call(pShowWindow, p.hwnd, SW_SHOW)
	call(pSetForegroundWindow, p.hwnd)
	return p
}

func (p *Popup) fill() {
	p.ed = &Editor{parent: p.hwnd, x: 22, y: 20, w: p.w - 44}
	p.build(p.ed)
	ct := p.closeTxt
	if ct == "" {
		ct = "Cancel"
	}
	p.ed.buttonAt(ct, p.w-22-96, p.h-54, 96, 34, "normal", func() { closePopup() })
	if p.okText != "" {
		p.ed.buttonAt(p.okText, p.w-22-96-8-120, p.h-54, 120, 34, "primary", func() {
			if p.onOK == nil || p.onOK() {
				p.okDone = true
				closePopup()
			}
		})
	}
}

func closePopup() {
	p := app.popup
	if p == nil {
		return
	}
	stopRecording()
	app.popup = nil
	if !p.okDone && p.onCancel != nil {
		p.onCancel()
	}
	call(pEnableWindow, app.hwnd, 1)
	p.ed.destroy()
	call(pDestroyWindow, p.hwnd)
	call(pSetForegroundWindow, app.hwnd)
	call(pInvalidateRect, app.hwnd, 0, 0)
}

func popupProc(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	switch msg {
	case WM_ERASEBKGND:
		var r RECT
		call(pGetClientRect, hwnd, uintptr(unsafe.Pointer(&r)))
		call(pFillRect, wp, uintptr(unsafe.Pointer(&r)), app.bPanel)
		if app.popup != nil && app.popup.hwnd == hwnd {
			app.popup.ed.paintFields(painter{wp})
		}
		return 1
	case WM_COMMAND:
		if h := app.handlers[loword(wp)]; h != nil && lp != 0 {
			h(hiword(wp))
		} else if loword(wp) == 2 { // IDCANCEL from Esc
			closePopup()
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
		call(pSetBkColor, wp, cPanel)
		return app.bPanel
	case WM_CLOSE:
		closePopup()
		return 0
	}
	return call(pDefWindowProcW, hwnd, uintptr(msg), wp, lp)
}

// stepPopup edits one action (used for multi-action steps and toggle sides).
func stepPopup(title string, a *Action, onOK func()) *Popup {
	allowed := []string{"hotkey", "text", "media", "launch", "website", "sound", "sound_stop", "obs_scene", "obs_mute", "obs_stream", "obs_record", "obs_replay", "obs_source", "page", "profile", "delay", "none"}
	if app.cfg.Settings.TwitchClientID != "" || strings.HasPrefix(a.Type, "twitch_") {
		allowed = append(allowed[:len(allowed)-2:len(allowed)-2], "twitch_clip", "twitch_marker", "twitch_ad", "twitch_chat", "delay", "none")
	}
	if a.Type == "jarvis" || jarvisExe() != "" {
		allowed = slices.Insert(allowed, indexOf(allowed, "obs_scene"), "jarvis")
	}
	var build func(ed *Editor)
	build = func(ed *Editor) {
		ed.caption("Action")
		names := []string{}
		for _, id := range allowed {
			names = append(names, ActionTypeName(id))
		}
		ed.combo(names, maxInt(0, indexOf(allowed, a.Type)), false, func(i int, _ string) {
			if i >= 0 && allowed[i] != a.Type {
				*a = *NewAction(allowed[i])
				rebuildPopup(build)
			}
		})
		actionFields(ed, a, func() {}, func() { rebuildPopup(build) }, false)
	}
	return openPopup(title, 500, 560, "OK", build, func() bool { onOK(); return true })
}

func rebuildPopup(build func(ed *Editor)) {
	p := app.popup
	if p == nil {
		return
	}
	p.ed.destroy()
	if build != nil {
		p.build = build
	}
	p.fill()
	repaintAll(p.hwnd)
}

func confirm(title, text, okText string, onOK func()) {
	confirmOr(title, text, okText, onOK, nil)
}

// confirmOr is confirm with something to do on Cancel (e.g. reopen the window it came from).
func confirmOr(title, text, okText string, onOK, onCancel func()) {
	lines := noteLines(text, 52)
	p := openPopup(title, 460, 130+18*lines, okText, func(ed *Editor) {
		ed.note(text, lines)
	}, func() bool { app.later(onOK); return true })
	p.onCancel = onCancel
}

// openInfo is the app's own themed message (instead of a plain Windows message box).
func openInfo(title, text string) {
	lines := noteLines(text, 60)
	nextCloseText = "OK"
	openPopup(title, 520, 110+18*lines, "", func(ed *Editor) { ed.note(text, lines) }, nil)
}

// noteLines guesses how many lines a note needs at about perLine characters a line.
func noteLines(text string, perLine int) int {
	n := 0
	for _, l := range strings.Split(text, "\n") {
		n += 1 + len([]rune(l))/perLine
	}
	return n
}

func prompt(title, label, initial string, maxLen int, onOK func(string) bool) {
	var h uintptr
	openPopup(title, 420, 190, "OK", func(ed *Editor) {
		ed.caption(label)
		h = ed.edit(initial, false, 30, 0, nil)
		call(pSendMessageW, h, EM_SETLIMITTEXT, uintptr(maxLen), 0)
		call(pSetFocus, h)
		call(pSendMessageW, h, 0x00B1 /*EM_SETSEL*/, 0, ^uintptr(0))
	}, func() bool { return onOK(strings.TrimSpace(getText(h))) })
}

// ---------- profile & page management ----------

func newProfile() {
	prompt("New profile", "Profile name (e.g. CS2, Just Chatting)", "", 24, func(n string) bool {
		if n == "" {
			return false
		}
		p := &Profile{Name: uniqueProfileName(n), Pages: []*Page{blankPage("Page 1")}}
		app.cfg.Profiles = append(app.cfg.Profiles, p)
		app.save()
		refreshProfileCombo()
		app.gotoProfile(len(app.cfg.Profiles)-1, true)
		return true
	})
}

func renameProfile() {
	prompt("Rename profile", "Profile name", app.prof().Name, 24, func(n string) bool {
		if n == "" {
			return false
		}
		old := app.prof().Name
		if !strings.EqualFold(n, old) {
			n = uniqueProfileName(n)
		}
		app.prof().Name = n
		RenameProfileLinks(app.cfg.Profiles, old, n)
		if app.dirty && app.draft != nil {
			RenameProfileLinks([]*Profile{{Pages: []*Page{{Keys: []*Key{app.draft}}}}}, old, n)
		}
		app.save()
		refreshProfileCombo()
		app.rebuildEditor()
		updateJumpList()
		call(pInvalidateRect, app.hwnd, 0, 0)
		return true
	})
}

func deleteProfile() {
	if len(app.cfg.Profiles) <= 1 {
		app.toast("You need at least one profile.", true)
		return
	}
	confirm("Delete profile", "Delete the profile \""+app.prof().Name+"\" and all its pages?\n\nThis can't be undone (unless you exported it).", "Delete", func() {
		i := app.cfg.ActiveProfile
		app.cfg.Profiles = append(app.cfg.Profiles[:i], app.cfg.Profiles[i+1:]...)
		app.cfg.ActiveProfile = 0
		app.manualProfile = 0
		app.page = 0
		app.save()
		refreshProfileCombo()
		app.rebuildEditor()
		updateJumpList()
	})
}

func profileApps() {
	p := app.prof()
	var edit uintptr
	apps := runningApps()
	openPopup("Game link — "+p.Name, 500, 400, "Save", func(ed *Editor) {
		ed.note("When one of these programs is in front, the deck switches to this profile automatically. When you leave it, the deck goes back to the profile you picked yourself.", 3)
		ed.caption("Programs (one per line)")
		edit = ed.edit(strings.Join(p.Apps, "\r\n"), true, 110, 0, nil)
		ed.caption("Add a program that's running now")
		var cb uintptr
		cb = ed.comboAt(ed.x, ed.y, ed.w-90, apps, -1, false, nil)
		ed.buttonAt("Add", ed.x+ed.w-82, ed.y, 82, 30, "normal", func() {
			i := int(int32(call(pSendMessageW, cb, CB_GETCURSEL, 0, 0)))
			if i < 0 {
				return
			}
			cur := strings.TrimSpace(getText(edit))
			if cur != "" {
				cur += "\r\n"
			}
			setText(edit, cur+apps[i])
		})
		ed.y += 42
		ed.note("Example: cs2.exe", 1)
	}, func() bool {
		list := []string{}
		for _, l := range strings.Split(strings.ReplaceAll(getText(edit), "\r", ""), "\n") {
			if l = strings.ToLower(strings.TrimSpace(l)); l != "" {
				if !strings.HasSuffix(l, ".exe") {
					l += ".exe"
				}
				list = append(list, l)
			}
		}
		p.Apps = list
		app.save()
		if len(list) > 0 && !app.cfg.Settings.AutoSwitch {
			app.toast("Saved. Auto-switching is off — turn it on in Settings.", true)
		} else {
			app.toast("Saved game link for "+p.Name+".", false)
		}
		return true
	})
}

func addPage() {
	p := app.prof()
	if len(p.Pages) >= 8 {
		app.toast("Up to 8 pages per profile.", true)
		return
	}
	pg := blankPage(fmt.Sprintf("Page %d", len(p.Pages)+1))
	// give every new page a way back to page 1 on K12
	pg.Keys[11] = &Key{Label: "< PAGE 1", Color: "#555b6b", Action: &Action{Type: "page", To: "1"}}
	p.Pages = append(p.Pages, pg)
	app.save()
	app.gotoPage(strconv.Itoa(len(p.Pages)))
	app.toast("New page added. K12 takes you back to page 1 — give a key on page 1 a \"Switch page\" action to get here.", false)
}

func addPianoPage(major bool) {
	p := app.prof()
	if len(p.Pages) >= 8 {
		app.toast("Up to 8 pages per profile.", true)
		return
	}
	p.Pages = append(p.Pages, PianoPage(major))
	app.save()
	app.gotoPage(strconv.Itoa(len(p.Pages)))
	if !linkUp() {
		app.toast("Piano page added. Holding notes needs the Voltage firmware: More → Set up deck.", true)
		return
	}
	app.toast("Piano page added. In FL Studio, turn on Typing keyboard to piano (Ctrl+T), then play.", false)
}

func addMidiPage(kind string) {
	p := app.prof()
	if len(p.Pages) >= 8 {
		app.toast("Up to 8 pages per profile.", true)
		return
	}
	p.Pages = append(p.Pages, MidiPage(kind))
	app.save()
	app.gotoPage(strconv.Itoa(len(p.Pages)))
	if err := midiReady(); err != nil {
		app.toast("MIDI page added. "+err.Error()+".", true)
		return
	}
	app.toast("MIDI page added. In your music app's MIDI settings, turn on the input called \"Voltage Deck\".", false)
}

func addSoundBoardPage() {
	p := app.prof()
	if len(p.Pages) >= 8 {
		app.toast("Up to 8 pages per profile.", true)
		return
	}
	files := fileDialogMulti(app.hwnd, "Pick up to 11 sounds for the page", "Audio (*.mp3;*.wav)|*.mp3;*.wav|All audio|*.mp3;*.wav;*.wma;*.m4a")
	if len(files) == 0 {
		return
	}
	sort.Strings(files)
	extra := len(files) > NumKeys-1
	pg := SoundBoardPage("Sounds", files)
	p.Pages = append(p.Pages, pg)
	app.save()
	app.gotoPage(strconv.Itoa(len(p.Pages)))
	if extra {
		app.toast(fmt.Sprintf("Made a sound board with the first %d sounds. K12 stops all sounds.", NumKeys-1), true)
	} else {
		app.toast("Sound board ready. Press a key again to stop its sound; K12 stops them all.", false)
	}
}

func renamePage() {
	pg := app.curPage()
	prompt("Rename page", "Page name", pg.Name, 14, func(n string) bool {
		if n == "" {
			return false
		}
		pg.Name = n
		app.save()
		app.rebuildEditor()
		updateJumpList()
		return true
	})
}

func deletePage() {
	p := app.prof()
	if len(p.Pages) <= 1 {
		app.toast("A profile needs at least one page.", true)
		return
	}
	confirm("Delete page", "Delete the page \""+app.curPage().Name+"\" and its 12 keys?", "Delete", func() {
		p.Pages = append(p.Pages[:app.page], p.Pages[app.page+1:]...)
		app.page = 0
		app.save()
		app.rebuildEditor()
		updateJumpList()
	})
}

func addJarvisPage() {
	p := app.prof()
	if len(p.Pages) >= 8 {
		app.toast("Up to 8 pages per profile.", true)
		return
	}
	p.Pages = append(p.Pages, JarvisPage())
	app.save()
	app.gotoPage(strconv.Itoa(len(p.Pages)))
	app.toast("Jarvis page added.", false)
}
