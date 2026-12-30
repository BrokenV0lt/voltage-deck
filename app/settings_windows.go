//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const ES_READONLY = 0x0800

func yesNo(owner uintptr, text, title string) bool {
	return call(pMessageBoxW, owner, wptr(text), wptr(title), 0x4|0x30 /*YESNO|ICONWARNING*/) == 6
}

var settingsTabs = []string{"Appearance", "Deck", "Shortcuts", "General", "Streaming", "System"}

// sections inside a tab, shown as a row of buttons at the top
var settingsSubs = map[string][]string{
	"Appearance": {"Mode", "Colors", "Wallpaper", "App icon"},
	"System":     {"Overview", "Updates", "Backups"},
	"Deck":       {"Deck", "Screen (beta)", "Screen colors", "Screen updates"},
	"Streaming":  {"OBS", "Twitch (beta)", "Sounds"},
}

// old tab names still opened from elsewhere (tray, update banner, older shortcuts)
var settingsAliases = map[string][2]string{
	"App icon":       {"Appearance", "App icon"},
	"Colors":         {"Appearance", "Colors"},
	"Mode":           {"Appearance", "Mode"},
	"Wallpaper":      {"Appearance", "Wallpaper"},
	"Updates":        {"System", "Updates"},
	"Screen updates": {"Deck", "Screen updates"},
	"About":          {"System", "Overview"},
	"Backups":        {"System", "Backups"},
	"OBS":            {"Streaming", "OBS"},
	"Twitch":         {"Streaming", "Twitch (beta)"},
	"Sounds":         {"Streaming", "Sounds"},
}

// openSettings shows the gear window. Everything is edited on a copy and only kept when you click Save;
// colors preview live and snap back on Cancel.
func openSettings(tab string) {
	sub := map[string]string{}
	if a, ok := settingsAliases[tab]; ok {
		tab, sub[a[0]] = a[0], a[1]
	}
	if indexOf(settingsTabs, tab) < 0 {
		tab = "Appearance"
	}
	ws := app.cfg.Settings
	ws.CustomColors = append([]string{}, app.cfg.Settings.CustomColors...)
	ws.BoardPicks = map[string]string{}
	for k, v := range app.cfg.Settings.BoardPicks {
		ws.BoardPicks[k] = v
	}
	ws.Shortcuts = map[string][]string{}
	for k, v := range app.cfg.Settings.Shortcuts {
		ws.Shortcuts[k] = append([]string{}, v...)
	}
	W, H := 780, 620

	var build func(ed *Editor)
	setTab := func(t string) { tab = t; rebuildPopup(build) }
	build = func(ed *Editor) {
		// left navigation
		for i, t := range settingsTabs {
			t := t
			h := ed.buttonAt(t, 14, 18+i*42, 168, 36, "nav", func() { setTab(t) })
			buttons[h].on = t == tab
		}
		if app.update != nil {
			ed.buttonAt("Update ready", 14, 18+len(settingsTabs)*42+14, 168, 34, "toggle", func() { sub["System"] = "Updates"; setTab("System") })
		} else if screenUpdateReady() {
			ed.buttonAt("Screen update", 14, 18+len(settingsTabs)*42+14, 168, 34, "toggle", func() { sub["Deck"] = "Screen updates"; setTab("Deck") })
		}
		ed.x, ed.y, ed.w = 210, 22, W-210-26
		if subs := settingsSubs[tab]; len(subs) > 0 {
			if indexOf(subs, sub[tab]) < 0 {
				sub[tab] = subs[0]
			}
			for i, sname := range subs {
				sname := sname
				h := ed.buttonAt(sname, ed.x+i*124, ed.y, 118, 32, "seg", func() { sub[tab] = sname; rebuildPopup(build) })
				buttons[h].on = sub[tab] == sname
			}
			ed.y += 44
		}
		rebuild := func() { rebuildPopup(build) }
		switch tab {
		case "Appearance":
			switch sub[tab] {
			case "App icon":
				settingsIcon(ed, &ws, rebuild)
			case "Colors":
				settingsAppearance(ed, &ws, rebuild)
			case "Wallpaper":
				settingsWallpaper(ed, &ws, rebuild)
			default:
				settingsMode(ed, &ws, rebuild)
			}
		case "Deck":
			if sub[tab] == "Screen (beta)" {
				settingsScreen(ed, &ws, rebuild)
			} else if sub[tab] == "Screen updates" {
				settingsScreenUpdates(ed, &ws, rebuild)
			} else if sub[tab] == "Screen colors" {
				settingsScreenColors(ed, &ws, rebuild)
			} else {
				settingsDeck(ed, &ws)
			}
		case "Shortcuts":
			settingsShortcuts(ed, &ws, func() { rebuildPopup(build) })
		case "General":
			settingsGeneral(ed, &ws)
		case "Streaming":
			if sub[tab] == "Twitch (beta)" {
				settingsTwitch(ed, &ws, rebuild)
			} else if sub[tab] == "Sounds" {
				settingsSounds(ed, &ws)
			} else {
				settingsOBS(ed, &ws, rebuild)
			}
		case "System":
			switch sub[tab] {
			case "Updates":
				settingsUpdates(ed, &ws, rebuild)
			case "Backups":
				settingsBackups(ed, &ws, rebuild)
			default:
				settingsSystem(ed, &ws)
			}
		}
	}
	wallPreview = &ws
	p := openPopup("Settings", W, H, "Save", build, func() bool {
		wallPreview = nil
		applySettings(ws)
		CleanupWallpapers(ConfigDir(), app.cfg.Settings.Wallpaper)
		repaintAll(app.hwnd)
		return true
	})
	p.onCancel = func() {
		wallPreview = nil
		applySettingsTheme(&app.cfg.Settings)
		CleanupWallpapers(ConfigDir(), app.cfg.Settings.Wallpaper) // a picture chosen and then cancelled
		repaintAll(app.hwnd)
	}
}

func applySettings(ws Settings) {
	old := app.cfg.Settings
	ws.Screen = ws.Screen || old.Screen && !ws.ScreenOff // found while this window was open
	ws.TwitchAuth = old.TwitchAuth                       // the sign-in is saved by itself, never from the settings copy
	ws.DeckName = strings.TrimSpace(ws.DeckName)
	app.cfg.Settings = ws
	app.cfg.Normalize()
	if ws.StartWithWindows != old.StartWithWindows || ws.StartWithWindows {
		setStartWithWindows(ws.StartWithWindows)
	}
	if ws.OBSEnabled {
		app.obs.Start(ws.OBSHost, ws.OBSPort, ws.OBSPassword)
	} else {
		app.obs.Stop()
	}
	if app.cfg.Settings.TwitchClientID != old.TwitchClientID {
		twitchSignOut() // a sign-in belongs to one Client ID
	}
	app.save()
	app.refreshBoard()
	applySettingsTheme(&app.cfg.Settings)
	if app.cfg.Settings.Icon != old.Icon {
		applyAppIcon(app.cfg.Settings.Icon)
	}
	updateWindowTitle()
	app.rebuildEditor()
	if n := registerShortcuts(); n > 0 {
		app.toast(fmt.Sprintf("Settings saved, but %d shortcut(s) are already used by another program — pick different keys.", n), true)
		return
	}
	if ws.FixedTextSize != old.FixedTextSize {
		app.toast("Settings saved. The new text size shows the next time Voltage Deck starts.", false)
		return
	}
	app.toast("Settings saved.", false)
}

// ---------- Appearance ----------

func settingsWallpaper(ed *Editor, ws *Settings, rebuild func()) {
	show := func() { repaintAll(app.hwnd); rebuild() }
	ed.buttonAt("", ed.x, ed.y, 272, 170, "wallprev", nil)
	x := ed.x + 290
	name := ws.WallName
	if ws.Wallpaper == "" {
		name = "No wallpaper"
	} else if name == "" {
		name = "Your picture"
	}
	note := ed.create("STATIC", name, SS_LEFT|0x4000 /*SS_ENDELLIPSIS*/, 0, x, ed.y+4, ed.w-290, 22, nil)
	call(pSendMessageW, note, WM_SETFONT, app.fBody, 1)
	info := ed.create("STATIC", "JPEG, PNG or GIF, up to 25 MB. The app keeps its own copy, so moving or deleting the original won't break it.", SS_LEFT, 0, x, ed.y+30, ed.w-290, 56, nil)
	call(pSendMessageW, info, WM_SETFONT, app.fSmall, 1)
	ed.buttonAt("Choose picture…", x, ed.y+96, 160, 34, "primary", func() {
		f := fileDialog(app.popup.hwnd, false, "Choose a wallpaper", "Pictures (*.jpg;*.jpeg;*.png;*.gif)|*.jpg;*.jpeg;*.png;*.gif", "", "")
		if f == "" {
			return
		}
		n, err := CopyWallpaper(f, ConfigDir())
		if err != nil {
			app.toast("Couldn't use that picture: "+err.Error(), true)
			return
		}
		if ws.Wallpaper == "" && ws.WallDim == 0 {
			ws.WallDim = 30
		}
		if prev := ws.Wallpaper; prev != "" && prev != app.cfg.Settings.Wallpaper {
			CleanupWallpapers(ConfigDir(), app.cfg.Settings.Wallpaper) // drop the earlier unsaved pick
		}
		ws.Wallpaper, ws.WallName = n, cleanText(base(f), 80)
		show()
	})
	if ws.Wallpaper != "" {
		ed.buttonAt("Remove", x+168, ed.y+96, 90, 34, "ghost", func() { ws.Wallpaper, ws.WallName = "", ""; show() })
	}
	ed.y += 170 + 16

	ed.caption("Fit")
	for i, f := range WallFits {
		f := f
		h := ed.buttonAt(f.Name, ed.x+i*96, ed.y, 88, 32, "seg", func() { ws.WallFit = f.ID; show() })
		buttons[h].on = ws.WallFit == f.ID || (ws.WallFit == "" && f.ID == "fill")
	}
	ed.y += 44
	ed.caption("Dim the picture")
	dims := []string{}
	pick := 0
	for d := 0; d <= 80; d += 10 {
		dims = append(dims, fmt.Sprintf("%d%%", d))
		if ws.WallDim >= d {
			pick = d / 10
		}
	}
	ed.comboAt(ed.x, ed.y, 120, dims, pick, false, func(i int, _ string) { ws.WallDim = i * 10; show() })
	ed.y += 44
	ed.toggleAt("See-through panels (the picture shows softly behind them)", ed.x, ed.y, 460, !ws.WallSolid, func(on bool) { ws.WallSolid = !on; show() })
	ed.y += 42
	ed.buttonAt("Match colors", ed.x, ed.y, 140, 32, "normal", func() {
		src := wallSource(ws.Wallpaper)
		if src == nil {
			app.toast("Choose a picture first.", true)
			return
		}
		a1, a2, ok := PictureColors(src)
		if !ok {
			app.toast("That picture doesn't have strong enough colors to match.", true)
			return
		}
		ws.Theme.Accent, ws.Theme.Accent2, ws.Theme.Preset = a1, a2, "Custom"
		applySettingsTheme(ws)
		show()
	})
	m := ed.create("STATIC", "Sets your main and highlight colors from the picture.", SS_LEFT, 0, ed.x+152, ed.y+7, ed.w-152, 20, nil)
	call(pSendMessageW, m, WM_SETFONT, app.fSmall, 1)
	ed.y += 44
}

func settingsMode(ed *Editor, ws *Settings, rebuild func()) {
	ed.caption("Mode")
	cur := ws.Mode
	if cur == "" {
		cur = "dark"
	}
	for i, m := range AppearanceModes {
		m := m
		h := ed.buttonAt(m.Name, ed.x+i*136, ed.y, 128, 92, "mode", func() {
			ws.Mode = m.ID
			applySettingsTheme(ws)
			rebuild()
		})
		t := EffectiveTheme(ws.Theme, m.ID)
		b := buttons[h]
		b.color, b.color2, b.color3 = hexColor(t.Bg), hexColor(t.Panel), hexColor(t.Accent)
		b.on = cur == m.ID
	}
	ed.y += 92 + 10
	ed.note("Tinted modes wash the whole app in a dark or light shade of your color way.", 1)
	ed.toggleAt("Match Windows (switch light and dark with Windows)", ed.x, ed.y, 420, ws.MatchWindows, func(on bool) {
		ws.MatchWindows = on
		applySettingsTheme(ws)
	})
	ed.y += 42
	ed.caption("Color way")
	for i, t := range ThemePresets {
		t := t
		h := ed.buttonAt(t.Preset, ed.x+(i%4)*136, ed.y+(i/4)*42, 128, 34, "chip", func() {
			ws.Theme = t
			applySettingsTheme(ws)
			rebuild()
		})
		buttons[h].color, buttons[h].color2 = hexColor(t.Accent), hexColor(t.Accent2)
		buttons[h].on = strings.EqualFold(ws.Theme.Preset, t.Preset)
	}
	ed.y += 2*42 + 8
	ed.caption("Text size")
	ed.toggleAt(fmt.Sprintf("Follow Windows text size (now %d%%)", int(windowsTextScale()*100+0.5)), ed.x, ed.y, 420, !ws.FixedTextSize, func(on bool) {
		ws.FixedTextSize = !on
	})
	ed.y += 40
	ed.note("Windows Settings → Accessibility → Text size. A change shows the next time Voltage Deck starts.", 1)
}

func settingsAppearance(ed *Editor, ws *Settings, rebuild func()) {
	ed.caption("Color presets")
	for i, t := range ThemePresets {
		t := t
		h := ed.buttonAt(t.Preset, ed.x+(i%4)*136, ed.y+(i/4)*42, 128, 34, "chip", func() {
			ws.Theme = t
			applySettingsTheme(ws)
			rebuild()
		})
		buttons[h].color, buttons[h].color2 = hexColor(t.Accent), hexColor(t.Accent2)
		buttons[h].on = strings.EqualFold(ws.Theme.Preset, t.Preset)
	}
	ed.y += 2*42 + 12
	ed.caption("Make it your own")
	rows := []struct {
		name string
		v    *string
	}{
		{"Main color", &ws.Theme.Accent},
		{"Highlight color", &ws.Theme.Accent2},
		{"Background", &ws.Theme.Bg},
		{"Panels", &ws.Theme.Panel},
		{"Text", &ws.Theme.Text},
	}
	for _, r := range rows {
		r := r
		lbl := ed.create("STATIC", r.name, SS_LEFT|0x200, 0, ed.x, ed.y, 150, 30, nil)
		_ = lbl
		var sw, hexEdit uintptr
		sw = ed.buttonAt("", ed.x+160, ed.y, 64, 30, "swatch", func() {
			if c := pickColor(app.popup.hwnd, *r.v); c != "" {
				*r.v = c
				ws.Theme.Preset = "Custom"
				applySettingsTheme(ws)
				rebuild()
			}
		})
		buttons[sw].color = hexColor(*r.v)
		hexEdit = ed.editAt(*r.v, ed.x+234, ed.y, 110, 30, 0, func(s string) {
			if c, ok := validHex(s); ok && c != *r.v {
				*r.v = c
				ws.Theme.Preset = "Custom"
				buttons[sw].color = hexColor(c)
				call(pInvalidateRect, sw, 0, 1)
				applySettingsTheme(ws)
			}
		})
		call(pSendMessageW, hexEdit, EM_SETLIMITTEXT, 7, 0)
		ed.y += 38
	}
	ed.y += 4
	ed.note("Colors preview right away. Click a swatch for the color picker, or type a hex code like #ff2a4d. Background, panels and text are used in Dark mode; the other modes make their own.", 3)
	ed.buttonAt("Reset to "+ThemePresets[0].Preset, ed.x, ed.y, 170, 32, "normal", func() {
		ws.Theme = ThemePresets[0]
		applySettingsTheme(ws)
		rebuild()
	})
}

// ---------- Deck ----------

func settingsDeck(ed *Editor, ws *Settings) {
	ed.caption("Deck name")
	h := ed.edit(ws.DeckName, false, 32, 0, func(s string) { ws.DeckName = s })
	call(pSendMessageW, h, EM_SETLIMITTEXT, 20, 0)
	ed.note("Shown big at the top of the app, in the tray and on printed keycap labels.", 1)
	ed.y += 6
	ed.caption("Your deck")
	ed.box(deckStatusText(), 34)
	ed.buttonAt("Save and open deck setup", ed.x, ed.y, 230, 32, "primary", func() {
		app.popup.okDone = true
		applySettings(*ws)
		closePopup()
		setupDeckFlow()
	})
	ed.y += 46
	ed.note("Setup walks you through CircuitPython and the firmware. Afterwards the deck is a plain keyboard named \"Voltage Deck\" with no drive; hold K1 (top-left key) while plugging in to show the drive again.", 2)
	ed.y += 6
	ed.note("Board details (name, chip, CircuitPython version) are under Settings → System.", 1)
	ed.y += 4
	ed.caption("While using it")
	ed.toggleAt("Light up keys here when pressed", ed.x, ed.y, 300, ws.FlashKeys, func(on bool) { ws.FlashKeys = on })
	ed.y += 42
}

func deckStatusText() string {
	snap := pollDeck(nil)
	switch snap.State {
	case DeckReady:
		if linkUp() {
			return "Connected and ready (Voltage firmware " + linkInfo().Version() + ")"
		}
		if snap.Hidden {
			return "Connected and ready (drive hidden)"
		}
		return "Connected and ready — drive visible until it restarts"
	case DeckNeedsSetup:
		return "Connected — needs a one-time setup"
	case DeckInstallMode:
		return "Board in setup mode — install CircuitPython"
	}
	return "Not connected"
}

// ---------- General ----------

func settingsGeneral(ed *Editor, ws *Settings) {
	ed.caption("Startup and window")
	ed.toggleAt("Start with Windows", ed.x, ed.y, 250, ws.StartWithWindows, func(on bool) { ws.StartWithWindows = on })
	ed.toggleAt("Close button hides to tray", ed.x+260, ed.y, 270, ws.CloseToTray, func(on bool) { ws.CloseToTray = on })
	ed.y += 40
	ed.note("With Start with Windows on, the app starts quietly in the tray so your deck works as soon as you log in.", 2)
	ed.y += 4
	ed.caption("Behavior")
	ed.toggleAt("Switch profiles by game (Game link)", ed.x, ed.y, 330, ws.AutoSwitch, func(on bool) { ws.AutoSwitch = on })
	ed.y += 40
	ed.toggleAt("Show notifications", ed.x, ed.y, 250, ws.Notifications, func(on bool) { ws.Notifications = on })
	ed.y += 40
	ed.note("Notifications: tray messages and \"switched profile\" pop-ups. Errors always show.", 1)
	ed.y += 8
	ed.note("Backups and reset are under Settings → System → Backups.", 1)
}

func backupAll() {
	f := fileDialog(app.popup.hwnd, true, "Back up Voltage Deck", "Voltage Deck backup (*.json)|*.json", "json", "voltage-deck-backup.json")
	if f == "" {
		return
	}
	b, err := BackupBytes(app.cfg) // never includes the OBS password
	if err == nil {
		err = os.WriteFile(f, b, 0o644)
	}
	if err != nil {
		app.toast("Backup failed: "+err.Error(), true)
		return
	}
	app.toast("Backed up to "+base(f), false)
}

func restoreAll() {
	f := fileDialog(app.popup.hwnd, false, "Restore a backup", "Voltage Deck backup (*.json)|*.json|All files|*.*", "", "")
	if f == "" {
		return
	}
	restoreFrom(f, base(f))
}

// restoreFrom asks, then replaces the whole setup with a backup file.
func restoreFrom(path, name string) {
	c, err := LoadBackup(path)
	if err != nil {
		app.toast("Can't restore: "+err.Error(), true)
		return
	}
	warn := ""
	if n := riskyKeys(c.Profiles); n > 0 {
		warn = fmt.Sprintf("\n\nIt has %d key(s) that open programs, files or websites. Only restore backups you made or trust.", n)
	}
	// the question replaces the Settings window; unsaved edits there are dropped like Cancel
	confirmOr("Restore backup", "Replace all your profiles, keys and settings with "+name+"?\n("+backupSummary(c)+")"+warn, "Restore", func() {
		replaceConfig(RestoreKeepingSecrets(c, app.cfg))
		app.toast("Backup restored.", false)
	}, func() { app.later(func() { openSettings("Backups") }) })
}

func resetAll() {
	confirmOr("Reset app", "Reset everything to a fresh install?\n\nAll profiles, keys and settings are replaced. Your automatic backups stay in the Backups folder.", "Reset", func() {
		autoBackupNow() // one last copy, just in case
		c := DefaultConfig()
		c.Settings.FirstRunDone = true
		c.Settings.DeckName = app.cfg.Settings.DeckName
		replaceConfig(c)
		app.toast("App reset to defaults.", false)
	}, func() { app.later(func() { openSettings("Backups") }) })
}

// ---------- Backups ----------

func backupDir() string {
	if d := knownFolder(folderDocuments); d != "" {
		return filepath.Join(d, "Voltage Deck", "Backups")
	}
	return filepath.Join(ConfigDir(), "Backups")
}

// autoBackupNow writes today's automatic backup if the setup changed. Quiet: problems never interrupt you.
func autoBackupNow() {
	if app.cfg.Settings.NoAutoBackup {
		return
	}
	data, err := BackupBytes(app.cfg)
	if err != nil {
		return
	}
	dir := backupDir()
	go WriteAutoBackup(dir, data, time.Now())
}

func settingsBackups(ed *Editor, ws *Settings, rebuild func()) {
	ed.caption("Back up and restore")
	ed.buttonAt("Back up now…", ed.x, ed.y, 160, 32, "primary", backupAll)
	ed.buttonAt("Restore from a file…", ed.x+170, ed.y, 190, 32, "normal", restoreAll)
	ed.y += 44
	ed.note("A backup has all your profiles, pages, keys and settings. It never includes your OBS password.", 1)
	ed.y += 8
	ed.caption("Automatic backups")
	ed.toggleAt("Back up automatically every day", ed.x, ed.y, 320, !ws.NoAutoBackup, func(on bool) { ws.NoAutoBackup = !on })
	ed.y += 40
	dir := backupDir()
	ed.box(dir, 30)
	list := ListAutoBackups(dir)
	names := []string{}
	for _, b := range list {
		names = append(names, b.Label())
	}
	if len(list) == 0 {
		ed.note("No automatic backups yet. One is made the first time you save something today.", 1)
	} else {
		pick := 0
		ed.comboAt(ed.x, ed.y, 260, names, 0, false, func(i int, _ string) { pick = i })
		ed.buttonAt("Restore this day…", ed.x+270, ed.y, 170, 32, "normal", func() {
			if pick >= 0 && pick < len(list) {
				restoreFrom(list[pick].Path, "the backup from "+list[pick].Label())
			}
		})
		ed.y += 44
	}
	ed.buttonAt("Open backups folder", ed.x, ed.y, 190, 32, "normal", func() {
		os.MkdirAll(dir, 0o755)
		shellOpen(dir, "")
	})
	ed.y += 44
	ed.note(fmt.Sprintf("One file per day, newest %d kept. Your Documents folder is usually synced by OneDrive, so these survive a Windows reinstall.", autoBackupKeep), 2)
	ed.y += 8
	ed.caption("Start over")
	ed.buttonAt("Reset app to defaults…", ed.x, ed.y, 210, 32, "danger", resetAll)
	ed.y += 44
}

func replaceConfig(c *Config) {
	app.cfg = c
	app.cfg.Normalize()
	app.dirty = false
	app.page, app.sel, app.manualProfile = 0, 0, app.cfg.ActiveProfile
	app.save()
	setStartWithWindows(app.cfg.Settings.StartWithWindows)
	if app.cfg.Settings.OBSEnabled {
		app.obs.Start(app.cfg.Settings.OBSHost, app.cfg.Settings.OBSPort, app.cfg.Settings.OBSPassword)
	} else {
		app.obs.Stop()
	}
	applySettingsTheme(&app.cfg.Settings)
	refreshProfileCombo()
	updateWindowTitle()
	app.rebuildEditor()
	registerShortcuts()
	updateJumpList()
}

// ---------- OBS ----------

func settingsOBS(ed *Editor, ws *Settings, rebuild func()) {
	ed.note("Your keys already work with OBS through hotkeys. The Streaming profile uses Ctrl+Shift+F1…F12, which you set up in OBS → Settings → Hotkeys. Nothing else is needed.", 3)
	ed.y += 6
	ed.caption("Optional: direct OBS control")
	ed.note("Lets keys switch scenes, mute, record and go live without hotkeys, using OBS's built-in WebSocket server. Leave it off if you don't need it.", 3)
	ed.toggleAt("Control OBS directly (WebSocket)", ed.x, ed.y, 320, ws.OBSEnabled, func(on bool) { ws.OBSEnabled = on; rebuild() })
	ed.y += 46
	if !ws.OBSEnabled {
		return
	}
	ed.note("In OBS: Tools → WebSocket Server Settings → Enable WebSocket server. Click Show Connect Info and copy the password here.", 2)
	ed.caption("Address and port")
	ed.editAt(ws.OBSHost, ed.x, ed.y, ed.w-130, 30, 0, func(s string) { ws.OBSHost = strings.TrimSpace(s) })
	ed.editAt(strconv.Itoa(ws.OBSPort), ed.x+ed.w-120, ed.y, 120, 30, ES_NUMBER, func(s string) { ws.OBSPort, _ = strconv.Atoi(s) })
	ed.y += 42
	ed.caption("Password")
	ed.edit(ws.OBSPassword, false, 30, ES_PASSWORD, func(s string) { ws.OBSPassword = s })
	status := ed.box(obsStatusText(), 30)
	ed.buttonAt("Test connection", ed.x, ed.y-2, 150, 30, "normal", func() {
		setText(status, "Connecting…")
		h, port, pw := ws.OBSHost, ws.OBSPort, ws.OBSPassword
		go func() {
			o := NewOBS()
			o.Start(h, port, pw)
			for i := 0; i < 30 && !o.Connected(); i++ {
				sleepMs(100)
			}
			msg := "✓ Connected to OBS"
			if !o.Connected() {
				msg = "✗ " + orDefault2(o.LastError(), "couldn't connect")
			}
			o.Stop()
			app.uiDo(func() {
				if app.popup != nil {
					setText(status, msg)
				}
			})
		}()
	})
}

func obsStatusText() string {
	if !app.cfg.Settings.OBSEnabled {
		return "Not connected yet — click Test connection"
	}
	if app.obs.Connected() {
		return "✓ Connected to OBS"
	}
	return "Not connected: " + orDefault2(app.obs.LastError(), "waiting for OBS")
}

// ---------- Updates ----------

func settingsUpdates(ed *Editor, ws *Settings, rebuild func()) {
	ed.caption("Version")
	ed.note(AppName+" "+AppVersion, 1)
	ed.y += 4
	ed.caption("Status")
	st := "You're up to date."
	switch {
	case UpdateURL == "":
		st = "This copy isn't connected to an update channel yet."
	case app.update != nil:
		st = "Version " + app.update.Version + " is ready to install."
	case lastUpdateErr != "":
		st = "Couldn't check: " + lastUpdateErr
	case lastUpdateCheck.IsZero():
		st = "Not checked yet."
	default:
		st = "You're up to date (checked " + lastUpdateCheck.Format("Jan 2, 3:04 PM") + ")."
	}
	status := ed.box(st, 34)
	if app.update != nil {
		ed.buttonAt("See what's new and update", ed.x, ed.y, 240, 32, "primary", func() {
			closePopup()
			showUpdatePopup()
		})
	} else if UpdateURL != "" {
		ed.buttonAt("Check now", ed.x, ed.y, 130, 32, "normal", func() {
			setText(status, "Checking…")
			go func() {
				checkForUpdate(true)
				app.uiDo(func() {
					if app.popup != nil {
						rebuild()
					}
				})
			}()
		})
	}
	ed.y += 46
	ed.toggleAt("Check for updates automatically", ed.x, ed.y, 300, ws.CheckUpdates, func(on bool) { ws.CheckUpdates = on })
	ed.y += 44
	ed.note("When a new version comes out you'll see it at the top of the app and in the tray. Updating takes a few seconds and keeps all your profiles and keys.", 3)
	if ws.SkippedVersion != "" {
		ed.buttonAt("Stop skipping "+ws.SkippedVersion, ed.x, ed.y, 220, 30, "normal", func() { ws.SkippedVersion = ""; rebuild() })
		ed.y += 40
	}
	ed.caption("Version history")
	h := ed.y
	ed.edit(HistoryText(), true, max(120, 620-h-90), ES_READONLY, nil)
}

// ---------- About ----------

// ---------- first run ----------

func openWelcome() {
	ws := app.cfg.Settings
	name := ""
	var build func(ed *Editor)
	build = func(ed *Editor) {
		ed.note("Welcome to Voltage Deck! Let's make it yours — you can change all of this later under the gear (top right).", 2)
		ed.y += 4
		ed.caption("Name your deck")
		h := ed.edit(name, false, 32, 0, func(s string) { name = s })
		call(pSendMessageW, h, EM_SETLIMITTEXT, 20, 0)
		ed.caption("Pick a look")
		for i, t := range ThemePresets {
			t := t
			b := ed.buttonAt(t.Preset, ed.x+(i%4)*128, ed.y+(i/4)*42, 120, 34, "chip", func() {
				ws.Theme = t
				applySettingsTheme(&ws)
				rebuildPopup(nil)
			})
			buttons[b].color, buttons[b].color2 = hexColor(t.Accent), hexColor(t.Accent2)
			buttons[b].on = strings.EqualFold(ws.Theme.Preset, t.Preset)
		}
		ed.y += 2*42 + 8
		ed.note("Next: plug in your deck and click \"Set up deck\", then click any key to give it a job.", 2)
	}
	p := openPopup("Welcome to Voltage Deck", 560, 430, "Let's go", build, func() bool {
		ws.FirstRunDone = true
		if strings.TrimSpace(name) != "" {
			ws.DeckName = strings.TrimSpace(name)
		}
		ws.Screen = app.cfg.Settings.Screen // it may have been found while this window was open
		app.cfg.Settings = ws
		app.cfg.Normalize()
		app.save()
		applySettingsTheme(&ws)
		updateWindowTitle()
		call(pInvalidateRect, app.hwnd, 0, 0)
		return true
	})
	p.onCancel = func() {
		app.cfg.Settings.FirstRunDone = true
		app.save()
		applySettingsTheme(&app.cfg.Settings)
	}
}

// ---------- Shortcuts ----------

var shortcutMsg string

func settingsShortcuts(ed *Editor, ws *Settings, rebuild func()) {
	ed.note("Keyboard shortcuts for switching pages from anywhere, even in a game. Click Record, then press Ctrl, Alt, Shift or Win with another key.", 3)
	ed.create("STATIC", shortcutMsg, SS_LEFT, 0, ed.x, ed.y, ed.w, 20, nil)
	shortcutMsg = ""
	ed.y += 26
	for _, sl := range ShortcutSlots {
		sl := sl
		ed.create("STATIC", sl.Name, SS_LEFT|0x200, 0, ed.x, ed.y, 170, 30, nil)
		cur := PrettyKeys(ws.Shortcuts[sl.ID])
		if cur == "" {
			cur = "Not set"
		}
		box := ed.create("STATIC", cur, SS_LEFT|0x200|0x1, 0, ed.x+186, ed.y+2, 170, 26, nil)
		ed.addField(ed.x+176, ed.y, 190, 30, box)
		boxStatics[box] = true
		var rec uintptr
		rec = ed.buttonAt("Record", ed.x+376, ed.y, 82, 30, "normal", func() {
			setText(box, "Press keys…  (Esc cancels)")
			buttons[rec].style = "primary"
			call(pInvalidateRect, rec, 0, 1)
			startRecording(func(keys []string) {
				if keys != nil {
					if why := ValidateShortcut(keys, ws.Shortcuts, sl.ID); why != "" {
						shortcutMsg = "✗ " + PrettyKeys(keys) + ": " + why
						rebuild()
						return
					}
					ws.Shortcuts[sl.ID] = keys
					shortcutMsg = "✓ " + sl.Name + " = " + PrettyKeys(keys) + " — click Save to use it"
				}
				rebuild()
			})
		})
		ed.buttonAt("Clear", ed.x+464, ed.y, 74, 30, "normal", func() { delete(ws.Shortcuts, sl.ID); rebuild() })
		ed.y += 36
	}
}

// ---------- App icon ----------

func settingsIcon(ed *Editor, ws *Settings, rebuild func()) {
	ic := &ws.Icon
	left := ed.x
	// live preview on the right
	px := ed.x + 400
	ed.create("STATIC", "Preview", SS_LEFT, 0, px, ed.y, 140, 18, nil)
	pv := func(size, x, y, box int) {
		h := ed.buttonAt("", x, y, box, box, "preview", nil)
		previewImages[h] = RenderIcon(*ic, int(S(size)))
	}
	pv(112, px, ed.y+22, 130)
	pv(48, px, ed.y+160, 56)
	pv(32, px+62, ed.y+168, 40)
	pv(16, px+108, ed.y+176, 24)
	ed.create("STATIC", "Shows on your desktop shortcut, Start menu, taskbar and tray after you click Save.", SS_LEFT, 0, px, ed.y+224, 140, 160, nil)

	ed.w = 380
	ed.caption("Presets")
	all := append([]IconStyle{}, IconPresets...)
	for i, p := range all {
		p := p
		h := ed.buttonAt(p.Preset, left+(i%2)*190, ed.y+(i/2)*40, 182, 34, "chip", func() {
			sh := ic.Shape
			*ic = p
			ic.Shape = sh
			rebuild()
		})
		buttons[h].color, buttons[h].color2 = hexColor(p.Bolt), hexColor(p.Highlight)
		buttons[h].on = ic.Preset == p.Preset
	}
	n := len(all)
	ed.buttonAt("Match app colors", left+(n%2)*190, ed.y+(n/2)*40, 182, 34, "normal", func() {
		t := ws.Theme
		*ic = IconStyle{Preset: "Custom", Bolt: t.Accent, Highlight: t.Accent2, Bg: t.Bg, Border: t.Accent, Shape: ic.Shape}
		rebuild()
	})
	ed.y += ((n+2)/2)*40 + 10
	ed.caption("Shape")
	for i, sh := range IconShapes {
		sh := sh
		h := ed.buttonAt(sh.Name, left+i*126, ed.y, 120, 30, "toggle", func() { ic.Shape = sh.ID; rebuild() })
		buttons[h].on = ic.Shape == sh.ID
	}
	ed.y += 42
	ed.caption("Make it your own")
	rows := []struct {
		name string
		v    *string
	}{{"Bolt", &ic.Bolt}, {"Bolt highlight", &ic.Highlight}, {"Background", &ic.Bg}, {"Border", &ic.Border}}
	for _, r := range rows {
		r := r
		ed.create("STATIC", r.name, SS_LEFT|0x200, 0, left, ed.y, 140, 30, nil)
		sw := ed.buttonAt("", left+150, ed.y, 64, 30, "swatch", func() {
			if c := pickColor(app.popup.hwnd, *r.v); c != "" {
				*r.v = c
				ic.Preset = "Custom"
				rebuild()
			}
		})
		buttons[sw].color = hexColor(*r.v)
		he := ed.editAt(*r.v, left+224, ed.y, 110, 30, 0, func(t string) {
			if c, ok := validHex(t); ok && c != *r.v {
				*r.v = c
				ic.Preset = "Custom"
				app.later(rebuild)
			}
		})
		call(pSendMessageW, he, EM_SETLIMITTEXT, 7, 0)
		ed.y += 36
	}
}

// ---------- System ----------

func settingsSystem(ed *Editor, ws *Settings) {
	ed.caption("Deck")
	ed.box(deckStatusText(), 30)
	ed.caption("Board")
	b := app.board
	desc := "No board connected"
	if app.deckState == DeckMissing && app.cfg.Settings.LastBoard != nil {
		b = app.cfg.Settings.LastBoard.Info(ws.BoardPicks)
		ed.note("Not connected right now. This is the last board the app saw.", 1)
	}
	if b.Model.Name != "" {
		parts := []string{b.Model.Name, b.Model.Chip}
		if b.Model.Connector != "" {
			parts = append(parts, b.Model.Connector)
		}
		if b.CircuitPy != "" {
			parts = append(parts, "CircuitPython "+b.CircuitPy)
		}
		if b.Firmware != "" {
			parts = append(parts, b.Firmware)
		}
		desc = strings.Join(parts, "  ·  ")
	}
	ed.box(desc, 34)
	if b.Model.Name != "" {
		var rows []string
		if b.Model.ID != "" {
			rows = append(rows, "Board ID: "+b.Model.ID)
		}
		if b.UID != "" {
			rows = append(rows, "Serial: "+b.UID)
		}
		if b.Picked {
			rows = append(rows, "Chosen by you")
		} else if b.Detected {
			rows = append(rows, "Detected automatically")
		}
		ed.note(strings.Join(rows, "     "), 1)
	}
	if b.UID != "" {
		names := []string{"Auto-detect"}
		sel := 0
		cur := ws.BoardPicks[b.UID]
		for i, m := range PickableBoards {
			names = append(names, m.Name)
			if m.ID == cur {
				sel = i + 1
			}
		}
		uid := b.UID
		ed.create("STATIC", "This board is", SS_LEFT|0x200, 0, ed.x, ed.y, 120, 30, nil)
		ed.comboAt(ed.x+130, ed.y, ed.w-130, names, sel, false, func(i int, _ string) {
			if ws.BoardPicks == nil {
				ws.BoardPicks = map[string]string{}
			}
			if i <= 0 {
				delete(ws.BoardPicks, uid)
			} else {
				ws.BoardPicks[uid] = PickableBoards[i-1].ID
			}
		})
		ed.y += 40
		ed.note("A USB-C Pico clone running the regular Pico software looks exactly like a Pico to the PC. Pick it here and the app remembers this board.", 2)
	}
	ed.y += 4
	ed.caption("This app")
	ed.note(fmt.Sprintf("%s %s  ·  installed in %s", AppName, AppVersion, installDir()), 1)
	ed.buttonAt("Help", ed.x, ed.y, 100, 32, "normal", showHelp)
	ed.buttonAt("Open settings folder", ed.x+110, ed.y, 190, 32, "normal", func() { shellOpen(ConfigDir(), "") })
	ed.buttonAt("License", ed.x+310, ed.y, 100, 32, "normal", func() { shellOpen("https://brokenv0lt.github.io/voltage-deck/LICENSE.txt", "") })
	ed.y += 40
	ed.buttonAt("Copy diagnostics", ed.x, ed.y, 170, 32, "normal", copyDiagnostics)
	ed.y += 44
	if linkUp() {
		ed.note("The deck talks to this app directly, so hold and double-tap work. With the app closed, page 1 of your active profile still works as plain keys.", 2)
	} else {
		ed.note("The deck sends hidden key codes (Ctrl+Alt+Shift+F13…F24) that no game uses. This app catches them and runs what you set, so keep it running in the tray.", 2)
	}
}

// ---------- Sounds ----------

func settingsSounds(ed *Editor, ws *Settings) {
	ed.caption("Sound board output")
	outs := append([]string{"Windows default"}, SoundOutputs()...)
	sel := 0
	if ws.SoundOutput != "" {
		if i := indexOf(outs, ws.SoundOutput); i > 0 {
			sel = i
		} else {
			outs = append(outs, ws.SoundOutput+" (not connected)")
			sel = len(outs) - 1
		}
	}
	ed.combo(outs, sel, false, func(i int, t string) {
		switch {
		case i <= 0:
			ws.SoundOutput = ""
		case strings.HasSuffix(t, " (not connected)"):
		default:
			ws.SoundOutput = t
		}
	})
	ed.note("Sound keys play here unless a key picks its own output. Choose a virtual audio cable (for example VB-Audio Cable) to send clips to OBS or Discord without hearing them twice; add that cable as an Audio Input in OBS.", 3)
	ed.caption("Make a sound board")
	ed.note("Page ··· → New sound board page lets you pick up to 11 clips at once. Each becomes a key, and K12 stops all sounds.", 2)
	ed.buttonAt("Stop all sounds", ed.x, ed.y, 170, 32, "normal", func() { go stopEverySound() })
	ed.y += 44
}
