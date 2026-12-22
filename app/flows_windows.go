//go:build windows

package main

import (
	"encoding/json"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"strings"
	"unsafe"
)

// ---------- flows behind the buttons ----------

func printLabels() {
	var b strings.Builder
	b.WriteString(`<!DOCTYPE html><meta charset="utf-8"><title>Keycap labels</title><style>@page{size:Letter;margin:12mm}body{font-family:Bahnschrift,"Segoe UI",sans-serif}
h1{font-size:15pt;margin:0 0 2mm}p{font-size:9pt;color:#444;margin:0 0 4mm}h3{font-size:10pt;margin:3mm 0 2mm}.g{display:grid;grid-template-columns:repeat(4,var(--s));gap:3mm}
.k{width:var(--s);height:var(--s);background:#07080b;color:#fff;display:flex;align-items:center;justify-content:center;text-align:center;position:relative;outline:.2mm dashed #999;
outline-offset:.6mm;font-weight:700;font-size:calc(var(--s)*.2);line-height:1.05;padding:.6mm;box-sizing:border-box;overflow:hidden;-webkit-print-color-adjust:exact;print-color-adjust:exact}
.k::after{content:"";position:absolute;left:0;right:0;bottom:0;height:calc(var(--s)*.09);background:var(--c)}</style>
<h1>` + html.EscapeString(app.cfg.Settings.DeckName) + ` — keycap labels</h1><p>Print at 100% (Actual size). Cut on the dashed lines and slide one under each clear keycap cover. USB cable on the right.</p>`)
	for _, pg := range app.prof().Pages {
		for _, s := range []int{12, 14} {
			fmt.Fprintf(&b, `<h3>%s — %d mm</h3><div class="g" style="--s:%dmm">`, html.EscapeString(pg.Name), s, s)
			for _, k := range pg.Keys {
				fmt.Fprintf(&b, `<div class="k" style="--c:%s"><span>%s</span></div>`, html.EscapeString(k.Color), html.EscapeString(k.Label))
			}
			b.WriteString(`</div>`)
		}
	}
	b.WriteString(`<script>setTimeout(()=>print(),500)</script>`)
	f, err := os.CreateTemp("", "voltage-deck-labels-*.html")
	if err != nil {
		app.toast("Couldn't make the label sheet: "+err.Error(), true)
		return
	}
	f.WriteString(b.String())
	f.Close()
	p := f.Name()
	shellOpen(p, "")
	app.toast("Label sheet opened — print it at 100% / Actual size.", false)
}

func exportProfiles() {
	f := fileDialog(app.hwnd, true, "Export profiles", "Deck profiles (*.json)|*.json", "json", "voltage-deck-profiles.json")
	if f == "" {
		return
	}
	b, _ := json.MarshalIndent(map[string]any{"brokenv0ltDeck": 1, "profiles": app.cfg.Profiles}, "", " ")
	if err := os.WriteFile(f, b, 0o644); err != nil {
		app.toast("Export failed: "+err.Error(), true)
		return
	}
	app.toast("Exported "+fmt.Sprint(len(app.cfg.Profiles))+" profile(s) to "+base(f), false)
}

func importProfiles() {
	f := fileDialog(app.hwnd, false, "Import profiles", "Voltage Deck profiles (*.voltagedeck;*.json)|*.voltagedeck;*.json|All files|*.*", "", "")
	if f == "" {
		return
	}
	if strings.EqualFold(filepath.Ext(f), ShareExt) {
		importShareFile(f)
		return
	}
	if st, err := os.Stat(f); err != nil || st.Size() > 8<<20 {
		app.toast("Import failed: that file is missing or too big.", true)
		return
	}
	b, err := os.ReadFile(f)
	if err != nil {
		app.toast("Import failed: "+err.Error(), true)
		return
	}
	ps, err := ParseProfiles(b)
	if err != nil {
		app.toast("Import failed: "+err.Error()+".", true)
		return
	}
	v := struct{ Profiles []*Profile }{ps}
	add := func() {
		if room := 50 - len(app.cfg.Profiles); len(v.Profiles) > room {
			if room <= 0 {
				app.toast("You already have 50 profiles, the most the app keeps. Delete some first.", true)
				return
			}
			v.Profiles = v.Profiles[:room]
		}
		for _, p := range v.Profiles {
			p.Name = uniqueProfileName(p.Name)
			app.cfg.Profiles = append(app.cfg.Profiles, p)
		}
		app.cfg.Normalize()
		app.save()
		refreshProfileCombo()
		app.toast(fmt.Sprintf("Imported %d profile(s). Pick them from the Profile list.", len(v.Profiles)), false)
	}
	if n := riskyKeys(v.Profiles); n > 0 {
		confirm("Import profiles", fmt.Sprintf("These profiles have %d key(s) that open programs, files or websites, or post to your Twitch.\n\nOnly import profiles from people you trust. Import them?", n), "Import", add)
		return
	}
	add()
}

func uniqueProfileName(n string) string {
	if strings.TrimSpace(n) == "" {
		n = "Profile"
	}
	name := n
	for i := 2; ; i++ {
		taken := false
		for _, p := range app.cfg.Profiles {
			if strings.EqualFold(p.Name, name) {
				taken = true
			}
		}
		if !taken {
			return name
		}
		name = fmt.Sprintf("%s %d", n, i)
	}
}

func showHelp() {
	openInfo(AppName+" — Help",
		"• Plug in the deck and click \"Set up deck\" once (in ··· More). The setup screen walks you through it.\n"+
			"• After setup the deck is a plain keyboard named \"Voltage Deck\" with no drive. Hold K1 (top-left key) while plugging it in to show the drive.\n"+
			"• Click a key to change it on the right, then Save. Undo takes back your last saved change.\n"+
			"• Right-click a key to copy, paste, swap, copy it to another key or clear it. Or drag one key onto another to swap them.\n"+
			"• Click the tray icon by the clock to see this page's keys and press one without opening the app. Right-click it for pages and settings.\n"+
			"• Profiles: one per game, with ··· → Game link so it switches by itself. Pages: + beside the page tabs.\n"+
			"• Settings → Appearance: Dark, Light, Tinted dark or Tinted light, your color way, and Windows text size.\n"+
			"• Backups: Settings → System. Automatic backups go to Documents\\Voltage Deck\\Backups.")
}

func (a *App) confirmLeave(next func()) {
	if !a.dirty {
		next()
		return
	}
	k := fmt.Sprintf("K%d", a.edK+1)
	if a.draft != nil && a.draft.Label != "" {
		k += " (" + a.draft.Label + ")"
	}
	openPopup("Unsaved changes", 460, 210, "", func(ed *Editor) {
		ed.note("You changed "+k+" but didn't save it.\n\nSave the change, or throw it away?", 4)
		ed.buttonAt("Save", 460-22-96-8-110-8-110, 210-54, 110, 34, "primary", func() {
			a.saveDraft()
			closePopup()
			next()
		})
		ed.buttonAt("Don't save", 460-22-96-8-110, 210-54, 110, 34, "normal", func() {
			a.dirty = false
			closePopup()
			next()
		})
	}, nil)
}

func (a *App) selectKey(i int) {
	if i == a.sel && a.edP == a.cfg.ActiveProfile && a.edPg == a.page {
		return
	}
	a.confirmLeave(func() {
		a.sel = i
		a.rebuildEditor()
	})
}

// ---------- page shortcuts ----------

var shortcutMods = map[string]uintptr{"CTRL": MOD_CONTROL, "ALT": MOD_ALT, "SHIFT": MOD_SHIFT, "WIN": 0x8}

// registerShortcuts (re)registers the user's page shortcuts; returns how many are taken by other programs.
func registerShortcuts() int {
	fails := 0
	for i, sl := range ShortcutSlots {
		call(pUnregisterHotKey, app.hwnd, uintptr(SHORTCUT_BASE+i))
		keys := app.cfg.Settings.Shortcuts[sl.ID]
		if len(keys) == 0 {
			continue
		}
		mods, vk := uintptr(MOD_NOREPEAT), uint16(0)
		for _, k := range keys {
			if m, ok := shortcutMods[k]; ok {
				mods |= m
			} else {
				vk = vkByName[k]
			}
		}
		if vk == 0 || call(pRegisterHotKey, app.hwnd, uintptr(SHORTCUT_BASE+i), mods, uintptr(vk)) == 0 {
			fails++
		}
	}
	return fails
}

func runShortcut(id string) {
	switch {
	case id == "next":
		app.gotoPage("next")
	case id == "prev":
		app.gotoPage("prev")
	case id == "show":
		if call(pIsWindowVisible, app.hwnd) != 0 && call(pIsIconic, app.hwnd) == 0 {
			call(pShowWindow, app.hwnd, SW_HIDE)
		} else {
			showMain()
		}
		return
	case strings.HasPrefix(id, "page"):
		n := 0
		fmt.Sscanf(id, "page%d", &n)
		if n > len(app.prof().Pages) {
			app.toast(fmt.Sprintf("This profile has no page %d.", n), true)
			return
		}
		app.gotoPage(fmt.Sprint(n))
	}
	if app.cfg.Settings.Notifications && call(pIsWindowVisible, app.hwnd) == 0 {
		balloon("Page: "+app.curPage().Name, app.cfg.Settings.DeckName+" · "+app.prof().Name)
	}
}

func overRect(r RECT) bool {
	var pt POINT
	call(pGetCursorPos, uintptr(unsafe.Pointer(&pt)))
	cp := struct{ X, Y int32 }{pt.X, pt.Y}
	user32.NewProc("ScreenToClient").Call(app.hwnd, uintptr(unsafe.Pointer(&cp)))
	return inRect(r, cp.X, cp.Y)
}

func updateWindowTitle() {
	t := AppName
	if n := strings.TrimSpace(app.cfg.Settings.DeckName); n != "" && !strings.EqualFold(n, "My Deck") {
		t = n + " — " + AppName
	}
	setText(app.hwnd, t)
	updateTrayTip()
}

// refreshBoard takes one look at what's plugged in: deck state, drive, and which board it is.
func (a *App) refreshBoard() {
	snap := pollDeck(a.cfg.Settings.BoardPicks)
	a.deckState, a.deckDrive, a.deckHidden = snap.State, snap.Drive, snap.Hidden
	switch {
	case snap.Seen && snap.State != DeckInstallMode:
		a.board = snap.Board
		if snap.Board.UID != "" {
			sb := SaveBoard(snap.Board)
			if a.cfg.Settings.LastBoard == nil || *a.cfg.Settings.LastBoard != *sb {
				a.cfg.Settings.LastBoard = sb
				a.save()
			}
		}
	case snap.Seen:
		a.board = snap.Board
	case snap.Hidden:
		a.board = a.cfg.Settings.LastBoard.Info(a.cfg.Settings.BoardPicks)
	default:
		a.board = BoardInfo{}
	}
}
