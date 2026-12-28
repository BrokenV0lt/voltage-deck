//go:build windows

package main

// The step builder: a multi-action laid out as a list you can read top to bottom, with waits as their own rows.

import (
	"fmt"
	"strings"
)

// WaitChoices are the quick lengths offered for a wait row (ms).
var WaitChoices = []int{100, 250, 500, 1000, 1500, 2000, 3000, 5000, 10000}

func waitLabel(ms int) string {
	if ms >= 1000 {
		s := fmt.Sprintf("%.1f", float64(ms)/1000)
		return "Wait " + strings.TrimSuffix(s, ".0") + " s"
	}
	return fmt.Sprintf("Wait %d ms", ms)
}

// openStepBuilder edits a copy of the steps; Done hands them back.
func openStepBuilder(steps []*Action, done func([]*Action)) {
	work := make([]*Action, 0, len(steps))
	for _, s := range steps {
		if s != nil {
			work = append(work, s.Clone())
		}
	}
	var reopen func()
	var build func(ed *Editor)
	editAt := func(i int) {
		c := work[i].Clone()
		closePopup()
		p := stepPopup(fmt.Sprintf("Step %d", i+1), c, func() { work[i] = c; app.later(reopen) })
		p.onCancel = func() { app.later(reopen) }
	}
	build = func(ed *Editor) {
		ed.note("Steps run from top to bottom. Use waits to give OBS or a game a moment between steps.", 1)
		rowH := 28
		if len(work) == 0 {
			ed.box("No steps yet. Add one below.", 34)
		}
		for i, s := range work {
			i, s := i, s
			y := ed.y
			n := ed.create("STATIC", fmt.Sprintf("%d.", i+1), SS_LEFT|0x200, 0, ed.x, y, 26, rowH-4, nil)
			call(pSendMessageW, n, WM_SETFONT, app.fSmall, 1)
			if s.Type == "delay" {
				names, sel := []string{}, -1
				for k, ms := range WaitChoices {
					names = append(names, waitLabel(ms))
					if ms == s.Ms {
						sel = k
					}
				}
				if sel < 0 {
					names = append(names, waitLabel(s.Ms))
					sel = len(names) - 1
				}
				cb := ed.comboAt(ed.x+30, y, 200, names, sel, false, func(k int, _ string) {
					if k >= 0 && k < len(WaitChoices) {
						s.Ms = WaitChoices[k]
					}
				})
				call(pSendMessageW, cb, 0x0153 /*CB_SETITEMHEIGHT*/, ^uintptr(0), uintptr(S(rowH-4)-6)) // as tall as the other rows
			} else {
				ed.buttonAt(ActionTypeName(s.Type)+"  —  "+Summary(s), ed.x+30, y, ed.w-30-132, rowH-4, "normal", func() { editAt(i) })
			}
			bx := ed.x + ed.w - 126
			ed.buttonAt("↑", bx, y, 38, rowH-4, "ghost", func() {
				if i > 0 {
					work[i-1], work[i] = work[i], work[i-1]
					rebuildPopup(build)
				}
			})
			ed.buttonAt("↓", bx+42, y, 38, rowH-4, "ghost", func() {
				if i < len(work)-1 {
					work[i+1], work[i] = work[i], work[i+1]
					rebuildPopup(build)
				}
			})
			ed.buttonAt("✕", bx+84, y, 38, rowH-4, "ghost", func() {
				work = append(work[:i], work[i+1:]...)
				rebuildPopup(build)
			})
			ed.y += rowH
		}
		ed.y += 6
		full := len(work) >= MaxSteps
		ed.buttonAt("Add step", ed.x, ed.y, 130, 32, "primary", func() {
			if full {
				app.toast(fmt.Sprintf("Up to %d steps.", MaxSteps), true)
				return
			}
			n := &Action{Type: "hotkey"}
			closePopup()
			p := stepPopup("Add step", n, func() { work = append(work, n); app.later(reopen) })
			p.onCancel = func() { app.later(reopen) }
		})
		ed.buttonAt("Add wait", ed.x+140, ed.y, 120, 32, "normal", func() {
			if full {
				app.toast(fmt.Sprintf("Up to %d steps.", MaxSteps), true)
				return
			}
			work = append(work, &Action{Type: "delay", Ms: 500})
			rebuildPopup(build)
		})
		total := 0
		for _, s := range work {
			if s.Type == "delay" {
				total += s.Ms
			}
		}
		if total > 0 {
			t := ed.create("STATIC", fmt.Sprintf("Waits add up to %s", strings.TrimPrefix(waitLabel(total), "Wait ")), SS_LEFT|0x200, 0, ed.x+272, ed.y, 220, 32, nil)
			call(pSendMessageW, t, WM_SETFONT, app.fSmall, 1)
		}
		ed.y += 44
	}
	reopen = func() {
		openPopup("Steps", 640, 720, "Done", build, func() bool { done(work); return true })
	}
	reopen()
}
