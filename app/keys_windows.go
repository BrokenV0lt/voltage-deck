//go:build windows

package main

import (
	"fmt"
	"unsafe"
)

// ---------- the main window's quiet controls: profile row, page menu, More ----------

func buildTopControls() {
	ed := &Editor{parent: app.hwnd}
	app.profileCombo = ed.comboAt(124, 104, 200, nil, 0, false, func(i int, _ string) {
		if i < 0 || i == app.cfg.ActiveProfile {
			return
		}
		app.confirmLeave(func() { app.gotoProfile(i, true) })
		call(pSendMessageW, app.profileCombo, CB_SETCURSEL, uintptr(app.cfg.ActiveProfile), 0)
	})
	refreshProfileCombo()
	guard := func(f func()) func() { return func() { app.confirmLeave(f) } }
	app.profMenuBtn = ed.buttonAt("···", 332, 104, 40, 32, "ghost", func() {
		switch menuBelow(app.profMenuBtn, []menuItem{
			{id: 1, text: "New profile"}, {id: 2, text: "Rename…"}, {id: 3, text: "Game link…"},
			{id: 5, text: "Share this profile…"}, {},
			{id: 4, text: "Delete profile", off: len(app.cfg.Profiles) < 2},
		}) {
		case 1:
			guard(newProfile)()
		case 2:
			renameProfile()
		case 3:
			profileApps()
		case 4:
			guard(deleteProfile)()
		case 5:
			guard(shareProfile)()
		}
	})
	app.pageMenuBtn = ed.buttonAt("···", 648, 154, 40, 32, "ghost", func() {
		switch menuBelow(app.pageMenuBtn, []menuItem{
			{id: 1, text: "Add page", off: len(app.prof().Pages) >= 8},
			{id: 4, text: "New sound board page…", off: len(app.prof().Pages) >= 8},
			{text: "New piano page (FL Studio)", off: len(app.prof().Pages) >= 8, sub: []menuItem{
				{id: 5, text: "One octave, all 12 keys"}, {id: 6, text: "C major, 11 notes. K12 goes back to page 1"}}},
			{text: "New MIDI page", off: len(app.prof().Pages) >= 8, sub: []menuItem{
				{id: 7, text: "Notes: one octave, all 12 keys"}, {id: 8, text: "Drum pads: 11 pads. K12 goes back to page 1"},
				{id: 9, text: "Buttons to link: 11 switches. K12 goes back to page 1"}}},
			{id: 10, text: "New Jarvis page", off: len(app.prof().Pages) >= 8, hide: jarvisExe() == ""},
			{id: 2, text: "Rename page…"}, {},
			{id: 3, text: "Delete page", off: len(app.prof().Pages) < 2},
		}) {
		case 1:
			guard(addPage)()
		case 2:
			renamePage()
		case 3:
			guard(deletePage)()
		case 4:
			guard(addSoundBoardPage)()
		case 5:
			guard(func() { addPianoPage(false) })()
		case 6:
			guard(func() { addPianoPage(true) })()
		case 7:
			guard(func() { addMidiPage("notes") })()
		case 8:
			guard(func() { addMidiPage("pads") })()
		case 9:
			guard(func() { addMidiPage("buttons") })()
		case 10:
			guard(addJarvisPage)()
		}
	})
	app.moreBtn = ed.buttonAt("More", 602, 702, 86, 36, "normal", func() {
		switch menuBelow(app.moreBtn, []menuItem{
			{id: 1, text: "Set up deck…"}, {id: 2, text: "Print key labels"},
			{id: 3, text: "Import profiles…"}, {id: 4, text: "Export profiles…"}, {},
			{id: 5, text: "Help"},
		}) {
		case 1:
			setupDeckFlow()
		case 2:
			printLabels()
		case 3:
			importProfiles()
		case 4:
			exportProfiles()
		case 5:
			showHelp()
		}
	})
}

// ---------- pop-up menus ----------

type menuItem struct {
	id   int // 0 = separator
	text string
	off  bool // greyed out
	on   bool // check mark
	hide bool // not in the menu
	sub  []menuItem
}

func buildMenu(items []menuItem) uintptr {
	m := call(pCreatePopupMenu)
	for _, it := range items {
		if it.hide {
			continue
		}
		switch {
		case it.id == 0 && it.sub == nil:
			call(pAppendMenuW, m, MF_SEPARATOR, 0, 0)
		case it.sub != nil:
			f := uintptr(MF_POPUP)
			if it.off {
				f |= 0x1 /*MF_GRAYED*/
			}
			call(pAppendMenuW, m, f, buildMenu(it.sub), wptr(it.text))
		default:
			f := uintptr(MF_STRING)
			if it.off {
				f |= 0x1 /*MF_GRAYED*/
			}
			if it.on {
				f |= MF_CHECKED
			}
			call(pAppendMenuW, m, f, uintptr(it.id), wptr(it.text))
		}
	}
	return m
}

// menuAt shows a menu at a screen point and returns the chosen id (0 = none).
func menuAt(x, y int32, items []menuItem) int {
	m := buildMenu(items)
	defer call(pDestroyMenu, m)
	return int(call(pTrackPopupMenu, m, TPM_RETURNCMD|TPM_RIGHTBUTTON, uintptr(x), uintptr(y), 0, app.hwnd, 0))
}

// menuBelow shows a menu under a control.
func menuBelow(ctrl uintptr, items []menuItem) int {
	var r RECT
	call(pGetWindowRect, ctrl, uintptr(unsafe.Pointer(&r)))
	return menuAt(r.Left, r.Bottom+S(4), items)
}

// ---------- undo ----------

type undoStep struct {
	what string
	page *Page // the page itself, so deleting or adding profiles and pages can't point it at the wrong one
	keys []*Key
}

// pushUndo remembers a page's keys before a change so it can be undone.
func (a *App) pushUndo(what string, prof, pg int) {
	if prof >= len(a.cfg.Profiles) || pg >= len(a.cfg.Profiles[prof].Pages) {
		return
	}
	st := undoStep{what: what, page: a.cfg.Profiles[prof].Pages[pg]}
	for _, k := range a.cfg.Profiles[prof].Pages[pg].Keys {
		st.keys = append(st.keys, k.Clone())
	}
	a.undo = append(a.undo, st)
	if len(a.undo) > 30 {
		a.undo = a.undo[len(a.undo)-30:]
	}
	a.updateSaveButtons()
}

// undoLast puts back the keys as they were before the last saved change.
func (a *App) undoLast() {
	if len(a.undo) == 0 {
		a.toast("Nothing to undo.", false)
		return
	}
	st := a.undo[len(a.undo)-1]
	a.undo = a.undo[:len(a.undo)-1]
	found := false
	for _, p := range a.cfg.Profiles {
		for _, pg := range p.Pages {
			found = found || pg == st.page
		}
	}
	if !found {
		a.toast("Can't undo: that page has been deleted.", true)
		a.updateSaveButtons()
		return
	}
	st.page.Keys = st.keys
	a.save()
	a.dirty = false
	a.rebuildEditor()
	a.toast("Undone: "+st.what+".", false)
}

// ---------- key actions: right-click menu, swap, copy, paste ----------

// changeKeys applies a change to keys on the open page, with undo, after any unsaved edit is dealt with.
func (a *App) changeKeys(what string, f func(keys []*Key)) {
	a.confirmLeave(func() {
		a.pushUndo(what, a.cfg.ActiveProfile, a.page)
		f(a.curPage().Keys)
		a.save()
		a.dirty = false
		a.rebuildEditor()
		a.toast(what+".", false)
	})
}

func (a *App) swapKeys(i, j int) {
	if i == j || i < 0 || j < 0 || i >= NumKeys || j >= NumKeys {
		return
	}
	a.changeKeys(fmt.Sprintf("Swapped K%d and K%d", i+1, j+1), func(keys []*Key) {
		keys[i], keys[j] = keys[j], keys[i]
		a.sel = j
	})
}

func keyNumbers(except int, label func(i int) string) []menuItem {
	out := []menuItem{}
	for i := 0; i < NumKeys; i++ {
		out = append(out, menuItem{id: 100 + i, text: label(i), off: i == except})
	}
	return out
}

func (a *App) keyMenu(i int, x, y int32) {
	keys := a.curPage().Keys
	name := func(j int) string {
		l := keys[j].Label
		if l == "" {
			l = "empty"
		}
		return fmt.Sprintf("K%d  ·  %s", j+1, l)
	}
	swap := keyNumbers(i, name)
	dup := keyNumbers(i, name)
	for n := range dup {
		dup[n].id += 100
	}
	kbd := keys[i].Action != nil && (keys[i].Action.Type == "kbd" || keys[i].Action.Type == "midi") // these are held, so no hold or double-tap
	cmd := menuAt(x, y, []menuItem{
		{id: 1, text: "Copy"}, {id: 2, text: "Paste", off: clipboardKey == nil}, {},
		{text: "Swap with", sub: swap}, {text: "Copy to", sub: dup}, {},
		{id: 5, text: gestureLabel("When held", keys[i].Hold), off: kbd}, {id: 6, text: gestureLabel("When double-tapped", keys[i].Double), off: kbd}, {},
		{id: 3, text: "Test this key"}, {},
		{id: 4, text: "Clear key"},
	})
	switch {
	case cmd == 1:
		clipboardKey = keys[i].Clone()
		a.toast(fmt.Sprintf("Copied K%d — right-click another key and choose Paste.", i+1), false)
	case cmd == 2 && clipboardKey != nil:
		ck := clipboardKey.Clone()
		a.changeKeys(fmt.Sprintf("Pasted into K%d", i+1), func(keys []*Key) { keys[i] = ck; a.sel = i })
	case cmd == 3:
		a.pressKey(i)
	case cmd == 5 || cmd == 6:
		g := GestureHold
		if cmd == 6 {
			g = GestureDouble
		}
		a.confirmLeave(func() {
			c := a.curPage().Keys[i].Clone()
			editGesture(c, g, func() {}, func() {
				a.changeKeys(fmt.Sprintf("Changed K%d's %s action", i+1, g.String()), func(keys []*Key) { keys[i] = c; a.sel = i })
			})
		})
	case cmd == 4:
		a.changeKeys(fmt.Sprintf("Cleared K%d", i+1), func(keys []*Key) { keys[i] = BlankKey(); a.sel = i })
	case cmd >= 100 && cmd < 100+NumKeys:
		a.swapKeys(i, cmd-100)
	case cmd >= 200 && cmd < 200+NumKeys:
		j := cmd - 200
		src := keys[i].Clone()
		a.changeKeys(fmt.Sprintf("Copied K%d to K%d", i+1, j+1), func(keys []*Key) { keys[j] = src })
	}
}

// keyAt is the key under a client point, or -1.
func keyAt(x, y int32) int {
	for i, r := range app.keyRects {
		if inRect(r, x, y) {
			return i
		}
	}
	return -1
}

// ---------- mouse: click, right-click, drag one key onto another ----------

func onMouseDown(x, y int32) {
	if i := keyAt(x, y); i >= 0 {
		app.dragDown, app.dragging = true, false
		app.dragFrom, app.dragOver = i, i
		app.dragX, app.dragY = x, y
		call(pSetCapture, app.hwnd)
	}
}

func onMouseMove(x, y int32) {
	if !app.dragDown {
		return
	}
	if !app.dragging {
		dx, dy := x-app.dragX, y-app.dragY
		if dx*dx+dy*dy < S(6)*S(6) {
			return
		}
		app.dragging = true
	}
	if o := keyAt(x, y); o != app.dragOver {
		app.dragOver = o
		call(pInvalidateRect, app.hwnd, 0, 0)
	}
	call(pSetCursor, call(pLoadCursorW, 0, IDC_HAND))
}

// onMouseUp ends a drag; it returns true if it handled the click.
func onMouseUp(x, y int32) bool {
	if !app.dragDown {
		return false
	}
	was, from := app.dragging, app.dragFrom
	app.dragDown, app.dragging = false, false
	app.dragFrom, app.dragOver = -1, -1
	call(pReleaseCapture) // last: it calls back into the window, which would cancel a drag still marked as going on
	call(pInvalidateRect, app.hwnd, 0, 0)
	if was {
		if to := keyAt(x, y); to >= 0 && to != from {
			app.later(func() { app.swapKeys(from, to) })
		}
		return true
	}
	return false
}

// pickKeyIcon opens the icon chooser for the key being edited.
func pickKeyIcon(k *Key, changed func()) {
	const perRow, cell = 7, 52
	rows := (len(KeyIcons) + 1 + perRow - 1) / perRow
	nextCloseText = "Close"
	openPopup("Key icon", 24*2+perRow*cell, 92+rows*cell+60, "", func(ed *Editor) {
		choose := func(id string) func() {
			return func() {
				k.Icon = id
				changed()
				closePopup()
				app.rebuildEditor()
			}
		}
		h := ed.buttonAt("None", 24, 20, 46, 46, "icon", choose(""))
		buttons[h].on = k.Icon == ""
		for i, ic := range KeyIcons {
			n := i + 1
			h := ed.buttonAt(ic.Name, 24+(n%perRow)*cell, 20+(n/perRow)*cell, 46, 46, "icon", choose(ic.ID))
			buttons[h].icon, buttons[h].on = ic.ID, k.Icon == ic.ID
		}
		ed.x, ed.y, ed.w = 24, 20+rows*cell+6, perRow*cell
		ed.note("The icon shows on the key here in the app and in the tray pop-up.", 1)
	}, nil)
}
