//go:build windows

package main

import "fmt"

const (
	viewDeck  = 0
	viewRemap = 1
)

// the Remap view's layout (logical pixels)
const (
	rmX, rmY, rmW, rmH, rmGap = 64, 212, 148, 56, 10 // the deck keys
	kbX, kbY, kbW             = 64, 424, 1072        // the keyboard
)

var remap struct {
	caps  []RECT // where each KeyboardCaps key is drawn
	hover int
	view  [2]RECT // the Deck / Remap switch
}

func kbRect(c kbCap) RECT {
	u := float64(kbW) / kbWidth * app.scale
	g := int32(app.scale*2 + 0.5)
	x, y := float64(S(kbX))+c.X*u, float64(S(kbY))+c.Y*u
	return RECT{int32(x+0.5) + g, int32(y+0.5) + g, int32(x+c.W*u+0.5) - g, int32(y+c.H*u+0.5) - g}
}

func deckKeyRect(i int) RECT {
	if app.view == viewRemap {
		return R(rmX+(i%4)*(rmW+rmGap), rmY+(i/4)*(rmH+rmGap), rmW, rmH)
	}
	return R(gridX+(i%4)*(keySize+keyGap), gridY+(i/4)*(keySize+keyGap), keySize, keySize)
}

// panelRects are the main window's panels for the open view.
func panelRects() []RECT {
	if app.view == viewRemap {
		return []RECT{R(leftX, panelY, rightX+rightW-leftX, panelH)}
	}
	return []RECT{R(leftX, panelY, leftW, panelH), R(rightX, panelY, rightW, panelH)}
}

func (a *App) setView(v int) {
	if v == a.view {
		return
	}
	a.confirmLeave(func() {
		a.view = v
		remap.hover = -1
		show := uintptr(SW_SHOW)
		if v == viewRemap {
			show = SW_HIDE
		}
		call(pShowWindow, a.moreBtn, show)
		a.rebuildEditor()
		repaintAll(a.hwnd)
	})
}

// drawViewSwitch paints Deck | Remap in the header.
func drawViewSwitch(p painter) {
	bar := R(500, 20, 200, 36)
	p.round(bar, S(36), cPanel, cPanel, 1)
	for i, t := range []string{"Deck", "Remap"} {
		r := R(503+i*97, 23, 97, 30)
		tc := cSteel
		if i == app.view {
			p.round(r, S(30), cAcc, cAcc, 1)
			tc = cOnAcc
		}
		p.text(t, r, app.fTitle, tc, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
		remap.view[i] = r
	}
}

func paintRemap(p painter) {
	pg := app.curPage()
	used := map[string]int{} // keyboard key → the first deck key that is it
	for i := NumKeys - 1; i >= 0; i-- {
		if id, _ := RemapOf(pg.Keys[i].Action); id != "" {
			used[id] = i
		}
	}
	// the deck keys
	for i, k := range pg.Keys {
		r := deckKeyRect(i)
		app.keyRects[i] = r
		fill, border, bw := cKey, cKey, 0
		switch {
		case i == app.flash:
			fill, border, bw = cKeyHi, cAcc2, 2
		case app.dragging && i == app.dragOver && i != app.dragFrom:
			fill, border, bw = cKeySel, cAcc2, 2
		case i == app.sel:
			fill, border, bw = cKeySel, cAccInk, 2
		}
		p.round(r, S(36), fill, border, bw)
		col := keyColorShown(k.Color)
		p.round(RECT{r.Left + S(13), r.Top + S(15), r.Left + S(17), r.Bottom - S(15)}, S(4), col, col, 0)
		p.text(fmt.Sprintf("K%d", i+1), RECT{r.Left + S(27), r.Top + S(6), r.Left + S(56), r.Top + S(29)}, app.fKeySmall, cDim, DT_SINGLELINE|DT_VCENTER)
		name, tc := k.Label, cText
		if name == "" {
			name, tc = "Empty", cDim
		}
		p.text(name, RECT{r.Left + S(56), r.Top + S(6), r.Right - S(8), r.Top + S(28)}, app.fTitle, tc, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
		sub, sc := "Not remapped", cDim
		if t := RemapText(k.Action); t != "" {
			sub, sc = t, cAccInk
		} else if usable(k.Action) {
			sub = Summary(k.Action)
		}
		p.text(sub, RECT{r.Left + S(27), r.Top + S(28), r.Right - S(10), r.Bottom - S(7)}, app.fSmall, sc, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
	}

	// what the chosen key is now
	k := pg.Keys[app.sel]
	p.text("Pick a deck key, then the key it should be", R(752, 98, 392, 28), app.fTitle, cText, DT_SINGLELINE|DT_VCENTER)
	p.text("You can also press a key on your deck to pick it.", R(752, 124, 392, 22), app.fSmall, cSteel, DT_SINGLELINE|DT_VCENTER)
	head := fmt.Sprintf("K%d", app.sel+1)
	p.round(R(752, 156, 392, 58), S(40), cKey, cKey, 0)
	p.text(head, R(772, 156, 80, 58), app.fName, cSteel, DT_SINGLELINE|DT_VCENTER)
	hw := p.width(head, app.fName)
	is, ic := RemapText(k.Action), cAccInk
	if is == "" {
		is, ic = "Not remapped", cDim
		if usable(k.Action) {
			is = ActionTypeName(k.Action.Type)
		}
	}
	p.glyph("→", RECT{S(772) + hw + S(12), S(156), S(772) + hw + S(36), S(214)}, int(S(22)), cDim)
	p.text(is, RECT{S(772) + hw + S(48), S(156), S(1130), S(214)}, app.fName, ic, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)

	// the keyboard
	sel, mods := RemapOf(k.Action)
	remap.caps = remap.caps[:0]
	for n, c := range KeyboardCaps {
		r := kbRect(c)
		remap.caps = append(remap.caps, r)
		fill, border, tc, bw := cKey, cKey, cText, 0
		i, on := used[c.ID]
		if on {
			border, bw = keyColorShown(pg.Keys[i].Color), 2
		}
		for _, m := range mods {
			if m == c.ID {
				fill = cKeySel
				border, bw = cAccInk, 2
			}
		}
		if n == remap.hover {
			fill = cKeyHi
		}
		if c.ID == sel {
			fill, border, tc, bw = cAcc, cAcc, cOnAcc, 1
		}
		p.round(r, S(22), fill, border, bw)
		f := app.fSmall
		if len([]rune(c.Text)) == 1 {
			f = app.fTitle
		}
		tr := RECT{r.Left + S(3), r.Top, r.Right - S(3), r.Bottom}
		if on {
			tr.Bottom -= S(12)
			nc := keyColorShown(pg.Keys[i].Color)
			if c.ID == sel {
				nc = cOnAcc
			}
			p.text(fmt.Sprintf("K%d", i+1), RECT{r.Left, r.Bottom - S(18), r.Right, r.Bottom - S(4)}, app.fKeySmall, nc, DT_SINGLELINE|DT_CENTER)
		}
		if len([]rune(c.Text)) == 1 && c.Text != "+" && p.glyph(c.Text, tr, int(S(16)), tc) {
			continue
		}
		p.text(c.Text, tr, f, tc, DT_SINGLELINE|DT_VCENTER|DT_CENTER)
	}
	p.text("Outlined keys are already used on this page. A remapped key stays down as long as you hold it.",
		R(64, 728, 1072, 24), app.fSmall, cDim, DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
}

// buildRemapControls makes the buttons beside the deck keys.
func (a *App) buildRemapControls(ed *Editor) {
	k := a.curPage().Keys[a.sel]
	id, mods := RemapOf(k.Action)
	ed.x, ed.y, ed.w = 752, 226, 392
	if id != "" && !isModifier(id) && k.Action.Type == "kbd" {
		ed.caption("Hold with it")
		for i, m := range Modifiers {
			m := m
			on := indexOf(mods, m) >= 0
			ed.toggleAt(CapName(m), ed.x+i*70, ed.y, 64, on, func(on bool) {
				var w []string
				for _, o := range Modifiers {
					if (o == m && on) || (o != m && indexOf(mods, o) >= 0) {
						w = append(w, o)
					}
				}
				a.remapTo(id, w)
			})
		}
	}
	ed.y = 294
	var rec uintptr
	rec = ed.buttonAt("Press a key instead", ed.x, ed.y, 172, 32, "primary", func() {
		buttons[rec].text = "Press it now…"
		call(pInvalidateRect, rec, 0, 1)
		startRecording(func(keys []string) {
			if len(keys) == 0 {
				a.rebuildEditor()
				return
			}
			a.remapTo(keys[len(keys)-1], keys[:len(keys)-1])
		})
	})
	if id != "" {
		ed.buttonAt("Remove", ed.x+182, ed.y, 92, 32, "normal", func() {
			a.changeKeys(fmt.Sprintf("K%d is no longer remapped", a.sel+1), func(keys []*Key) { keys[a.sel] = BlankKey() })
		})
	}
	a.saveBtn, a.discardBtn = 0, 0
	a.undoBtn = ed.buttonAt("Undo", ed.x+316, ed.y, 76, 32, "ghost", func() { a.undoLast() })
	a.updateSaveButtons()
	ed.y = 340
	if !linkUp() {
		ed.note("Keys stay held only with the Voltage firmware (Deck → More → Set up deck). Without it they're just tapped.", 2)
	} else {
		ed.note("Changes save right away. While this tab is open and in front, deck keys only pick a key here.", 2)
	}
}

// remapTo makes the chosen deck key act as a keyboard key.
func (a *App) remapTo(id string, mods []string) {
	i := a.sel
	k := a.curPage().Keys[i]
	act := RemapAction(id, mods)
	do := func() {
		a.changeKeys(fmt.Sprintf("K%d is now %s", i+1, RemapText(act)), func(keys []*Key) { ApplyRemap(keys[i], act) })
	}
	if old, _ := RemapOf(k.Action); old == "" && usable(k.Action) || k.Hold != nil || k.Double != nil {
		name := k.Label
		if name == "" {
			name = Summary(k.Action)
		}
		confirmOr("Remap this key?", fmt.Sprintf("K%d is set to \"%s\" (%s).\n\nReplace it with %s? You can undo this.", i+1, name, ActionTypeName(k.Action.Type), RemapText(act)), "Replace", do, func() {})
		return
	}
	do()
}

func capAt(x, y int32) int {
	if app.view == viewRemap {
		for i, r := range remap.caps {
			if inRect(r, x, y) {
				return i
			}
		}
	}
	return -1
}

func remapHover(x, y int32) {
	if app.view != viewRemap || app.dragDown {
		return
	}
	if h := capAt(x, y); h != remap.hover {
		for _, i := range []int{h, remap.hover} {
			if i >= 0 && i < len(remap.caps) {
				r := remap.caps[i]
				call(pInvalidateRect, app.hwnd, rectPtr(&r), 0)
			}
		}
		remap.hover = h
	}
}

// pickedOnDeck uses a press on the real deck to choose a key in the Remap view instead of running it.
func (a *App) pickedOnDeck(ev KeyEvent) bool {
	if a.view != viewRemap || a.popup != nil || call(pGetForegroundWindow) != a.hwnd {
		return false
	}
	if ev.Down {
		a.flashKey(ev.Key)
		a.selectKey(ev.Key)
	}
	return true
}
