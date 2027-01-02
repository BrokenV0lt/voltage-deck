//go:build windows

package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ---------- owner-drawn buttons ----------

type btnInfo struct {
	text   string
	style  string // normal | primary | danger | toggle | swatch
	color  uintptr
	color2 uintptr
	color3 uintptr
	on     bool
	icon   string // key icon ID (style "icon")
}

var buttons = map[uintptr]*btnInfo{}
var boxStatics = map[uintptr]bool{}

func isBoxStatic(h uintptr) bool { return boxStatics[h] }

func drawButton(d *DRAWITEMSTRUCT) {
	b := buttons[d.HwndItem]
	if b == nil {
		return
	}
	p := painter{d.HDC}
	r := d.RcItem
	fillBehind(p, d.HwndItem, r)
	pressed := d.ItemState&ODS_SELECTED != 0
	fill, border, txt := cPanel2, cPanel2, cText
	switch b.style {
	case "primary":
		fill, border, txt = cAcc, cAcc, cOnAcc
	case "muted": // a primary button with nothing to do yet (e.g. Save with no changes)
		fill, border, txt = cPanel2, cPanel2, cDim
	case "danger":
		txt = cDanger
	case "toggle":
		if b.on {
			fill, border, txt = cAcc2, cAcc2, cOnAcc2
		}
	case "nav":
		fill, border, txt = cPanel, cPanel, cSteel
		if b.on {
			fill, border, txt = cPanel2, cPanel2, cText
		}
	case "swatch": // a round color dot; ringed when chosen
		cx, cy := (r.Left+r.Right)/2, (r.Top+r.Bottom)/2
		rad := (r.Right - r.Left) / 2
		if b.text == "" && r.Right-r.Left <= r.Bottom-r.Top+S(4) {
			if b.on {
				p.ring(RECT{cx - rad, cy - rad, cx + rad, cy + rad}, 2*rad, cText, int(S(2)))
				p.dot(cx, cy, rad-S(4), b.color)
			} else {
				p.dot(cx, cy, rad-S(2), b.color)
				if contrast(b.color, parentBG(d.HwndItem)) < 1.3 {
					p.dot(cx, cy, rad-S(2), cLine)
					p.dot(cx, cy, rad-S(3), b.color)
				}
			}
			return
		}
		fill = b.color
		border = cLine
		if b.on {
			border = cText
		}
	case "step": // one line of the setup checklist: a round mark, then the words
		if b.icon == "now" {
			p.round(r, S(fieldRad), cPanel2, cPanel2, 0)
		}
		m := RECT{r.Left + S(10), (r.Top+r.Bottom)/2 - S(10), r.Left + S(30), (r.Top+r.Bottom)/2 + S(10)}
		tc, f := cSteel, app.fBody
		switch b.icon {
		case "done":
			p.round(m, S(20), cAcc, cAcc, 0)
			p.glyph("✓", m, int(S(16)), cOnAcc)
		case "now":
			p.ring(m, S(20), cAccInk, int(S(2)))
			p.dot((m.Left+m.Right)/2, (m.Top+m.Bottom)/2, S(5), cAccInk)
			tc, f = cText, app.fTitle
		default:
			p.ring(m, S(20), cDim, int(S(2)))
		}
		p.text(b.text, RECT{r.Left + S(42), r.Top, r.Right, r.Bottom}, f, tc, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
		return
	case "swatchadd":
		cx, cy := (r.Left+r.Right)/2, (r.Top+r.Bottom)/2
		p.dot(cx, cy, (r.Right-r.Left)/2-S(2), cPanel2)
		p.glyph("+", r, int(S(16)), cText)
		return
	case "switch": // a setting: its name, then an on/off switch on the right
		p.text(b.text, RECT{r.Left, r.Top, r.Right - S(56), r.Bottom}, app.fBody, cText, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
		sw := RECT{r.Right - S(44), (r.Top+r.Bottom)/2 - S(11), r.Right - S(2), (r.Top+r.Bottom)/2 + S(11)}
		if b.on {
			p.round(sw, S(22), cAcc, cAcc, 0)
			p.dot(sw.Right-S(11), (sw.Top+sw.Bottom)/2, S(7), cOnAcc)
		} else {
			p.round(sw, S(22), mix(cPanel2, cText, 0.10), 0, 0)
			p.dot(sw.Left+S(11), (sw.Top+sw.Bottom)/2, S(7), cSteel)
		}
		return
	case "seg": // a section tab inside a Settings tab
		if b.on {
			p.round(r, r.Bottom-r.Top, cPanel2, cPanel2, 0)
			p.text(b.text, r, app.fBody, cText, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
		} else {
			p.text(b.text, r, app.fBody, cSteel, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
		}
		return
	case "wallprev": // Settings → Appearance → Wallpaper preview
		drawWallPreview(p, r)
		return
	case "scrprev": // Settings → Deck → Screen colors
		drawScreenPreview(p, r)
		return
	case "quiet": // a ghost button with nothing to do right now
		p.text(b.text, r, app.fBody, cDim, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
		return
	case "preview": // icon preview: drawn from previewImages, no button chrome
		p.fill(r, parentBG(d.HwndItem))
		if img := previewImages[d.HwndItem]; img != nil {
			drawRGBA(d.HDC, img, int(r.Left+(r.Right-r.Left-int32(img.Bounds().Dx()))/2), int(r.Top+(r.Bottom-r.Top-int32(img.Bounds().Dy()))/2))
		}
		return
	case "chip": // theme preset: shows its two accent colors
		if b.on {
			border = cAccInk
		}
	case "mode": // appearance mode card: a small picture of the mode
		p.round(r, S(32), cPanel2, cPanel2, 0)
		if b.on {
			p.round(r, S(32), cPanel2, cAccInk, int(S(2)))
		}
		th := RECT{r.Left + S(8), r.Top + S(8), r.Right - S(8), r.Bottom - S(30)}
		p.round(th, S(20), b.color, b.color, 0)
		p.round(RECT{th.Left + S(8), th.Top + S(8), th.Left + (th.Right-th.Left)*6/10, th.Top + S(15)}, S(7), b.color2, b.color2, 0)
		p.round(RECT{th.Left + S(8), th.Bottom - S(26), th.Left + S(28), th.Bottom - S(6)}, S(12), b.color3, b.color3, 0)
		tc := cSteel
		if b.on {
			tc = cText
		}
		p.text(b.text, RECT{r.Left, r.Bottom - S(28), r.Right, r.Bottom - S(4)}, app.fSmall, tc, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
		return
	case "ghost": // text-only button (menus, quiet actions)
		if pressed {
			p.round(r, r.Bottom-r.Top, cPanel2, cPanel2, 0)
		}
		p.label(b.text, r, app.fBody, cSteel)
		return
	case "icon": // key icon picker cell
		p.round(r, S(28), cInput, cInput, 0)
		if b.on {
			p.round(r, S(28), cInput, cAccInk, int(S(2)))
		}
		if ic, ok := FindKeyIcon(b.icon); ok {
			sz := int(S(20))
			drawKeyIcon(p, ic, int((r.Left+r.Right)/2)-sz/2, int((r.Top+r.Bottom)/2)-sz/2, sz, cText)
		} else {
			p.text(b.text, r, app.fSmall, cSteel, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
		}
		return
	}
	if pressed {
		fill = mix(fill, cText, 0.12)
		if border != cAccInk {
			border = fill
		}
	}
	// buttons are pills; long rows and tall ones get the same corners as text fields
	rad := r.Bottom - r.Top
	if rad > S(44) || r.Right-r.Left > S(260) {
		rad = S(fieldRad)
	}
	bw := 0
	if border != fill {
		bw = int(S(2))
	}
	p.round(r, rad, fill, border, bw)
	switch b.style {
	case "swatch":
		if b.text != "" {
			p.text(b.text, r, app.fBody, readableOn(b.color), DT_SINGLELINE|DT_VCENTER|DT_CENTER)
		}
	case "nav":
		if b.on {
			p.round(RECT{r.Left + S(9), r.Top + S(10), r.Left + S(12), r.Bottom - S(10)}, S(3), cAccInk, cAccInk, 0)
		}
		p.text(b.text, RECT{r.Left + S(20), r.Top, r.Right, r.Bottom}, app.fBody, txt, DT_SINGLELINE|DT_VCENTER)
	case "chip":
		p.dot(r.Left+S(18), (r.Top+r.Bottom)/2, S(7), b.color)
		p.dot(r.Left+S(34), (r.Top+r.Bottom)/2, S(7), b.color2)
		p.text(b.text, RECT{r.Left + S(48), r.Top, r.Right - S(6), r.Bottom}, app.fSmall, txt, DT_SINGLELINE|DT_VCENTER)
	default:
		f := app.fBody
		if b.style == "primary" || b.style == "muted" {
			f = app.fTitle
		}
		p.label(b.text, RECT{r.Left + S(6), r.Top, r.Right - S(6), r.Bottom}, f, txt)
	}
}

func parentBG(h uintptr) uintptr {
	if app.popup != nil {
		for _, c := range app.popup.ed.ctrls {
			if c == h {
				return cPanel
			}
		}
	}
	return cPanel
}

// ---------- Editor: builds child controls and routes their notifications ----------

type Editor struct {
	parent  uintptr
	x, y, w int
	ctrls   []uintptr
	ids     []uint16
	fields  []field
}

func (e *Editor) newID() uint16 { app.nextID++; return app.nextID }

func (e *Editor) create(class string, text string, style uintptr, exstyle uintptr, x, y, w, h int, handler func(uint16)) uintptr {
	id := e.newID()
	hw := call(pCreateWindowExW, exstyle, wptr(class), wptr(text), WS_CHILD|WS_VISIBLE|style,
		uintptr(S(x)), uintptr(S(y)), uintptr(S(w)), uintptr(S(h)), e.parent, uintptr(id), app.inst, 0)
	call(pSendMessageW, hw, WM_SETFONT, app.fBody, 1)
	e.ctrls = append(e.ctrls, hw)
	if handler != nil {
		app.handlers[id] = handler
		e.ids = append(e.ids, id)
	}
	return hw
}

func (e *Editor) destroy() {
	for _, h := range e.ctrls {
		delete(buttons, h)
		delete(previewImages, h)
		delete(boxStatics, h)
		delete(app.comboFill, h)
		call(pDestroyWindow, h)
	}
	for _, id := range e.ids {
		delete(app.handlers, id)
	}
	e.ctrls, e.ids, e.fields = nil, nil, nil
}

func (e *Editor) caption(t string) {
	h := e.create("STATIC", t, SS_LEFT, 0, e.x, e.y, e.w, 18, nil)
	call(pSendMessageW, h, WM_SETFONT, app.fCaption, 1)
	e.y += 21
}

func (e *Editor) note(t string, lines int) {
	h := e.create("STATIC", t, SS_LEFT, 0, e.x, e.y, e.w, 18*lines, nil)
	call(pSendMessageW, h, WM_SETFONT, app.fSmall, 1)
	e.y += 18*lines + 6
}

// noteAt is a one-line note at a spot of its own.
func (e *Editor) noteAt(t string, x, y, w int) {
	h := e.create("STATIC", t, SS_LEFT, 0, x, y, w, 32, nil)
	call(pSendMessageW, h, WM_SETFONT, app.fSmall, 1)
}

func (e *Editor) box(t string, h int) uintptr {
	hw := e.create("STATIC", t, SS_LEFT|0x200 /*SS_CENTERIMAGE*/ |0x1 /*SS_CENTER*/, 0, e.x+12, e.y+2, e.w-24, h-4, nil)
	e.addField(e.x, e.y, e.w, h, hw)
	boxStatics[hw] = true
	e.y += h + 8
	return hw
}

func (e *Editor) edit(text string, multiline bool, h int, extra uintptr, onChange func(string)) uintptr {
	st := uintptr(WS_TABSTOP | ES_AUTOHSCROLL)
	if multiline {
		st = WS_TABSTOP | ES_MULTILINE | ES_WANTRETURN | ES_AUTOVSCROLL | WS_VSCROLL
	}
	var hw uintptr
	ty, th := e.y+(h-20)/2, 20
	if multiline {
		ty, th = e.y+8, h-16
	}
	hw = e.create("EDIT", text, st|extra, 0, e.x+12, ty, e.w-24, th, func(code uint16) {
		if code == 0x0100 || code == 0x0200 { // focus moved: light up the box
			e.fieldFocus(hw)
		}
		if code == EN_CHANGE && onChange != nil {
			onChange(getText(hw))
		}
	})
	call(pSendMessageW, hw, 0x00D3 /*EM_SETMARGINS*/, 3, 0) // the box around it has its own margin
	e.addField(e.x, e.y, e.w, h, hw)
	if multiline {
		themeControl(hw, "DarkMode_Explorer")
	}
	e.y += h + 10
	return hw
}

func (e *Editor) editAt(text string, x, y, w, h int, extra uintptr, onChange func(string)) uintptr {
	var hw uintptr
	hw = e.create("EDIT", text, WS_TABSTOP|ES_AUTOHSCROLL|extra, 0, x+12, y+(h-20)/2, w-24, 20, func(code uint16) {
		if code == 0x0100 || code == 0x0200 {
			e.fieldFocus(hw)
		}
		if code == EN_CHANGE && onChange != nil {
			onChange(getText(hw))
		}
	})
	call(pSendMessageW, hw, 0x00D3 /*EM_SETMARGINS*/, 3, 0) // the box around it has its own margin
	e.addField(x, y, w, h, hw)
	return hw
}

func (e *Editor) comboAt(x, y, w int, items []string, sel int, editable bool, onChange func(int, string)) uintptr {
	st := uintptr(WS_TABSTOP | WS_VSCROLL | CBS_DROPDOWNLIST)
	if editable {
		st = WS_TABSTOP | WS_VSCROLL | CBS_DROPDOWN | CBS_AUTOHSCROLL
	}
	var hw uintptr
	hw = e.create("COMBOBOX", "", st, 0, x, y, w, 320, func(code uint16) {
		if onChange == nil {
			return
		}
		if code == CBN_SELCHANGE {
			i := int(int32(call(pSendMessageW, hw, CB_GETCURSEL, 0, 0)))
			t := ""
			if i >= 0 {
				t = comboText(hw, i)
			}
			app.later(func() { onChange(i, t) })
		} else if code == CBN_EDITCHANGE {
			onChange(-1, getText(hw))
		}
	})
	themeControl(hw, "DarkMode_CFD")
	roundCombo(hw, editable)
	call(pSendMessageW, hw, CB_SETMINVISIBLE, 12, 0)
	for _, it := range items {
		call(pSendMessageW, hw, CB_ADDSTRING, 0, wptr(it))
	}
	if sel >= 0 && sel < len(items) {
		call(pSendMessageW, hw, CB_SETCURSEL, uintptr(sel), 0)
	}
	return hw
}

func (e *Editor) combo(items []string, sel int, editable bool, onChange func(int, string)) uintptr {
	h := e.comboAt(e.x, e.y, e.w, items, sel, editable, onChange)
	e.y += 40
	return h
}

func (e *Editor) buttonAt(text string, x, y, w, h int, style string, onClick func()) uintptr {
	hw := e.create("BUTTON", text, WS_TABSTOP|BS_OWNERDRAW, 0, x, y, w, h, func(code uint16) {
		if code == BN_CLICKED && onClick != nil {
			app.later(onClick) // handlers often rebuild the controls, so run after this click is done
		}
	})
	buttons[hw] = &btnInfo{text: text, style: style}
	return hw
}

func (e *Editor) toggleAt(text string, x, y, w int, on bool, onChange func(bool)) uintptr {
	var hw uintptr
	style := "toggle"
	if w >= 160 {
		style = "switch"
	}
	hw = e.buttonAt(text, x, y, w, 30, style, func() {
		b := buttons[hw]
		b.on = !b.on
		call(pInvalidateRect, hw, 0, 1)
		onChange(b.on)
	})
	buttons[hw].on = on
	return hw
}

func (e *Editor) listbox(items []string, h int, onDbl func(int)) uintptr {
	var hw uintptr
	hw = e.create("LISTBOX", "", WS_TABSTOP|WS_VSCROLL|LBS_NOTIFY|LBS_NOINTEGRALHEIGHT, WS_EX_CLIENTEDGE, e.x, e.y, e.w, h, func(code uint16) {
		if code == LBN_DBLCLK && onDbl != nil {
			i := int(int32(call(pSendMessageW, hw, LB_GETCURSEL, 0, 0)))
			app.later(func() { onDbl(i) })
		}
	})
	themeControl(hw, "DarkMode_Explorer")
	for _, it := range items {
		call(pSendMessageW, hw, LB_ADDSTRING, 0, wptr(it))
	}
	e.y += h + 8
	return hw
}

func indexOf(list []string, v string) int {
	for i, s := range list {
		if s == v {
			return i
		}
	}
	return -1
}

// fill an editable combo later (OBS lists arrive from a worker goroutine)
func asyncFillCombo(h uintptr, current string, fetch func() []string) {
	go func() {
		items := fetch()
		if len(items) == 0 {
			return
		}
		app.uiMu.Lock()
		app.comboFill[h] = append([]string{current}, items...)
		app.uiMu.Unlock()
		call(pPostMessageW, app.hwnd, WM_FILLCOMBO, h, 0)
	}()
}

func fillPendingCombo(h uintptr) {
	app.uiMu.Lock()
	v, ok := app.comboFill[h]
	delete(app.comboFill, h)
	app.uiMu.Unlock()
	if !ok || len(v) == 0 || call(pIsWindowVisible, h) == 0 {
		return
	}
	cur := v[0]
	call(pSendMessageW, h, CB_RESETCONTENT, 0, 0)
	for _, it := range v[1:] {
		call(pSendMessageW, h, CB_ADDSTRING, 0, wptr(it))
	}
	if i := indexOf(v[1:], cur); i >= 0 {
		call(pSendMessageW, h, CB_SETCURSEL, uintptr(i), 0)
	} else {
		setText(h, cur)
	}
}

// ---------- the key editor (right side) ----------

var clipboardKey *Key

func (a *App) rebuildEditor() {
	if a.editor != nil {
		a.editor.destroy()
	}
	// bind the editor to the selected key, unless an unsaved draft is still open
	if !a.dirty || a.draft == nil || a.edP >= len(a.cfg.Profiles) || a.edPg >= len(a.cfg.Profiles[a.edP].Pages) {
		a.dirty = false
		a.edP, a.edPg, a.edK = a.cfg.ActiveProfile, a.page, a.sel
		src := a.cfg.Profiles[a.edP].Pages[a.edPg].Keys[a.edK]
		a.draft = src.Clone()
	}
	ed := &Editor{parent: a.hwnd, x: 752, y: 140, w: 392}
	a.editor = ed
	if a.view == viewRemap {
		a.buildRemapControls(ed)
		call(pInvalidateRect, a.hwnd, 0, 0)
		return
	}
	k := a.draft
	changed := func() {
		if !a.dirty {
			a.dirty = true
			a.updateSaveButtons()
		}
		call(pInvalidateRect, a.hwnd, 0, 0)
	}

	ed.caption("Name")
	lbl := ed.edit(k.Label, false, 34, 0x0008 /*ES_UPPERCASE*/, func(s string) {
		if len([]rune(s)) > 10 {
			s = string([]rune(s)[:10])
		}
		if strings.ToUpper(s) != k.Label {
			k.Label = strings.ToUpper(s)
			changed()
		}
	})
	call(pSendMessageW, lbl, EM_SETLIMITTEXT, 10, 0)

	ed.caption("Icon and color")
	ib := ed.buttonAt("None", ed.x, ed.y, 44, 44, "icon", func() { pickKeyIcon(k, changed) })
	buttons[ib].icon = k.Icon
	cols := append([]string{}, Palette...)
	for _, c := range a.cfg.Settings.CustomColors {
		if indexOf(cols, c) < 0 {
			cols = append(cols, c)
		}
	}
	if indexOf(cols, strings.ToLower(k.Color)) < 0 && k.Color != "" {
		cols = append(cols, strings.ToLower(k.Color))
	}
	// all 24 built-in colors, every saved custom color (up to 8) and the key's own color
	if len(cols) > 33 {
		cols = cols[:33]
	}
	const perRow, pitch = 9, 34
	sx := ed.x + 60
	n := 0
	for _, c := range cols {
		c := c
		h := ed.buttonAt("", sx+(n%perRow)*pitch, ed.y+(n/perRow)*pitch, 28, 28, "swatch", func() {
			k.Color = c
			changed()
			a.rebuildEditor()
		})
		buttons[h].color = hexColor(c)
		buttons[h].on = strings.EqualFold(k.Color, c)
		n++
	}
	ed.buttonAt("+", sx+(n%perRow)*pitch, ed.y+(n/perRow)*pitch, 28, 28, "swatchadd", func() {
		c := pickColor(a.hwnd, k.Color)
		if c == "" {
			return
		}
		cc := a.cfg.Settings.CustomColors
		if indexOf(cc, c) < 0 {
			a.cfg.Settings.CustomColors = append(cc, c)
			a.cfg.Normalize()
			a.save()
		}
		k.Color = c
		changed()
		a.rebuildEditor()
	})
	n++
	rows := (n + perRow - 1) / perRow
	ed.y += maxInt(44, rows*pitch) + 10

	ed.caption("When pressed")
	ids, names := []string{}, []string{}
	for _, t := range ActionTypes {
		if t.ID == "delay" || (t.ID == "jarvis" && k.Action.Type != "jarvis" && jarvisExe() == "") || (t.ID == "kbd" && k.Action.Type != "kbd") { // remaps are made in the Remap tab
			continue
		}
		if strings.HasPrefix(t.ID, "obs_") && !a.cfg.Settings.OBSEnabled && t.ID != k.Action.Type {
			continue // direct OBS control is an opt-in setting
		}
		if strings.HasPrefix(t.ID, "twitch_") && a.cfg.Settings.TwitchClientID == "" && t.ID != k.Action.Type {
			continue // Twitch (beta) shows up once a Client ID is set
		}
		ids, names = append(ids, t.ID), append(names, t.Name)
	}
	ed.combo(names, indexOf(ids, k.Action.Type), false, func(i int, _ string) {
		if i >= 0 && ids[i] != k.Action.Type {
			k.Action = NewAction(ids[i])
			changed()
			a.rebuildEditor()
		}
	})
	actionFields(ed, k.Action, changed, func() { a.rebuildEditor() }, true)

	// hold and double-tap (Voltage firmware): one compact row, also on the key's right-click menu
	if ed.y+36 <= 690 && k.Action.Type != "kbd" && k.Action.Type != "midi" {
		ed.y += 4
		gestureButton(ed, "Hold", ed.x, 192, k, GestureHold, changed, func() { a.rebuildEditor() })
		gestureButton(ed, "Double tap", ed.x+200, 192, k, GestureDouble, changed, func() { a.rebuildEditor() })
		ed.y += 38
	}

	// footer: Save, Discard, Undo, Test (copy, paste, swap and clear are on the key's right-click menu)
	a.saveBtn = ed.buttonAt("Save", 752, 700, 112, 40, "primary", func() {
		if a.dirty {
			a.saveDraft()
			a.toast(fmt.Sprintf("Saved K%d.", a.edK+1), false)
		}
	})
	a.discardBtn = ed.buttonAt("Discard", 868, 700, 84, 40, "ghost", func() {
		if a.dirty {
			a.dirty = false
			a.rebuildEditor()
			a.toast("Changes discarded.", false)
		}
	})
	a.undoBtn = ed.buttonAt("Undo", 996, 700, 72, 40, "ghost", func() { a.confirmLeave(a.undoLast) })
	ed.buttonAt("Test", 1072, 700, 72, 40, "ghost", func() {
		act := k.Action.Clone()
		where := fmt.Sprintf("test/%d/%d/%d", a.edP, a.edPg, a.edK)
		a.toast("Running this key in 3 seconds — click into the app you want to test it in.", false)
		go func() {
			sleepMs(3000)
			a.jobs <- func() {
				if err := run(act, where, 0); err != nil {
					a.toast("Test: "+err.Error(), true)
				}
			}
		}()
	})
	a.updateSaveButtons()
	call(pInvalidateRect, a.hwnd, 0, 0)
}

func actionFields(ed *Editor, a *Action, changed func(), rebuild func(), topLevel bool) {
	obsNote := func() {
		if !app.cfg.Settings.OBSEnabled {
			ed.note("Direct OBS control is off. Turn it on under the gear → OBS, or use an OBS hotkey instead.", 2)
		} else if !app.obs.Connected() {
			ed.note("OBS isn't connected right now. Open OBS, or type the names in.", 2)
		}
	}
	switch a.Type {
	case "none":
		ed.note("This key does nothing yet. Pick an action above.", 1)

	case "kbd":
		ed.caption("Acts like this key")
		ed.box(orDefault2(RemapText(a), "None yet"), 40)
		ed.buttonAt("Change it in Remap", ed.x, ed.y, 180, 32, "primary", func() { app.setView(viewRemap) })
		ed.y += 46
		ed.note("It stays down for as long as you hold it, like a real keyboard. Hold and double-tap actions don't run on this kind of key.", 2)

	case "hotkey":
		ed.caption("Key combo")
		disp := ed.box(orDefault2(PrettyKeys(a.Keys), "None yet"), 40)
		var rec uintptr
		rec = ed.buttonAt("Record", ed.x, ed.y, 110, 30, "primary", func() {
			setText(disp, "Press the combo now…  (Esc cancels)")
			buttons[rec].text = "Listening…"
			call(pInvalidateRect, rec, 0, 1)
			startRecording(func(keys []string) {
				if keys != nil {
					a.Keys = keys
					changed()
				}
				rebuild()
			})
		})
		ed.buttonAt("Clear", ed.x+118, ed.y, 74, 30, "normal", func() { a.Keys = nil; changed(); rebuild() })
		ed.y += 42
		ed.caption("Or build it")
		for i, m := range Modifiers {
			m := m
			has := indexOf(a.Keys, m) >= 0
			ed.toggleAt(PrettyKeys([]string{m}), ed.x+i*68, ed.y, 62, has, func(on bool) {
				keys := []string{}
				for _, mm := range Modifiers {
					if (mm == m && on) || (mm != m && indexOf(a.Keys, mm) >= 0) {
						keys = append(keys, mm)
					}
				}
				for _, k := range a.Keys {
					if indexOf(Modifiers, k) < 0 {
						keys = append(keys, k)
					}
				}
				a.Keys = keys
				setText(disp, orDefault2(PrettyKeys(a.Keys), "None yet"))
				changed()
			})
		}
		main := ""
		for _, k := range a.Keys {
			if indexOf(Modifiers, k) < 0 {
				main = k
			}
		}
		items := append([]string{"Pick a key"}, KeyNames...)
		ed.comboAt(ed.x+280, ed.y, ed.w-280, items, maxInt(0, indexOf(items, main)), false, func(i int, t string) {
			keys := []string{}
			for _, k := range a.Keys {
				if indexOf(Modifiers, k) >= 0 {
					keys = append(keys, k)
				}
			}
			if i > 0 {
				keys = append(keys, t)
			}
			a.Keys = keys
			setText(disp, orDefault2(PrettyKeys(a.Keys), "None yet"))
			changed()
		})
		ed.y += 44
		ed.note("Tip: for OBS or other apps' hotkeys, combos with F13–F24 never clash with games or your keyboard.", 2)

	case "text":
		ed.caption("Text to type")
		ed.edit(a.Text, true, 96, 0, func(s string) { a.Text = strings.ReplaceAll(s, "\r\n", "\n"); changed() })
		ed.toggleAt("Press Enter after typing", ed.x, ed.y, 220, a.Enter, func(on bool) { a.Enter = on; changed() })
		ed.y += 42
		ed.note("Types into whatever window is in front, like Discord or a game's chat box. Emoji work too.", 2)

	case "midi":
		ed.caption("What it sends")
		names, sel := []string{}, 0
		for i, m := range MidiModes {
			names = append(names, m.Name)
			if m.ID == a.Mode {
				sel = i
			}
		}
		ed.combo(names, sel, false, func(i int, _ string) {
			if i >= 0 && MidiModes[i].ID != a.Mode {
				wasNote := a.Mode == "note"
				a.Mode = MidiModes[i].ID
				if wasNote {
					a.Num = 20 // free for any use in the MIDI standard
				} else if a.Mode == "note" {
					a.Num = 60
				}
				changed()
				rebuild()
			}
		})
		note := a.Mode != "cc" && a.Mode != "cctoggle"
		nums := []string{}
		for n := 0; n < 128; n++ {
			if note {
				nums = append(nums, fmt.Sprintf("%s  (%d)", NoteName(n), n))
			} else {
				nums = append(nums, strconv.Itoa(n))
			}
		}
		pick := func(x, w int, items []string, sel int, set func(i int)) {
			ed.comboAt(x, ed.y, w, items, sel, false, func(i int, _ string) {
				if i >= 0 {
					set(i)
					changed()
				}
			})
		}
		if note {
			ed.caption("Note, channel and strength")
		} else {
			ed.caption("Control number and channel")
		}
		pick(ed.x, 130, nums, clampInt(a.Num, 0, 127), func(i int) { a.Num = i })
		chans := []string{}
		for c := 1; c <= 16; c++ {
			chans = append(chans, fmt.Sprintf("Channel %d", c))
		}
		pick(ed.x+138, 120, chans, clampInt(a.Chan, 1, 16)-1, func(i int) { a.Chan = i + 1 })
		if note {
			vels := []int{127, 110, 100, 85, 70, 55, 40}
			vn := []string{"Hardest", "Hard", "Normal", "Medium", "Soft", "Softer", "Softest"}
			vs := 2
			for i, v := range vels {
				if v == a.Vel {
					vs = i
				}
			}
			pick(ed.x+266, ed.w-266, vn, vs, func(i int) { a.Vel = vels[i] })
		}
		ed.y += 44
		if note {
			ed.note("Notes use FL Studio's names, so C5 is middle C. Some other apps call the same note C3 or C4.", 2)
		} else {
			ed.note("In FL Studio: right-click a knob or switch, choose Link to controller, then press this key.", 2)
		}
		ed.note("The deck shows up in music apps as \"Voltage Deck\". Hold and double-tap actions don't run on this kind of key.", 2)
		if err := midiReady(); err != nil {
			ed.note(err.Error()+".", 2)
		}

	case "media":
		ed.caption("Media key")
		names := []string{}
		sel := 0
		for i, m := range MediaCodes {
			names = append(names, m.Name)
			if m.ID == a.Code {
				sel = i
			}
		}
		ed.combo(names, sel, false, func(i int, _ string) {
			if i >= 0 {
				a.Code = MediaCodes[i].ID
				changed()
			}
		})
		ed.note("Volume, or whatever is playing. Previous and next need a playlist.", 1)

	case "launch":
		ed.caption("App, shortcut or file")
		var pe uintptr
		pe = ed.editAt(a.Path, ed.x, ed.y, ed.w-100, 30, 0, func(s string) { a.Path = s; changed() })
		ed.buttonAt("Browse…", ed.x+ed.w-92, ed.y, 92, 30, "normal", func() {
			if f := fileDialog(ed.parent, false, "Choose an app or file", "Programs and shortcuts|*.exe;*.lnk;*.bat;*.cmd;*.url|All files|*.*", "", ""); f != "" {
				a.Path = f
				setText(pe, f)
				changed()
			}
		})
		ed.y += 42
		ed.caption("Extra options (optional)")
		ed.edit(a.Args, false, 30, 0, func(s string) { a.Args = s; changed() })
		ed.note("Tip: desktop shortcuts work too, such as your Steam games.", 1)

	case "website":
		ed.caption("Website address")
		ed.edit(a.URL, false, 30, 0, func(s string) { a.URL = s; changed() })
		ed.note("Opens in your default browser. Example: dashboard.twitch.tv", 1)

	case "sound":
		ed.caption("Sound file (MP3 or WAV)")
		var pe uintptr
		pe = ed.editAt(a.Path, ed.x, ed.y, ed.w-100, 30, 0, func(s string) { a.Path = s; changed() })
		ed.buttonAt("Browse…", ed.x+ed.w-92, ed.y, 92, 30, "normal", func() {
			if f := fileDialog(ed.parent, false, "Choose a sound", "Audio (*.mp3;*.wav)|*.mp3;*.wav|Other audio|*.wma;*.m4a|All files|*.*", "", ""); f != "" {
				a.Path = f
				setText(pe, f)
				changed()
			}
		})
		ed.y += 42
		ed.caption("Volume")
		vols := []string{}
		for v := 10; v <= 100; v += 10 {
			vols = append(vols, fmt.Sprintf("%d%%", v))
		}
		ed.comboAt(ed.x, ed.y, 120, vols, maxInt(0, a.Volume/10-1), false, func(i int, _ string) {
			if i >= 0 {
				a.Volume = (i + 1) * 10
				changed()
			}
		})
		ed.buttonAt("Preview", ed.x+130, ed.y, 110, 30, "normal", func() {
			c := a.Clone()
			c.Restart = false
			go func() {
				if err := runSound(c, "preview"); err != nil {
					app.later(func() { app.toast(err.Error(), true) })
				}
			}()
		})
		ed.buttonAt("Stop", ed.x+248, ed.y, 80, 30, "normal", func() { go stopEverySound() })
		ed.y += 44
		ed.caption("Play on")
		outs := append([]string{"Same as Settings (" + orDefault2(app.cfg.Settings.SoundOutput, "Windows default") + ")"}, SoundOutputs()...)
		sel := 0
		if a.Device != "" {
			if i := indexOf(outs, a.Device); i > 0 {
				sel = i
			} else {
				outs = append(outs, a.Device+" (not connected)")
				sel = len(outs) - 1
			}
		}
		ed.combo(outs, sel, false, func(i int, t string) {
			switch {
			case i <= 0:
				a.Device = ""
			case strings.HasSuffix(t, " (not connected)"):
			default:
				a.Device = t
			}
			changed()
		})
		ed.toggleAt("Press again to stop it", ed.x, ed.y, 300, a.Restart, func(on bool) { a.Restart = on; changed() })
		ed.y += 40
		ed.note("WAV and MP3 can go to any output, such as a virtual cable only your stream hears. Other formats play on the Windows default.", 2)

	case "sound_stop":
		ed.note("Stops every sound the deck is playing.", 1)

	case "jarvis":
		ed.caption("What he should do")
		names, sel := []string{}, 0
		for i, m := range JarvisModes {
			names = append(names, m.Name)
			if m.ID == a.Mode {
				sel = i
			}
		}
		ed.combo(names, sel, false, func(i int, _ string) {
			if i >= 0 && JarvisModes[i].ID != a.Mode {
				a.Mode = JarvisModes[i].ID
				changed()
				rebuild()
			}
		})
		if a.Mode == "ask" {
			ed.caption("What to say to him")
			ed.edit(a.Text, false, 30, 0, func(s string) { a.Text = truncRunes(s, jarvisAskMax); changed() })
		}
		ed.note(JarvisModes[sel].Note, 2)
		if jarvisExe() == "" {
			ed.note("Jarvis isn't installed on this PC, so this key won't do anything.", 2)
		}

	case "obs_scene":
		ed.caption("Scene")
		h := ed.combo([]string{a.Scene}, 0, true, func(_ int, t string) { a.Scene = t; changed() })
		asyncFillCombo(h, a.Scene, app.obs.Scenes)
		obsNote()

	case "obs_mute":
		ed.caption("Audio source")
		h := ed.combo([]string{a.Input}, 0, true, func(_ int, t string) { a.Input = t; changed() })
		asyncFillCombo(h, a.Input, app.obs.Inputs)
		modeCombo(ed, a, []string{"toggle", "mute", "unmute"}, []string{"Toggle mute", "Mute", "Unmute"}, changed)
		ed.note("Your mic is \"Mic/Aux\" and game sound is \"Desktop Audio\" in your OBS setup.", 1)
		obsNote()

	case "obs_stream":
		modeCombo(ed, a, []string{"toggle", "start", "stop"}, []string{"Toggle (go live / end)", "Go live", "End stream"}, changed)
		ed.note("OBS still asks you to confirm, as set up earlier.", 1)
		obsNote()

	case "obs_record":
		modeCombo(ed, a, []string{"toggle", "start", "stop", "pause"}, []string{"Toggle recording", "Start recording", "Stop recording", "Pause / resume"}, changed)
		obsNote()

	case "twitch_clip":
		ed.note("Clips the last 30 seconds or so of your live stream. Twitch makes the clip in the background.", 2)
		twitchNote(ed)

	case "twitch_marker":
		ed.caption("Marker note (optional)")
		ed.edit(a.Text, false, 30, 0, func(s string) { a.Text = truncRunes(s, TwitchMarkMax); changed() })
		ed.note("Adds a marker to your live stream so you can find the moment later in the highlighter.", 2)
		twitchNote(ed)

	case "twitch_ad":
		ed.caption("Ad length")
		lens := []int{30, 60, 90, 120, 150, 180}
		names := []string{}
		sel := 1
		for i, l := range lens {
			names = append(names, fmt.Sprintf("%d seconds", l))
			if l == AdLength(a.Secs) {
				sel = i
			}
		}
		ed.combo(names, sel, false, func(i int, _ string) {
			if i >= 0 {
				a.Secs = lens[i]
				changed()
			}
		})
		ed.note("Needs Affiliate or Partner and a live stream. Twitch may make it shorter if your channel's limit is lower.", 2)
		twitchNote(ed)

	case "twitch_chat":
		ed.caption("Message")
		ed.edit(a.Text, false, 30, 0, func(s string) { a.Text = truncRunes(strings.ReplaceAll(s, "\r\n", " "), TwitchChatMax); changed() })
		ed.note("Posted in your own chat, as you. Up to 500 characters.", 1)
		twitchNote(ed)

	case "obs_replay":
		ed.note("Saves the last few minutes as a clip. Turn on Replay Buffer in OBS (Settings → Output) and start it first.", 2)
		obsNote()

	case "obs_source":
		ed.caption("Scene")
		var srcCombo uintptr
		sc := ed.combo([]string{a.Scene}, 0, true, func(_ int, t string) {
			a.Scene = t
			changed()
			if srcCombo != 0 {
				scene := t
				asyncFillCombo(srcCombo, a.Source, func() []string { return app.obs.SceneSources(scene) })
			}
		})
		asyncFillCombo(sc, a.Scene, app.obs.Scenes)
		ed.caption("Source, such as Chat or Alerts")
		srcCombo = ed.combo([]string{a.Source}, 0, true, func(_ int, t string) { a.Source = t; changed() })
		if a.Scene != "" {
			scene := a.Scene
			asyncFillCombo(srcCombo, a.Source, func() []string { return app.obs.SceneSources(scene) })
		}
		modeCombo(ed, a, []string{"toggle", "show", "hide"}, []string{"Toggle", "Show", "Hide"}, changed)
		obsNote()

	case "multi":
		ed.caption("Steps (run top to bottom)")
		lines := []string{}
		for i, s := range a.Steps {
			if i == 6 {
				lines = append(lines, fmt.Sprintf("…and %d more", len(a.Steps)-6))
				break
			}
			if s.Type == "delay" {
				lines = append(lines, fmt.Sprintf("%d.  %s", i+1, waitLabel(s.Ms)))
			} else {
				lines = append(lines, fmt.Sprintf("%d.  %s — %s", i+1, ActionTypeName(s.Type), Summary(s)))
			}
		}
		if len(lines) == 0 {
			lines = append(lines, "No steps yet.")
		}
		bh := 20*len(lines) + 30
		lb := ed.create("STATIC", strings.Join(lines, "\r\n"), SS_LEFT, 0, ed.x+14, ed.y+14, ed.w-28, bh-28, nil)
		ed.addField(ed.x, ed.y, ed.w, bh, lb)
		boxStatics[lb] = true
		call(pSendMessageW, lb, WM_SETFONT, app.fSmall, 1)
		ed.y += bh + 8
		ed.buttonAt("Edit steps…", ed.x, ed.y, 140, 32, "primary", func() {
			openStepBuilder(a.Steps, func(st []*Action) { a.Steps = st; changed(); app.later(rebuild) })
		})
		ed.y += 44
		ed.note("Example: switch to the BRB scene, wait 0.5 s, mute the mic, post \"brb!\" in chat.", 2)

	case "toggle":
		if a.A == nil {
			a.A = &Action{Type: "none"}
		}
		if a.B == nil {
			a.B = &Action{Type: "none"}
		}
		ed.caption("First press")
		ed.box(ActionTypeName(a.A.Type)+" — "+Summary(a.A), 34)
		ed.buttonAt("Edit first press…", ed.x, ed.y-2, 160, 30, "normal", func() {
			c := a.A.Clone()
			stepPopup("First press", c, func() { a.A = c; changed(); rebuild() })
		})
		ed.y += 40
		ed.caption("Second press")
		ed.box(ActionTypeName(a.B.Type)+" — "+Summary(a.B), 34)
		ed.buttonAt("Edit second press…", ed.x, ed.y-2, 160, 30, "normal", func() {
			c := a.B.Clone()
			stepPopup("Second press", c, func() { a.B = c; changed(); rebuild() })
		})
		ed.y += 40
		ed.note("Switches between the two on every press. Good for mute and unmute, or start and stop.", 1)

	case "page":
		ed.caption("Go to")
		ids, names := []string{"next", "prev"}, []string{"Next page", "Previous page"}
		for i, p := range app.prof().Pages {
			ids, names = append(ids, strconv.Itoa(i+1)), append(names, fmt.Sprintf("Page %d — %s", i+1, p.Name))
		}
		ed.combo(names, maxInt(0, indexOf(ids, a.To)), false, func(i int, _ string) {
			if i >= 0 {
				a.To = ids[i]
				changed()
			}
		})
		ed.note("Add a page with the + next to your pages.", 1)

	case "profile":
		ed.caption("Switch to profile")
		names := []string{}
		for _, p := range app.cfg.Profiles {
			names = append(names, p.Name)
		}
		ed.combo(names, maxInt(0, indexOf(names, a.To)), false, func(_ int, t string) { a.To = t; changed() })
		if a.To == "" && len(names) > 0 {
			a.To = names[0]
		}

	case "delay":
		ed.caption("Wait (milliseconds)")
		ed.edit(strconv.Itoa(a.Ms), false, 30, ES_NUMBER, func(s string) {
			v, _ := strconv.Atoi(s)
			a.Ms = v
			changed()
		})
		ed.note("1000 ms = 1 second.", 1)
	}
}

func modeCombo(ed *Editor, a *Action, ids, names []string, changed func()) {
	ed.caption("Do")
	if a.Mode == "" {
		a.Mode = "toggle"
	}
	ed.combo(names, maxInt(0, indexOf(ids, a.Mode)), false, func(i int, _ string) {
		if i >= 0 {
			a.Mode = ids[i]
			changed()
		}
	})
}

func editStep(a *Action, i int, changed, rebuild func()) {
	if i < 0 || i >= len(a.Steps) {
		app.toast("Select a step first.", true)
		return
	}
	c := a.Steps[i].Clone()
	stepPopup(fmt.Sprintf("Step %d", i+1), c, func() { a.Steps[i] = c; changed(); rebuild() })
}

// ---------- popups ----------

func sleepMs(ms int) { time.Sleep(time.Duration(ms) * time.Millisecond) }

func (a *App) updateSaveButtons() {
	if b := buttons[a.saveBtn]; b != nil {
		if a.dirty {
			b.style, b.text = "primary", "Save"
		} else {
			b.style, b.text = "muted", "Saved"
		}
		call(pInvalidateRect, a.saveBtn, 0, 1)
	}
	if b := buttons[a.discardBtn]; b != nil {
		b.style = "ghost"
		if !a.dirty {
			b.style = "quiet"
		}
		call(pInvalidateRect, a.discardBtn, 0, 1)
	}
	if b := buttons[a.undoBtn]; b != nil {
		b.style = "ghost"
		if len(a.undo) == 0 {
			b.style = "quiet"
		}
		call(pInvalidateRect, a.undoBtn, 0, 1)
	}
	call(pInvalidateRect, a.hwnd, 0, 0)
}

// saveDraft writes the edited key back into the config (where it was opened from) and saves to disk.

func (a *App) saveDraft() {
	if a.draft == nil || a.edP >= len(a.cfg.Profiles) || a.edPg >= len(a.cfg.Profiles[a.edP].Pages) {
		a.dirty = false
		return
	}
	d := a.draft
	a.pushUndo(fmt.Sprintf("your change to K%d", a.edK+1), a.edP, a.edPg)
	a.cfg.Profiles[a.edP].Pages[a.edPg].Keys[a.edK] = d.Clone()
	a.save()
	a.dirty = false
	a.updateSaveButtons()
	call(pInvalidateRect, a.hwnd, 0, 0)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// themeControl gives a native control the dark or light Windows look to match the app.
func themeControl(hw uintptr, dark string) {
	if themeIsLight {
		call(pSetWindowTheme, hw, wptr("Explorer"), 0)
	} else {
		call(pSetWindowTheme, hw, wptr(dark), 0)
	}
}

// gestureLabel is the short text for a key's hold or double-tap action.
func gestureLabel(name string, a *Action) string {
	if !usable(a) {
		return name + ": none"
	}
	return name + ": " + ActionTypeName(a.Type)
}

func gestureButton(ed *Editor, name string, x, w int, k *Key, g Gesture, changed, rebuild func()) {
	ed.buttonAt(gestureLabel(name, k.ActionFor(g)), x, ed.y, w, 32, "normal", func() {
		was := app.dirty
		editGesture(k, g, changed, func() {
			if was {
				app.toast("Click Save to keep this and your other changes to the key.", false)
			} else if app.dirty { // nothing else is unsaved: OK is enough
				app.saveDraft()
				app.toast(fmt.Sprintf("Saved K%d.", app.edK+1), false)
			}
			rebuild()
		})
	})
}

// editGesture edits a key's hold or double-tap action in a step pop-up ("Nothing" removes it).
func editGesture(k *Key, g Gesture, changed, rebuild func()) {
	cur := k.ActionFor(g)
	c := &Action{Type: "none"}
	if cur != nil {
		c = cur.Clone()
	}
	title := "When held"
	if g == GestureDouble {
		title = "When double-tapped"
	}
	if !linkUp() {
		app.toast("Hold and double-tap need the Voltage firmware (Set up deck). They're saved now and work once it's installed.", false)
	}
	stepPopup(title, c, func() {
		if !usable(c) {
			c = nil
		}
		if g == GestureHold {
			k.Hold = c
		} else {
			k.Double = c
		}
		changed()
		rebuild()
	})
}

func twitchNote(ed *Editor) {
	if !twitchReady() {
		ed.note("Twitch isn't signed in yet: gear → Streaming → Twitch (beta).", 1)
	}
}
