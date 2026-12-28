//go:build windows

package main

import (
	"fmt"
	"strings"
)

// Updates for the Voltage Screen's own software, shown the same way as updates of the app: a badge at the top,
// a tray message, a window with what's new and the progress, and a page in Settings with the version history.
// The software itself comes with the app.

// screenUI is the open page or window that shows the screen's state, refreshed while things happen.
var screenUI struct {
	pop     *Popup
	box     uintptr
	shows   string // state it was built for
	text    func() string
	rebuild func() // nil = only the text changes
	badge   string
	told    string // version the tray message was shown for
}

func screenShow(box uintptr, rebuild func(), text func() string) {
	st, have, _ := screenUpdateState()
	u := &screenUI
	u.pop, u.box, u.shows, u.text, u.rebuild = app.popup, box, st+have, text, rebuild
}

// screenUITick shows what changed. Runs on the UI thread.
func screenUITick() {
	u := &screenUI
	if b := screenBadge(); b != u.badge {
		u.badge = b
		call(pInvalidateRect, app.hwnd, 0, 0)
	}
	if _, _, next := screenUpdateState(); screenUpdateReady() && u.told != next && app.cfg.Settings.Notifications {
		u.told = next
		balloon("Voltage Screen update "+next, "Open the app and click the screen badge at the top to install it.")
	}
	if u.pop == nil || app.popup != u.pop || u.box == 0 || call(pIsWindow, u.box) == 0 {
		return
	}
	if st, have, _ := screenUpdateState(); u.rebuild != nil && st+have != u.shows {
		u.rebuild()
		return
	}
	if t := u.text(); t != getText(u.box) {
		setText(u.box, t)
	}
}

// screenUpdateReady says the connected screen has older software, and the user wants to hear about it.
func screenUpdateReady() bool {
	st, _, next := screenUpdateState()
	s := &app.cfg.Settings
	return st == "new" && !s.ScreenNoNews && s.ScreenSkip != next
}

// screenBadge is the text at the top of the app ("" = none).
func screenBadge() string {
	st, _, next := screenUpdateState()
	if st == "busy" {
		screen.mu.Lock()
		defer screen.mu.Unlock()
		return fmt.Sprintf("Screen %d%%", screen.pct)
	}
	if screenUpdateReady() {
		return "Update screen " + next
	}
	return ""
}

func screenFailed() string {
	screen.mu.Lock()
	defer screen.mu.Unlock()
	return screen.failed
}

// showScreenUpdatePopup is the "Update available" window, for the screen.
func showScreenUpdatePopup() {
	st, have, next := screenUpdateState()
	if st == "" {
		app.toast("Connect the screen first.", false)
		return
	}
	if st == "usb" {
		app.toast("This screen has very old software. Plug it in with a USB cable to update it.", false)
		return
	}
	started := st == "busy" // opened again while it's running
	title, okText := "Screen update available", "Update now"
	switch st {
	case "same":
		title, okText = "Install the screen software again", "Install"
	case "cable":
		title, okText = "Install the screen software", "Install"
	case "busy":
		title, okText = "Updating the screen", ""
	}
	text := func() string {
		now, _, _ := screenUpdateState()
		switch {
		case now == "busy":
			return screenStatus()
		case started && screenFailed() != "":
			return "Update failed. " + screenFailed()
		case started:
			return "Done. The screen restarts by itself."
		case st == "cable":
			return "Takes about a minute."
		}
		screen.mu.Lock()
		defer screen.mu.Unlock()
		if screen.wired {
			return "Takes about a minute."
		}
		return "Takes a few minutes over Bluetooth, quicker over USB."
	}
	build := func(ed *Editor) {
		switch st {
		case "new":
			ed.note(fmt.Sprintf("Screen software %s is ready. Your screen has %s. Its pairing, colors and settings are kept.", next, have), 2)
		case "same":
			ed.note(fmt.Sprintf("Your screen already has the newest software (%s). This puts it on again. Its pairing, colors and settings are kept.", have), 2)
		case "cable":
			ed.note(fmt.Sprintf("This puts screen software %s on the plugged-in board, replacing what's on it. A screen you already use keeps its pairing and colors.", next), 2)
		default:
			ed.note(fmt.Sprintf("Screen software %s is on its way. You can close this window, it carries on.", next), 2)
		}
		ed.caption("What's new")
		ed.edit(ScreenNews(have), true, 190, ES_READONLY, nil)
		box := ed.box(text(), 30)
		screenShow(box, nil, text)
		if st == "new" {
			ed.buttonAt("Skip this version", 22, 440-54, 150, 34, "normal", func() {
				if now, _, _ := screenUpdateState(); started || now == "busy" {
					return
				}
				app.cfg.Settings.ScreenSkip = next
				app.save()
				closePopup()
				screenUITick()
			})
		}
	}
	nextCloseText = "Close"
	openPopup(title, 560, 440, okText, build, func() bool {
		now, _, _ := screenUpdateState()
		if now == "busy" {
			return false
		}
		if started && screenFailed() == "" {
			return true // it's done
		}
		if app.dirty {
			app.saveDraft()
		}
		switch now {
		case "new", "same":
			started = true
			screenStartUpdate()
		case "cable":
			if st != "cable" { // that's not what the window said
				setText(screenUI.box, "The screen stopped answering. Close this and try again.")
				return false
			}
			started = true
			screenStartInstall()
		default:
			setText(screenUI.box, "The screen isn't connected any more.")
		}
		return false // the window stays open to show the progress
	})
}

// settingsScreenUpdates is Settings → Deck → Screen updates, the same as System → Updates for the app.
func settingsScreenUpdates(ed *Editor, ws *Settings, rebuild func()) {
	st, have, next := screenUpdateState()
	ed.caption("Version")
	mine := "Newest screen software: " + next
	if have != "" {
		mine = "Your screen has " + have + ". The newest is " + next + "."
	}
	ed.note(mine, 1)
	ed.y += 4
	ed.caption("Status")
	appFirst := st != "new" && st != "cable" && st != "busy" && app.update != nil
	text := func() string {
		switch now, _, _ := screenUpdateState(); {
		case !app.cfg.Settings.Screen:
			return "Turn the screen on first, under Screen (beta)"
		case now == "new":
			return "Version " + next + " is ready to install."
		case appFirst:
			return "Voltage Deck " + app.update.Version + " is out. Screen updates come with the app."
		case now == "same" && lastUpdateErr != "":
			return "Couldn't check: " + lastUpdateErr
		case now == "same" && !lastUpdateCheck.IsZero():
			return "You're up to date (checked " + lastUpdateCheck.Format("Jan 2, 3:04 PM") + ")."
		case now == "same":
			return "You're up to date."
		case now == "usb":
			return "Very old software. Plug the screen in with a USB cable."
		}
		return screenStatus()
	}
	box := ed.box(text(), 34)
	screenShow(box, rebuild, text)
	switch {
	case st == "new":
		ed.buttonAt("See what's new and update", ed.x, ed.y, 240, 32, "primary", showScreenUpdatePopup)
	case st == "cable":
		ed.buttonAt("Install "+next+" over USB", ed.x, ed.y, 240, 32, "primary", showScreenUpdatePopup)
	case st == "busy":
		ed.buttonAt("Show progress", ed.x, ed.y, 150, 32, "normal", showScreenUpdatePopup)
	case appFirst:
		ed.buttonAt("Update the app first", ed.x, ed.y, 200, 32, "primary", showUpdatePopup)
	default:
		if UpdateURL != "" {
			ed.buttonAt("Check now", ed.x, ed.y, 130, 32, "normal", func() {
				setText(box, "Checking…")
				pop := app.popup
				go func() {
					checkForUpdate(true)
					app.uiDo(func() {
						if app.popup != nil && app.popup == pop {
							rebuild()
						}
					})
				}()
			})
		}
		if st == "same" {
			ed.buttonAt("Install again", ed.x+140, ed.y, 130, 32, "normal", showScreenUpdatePopup)
		}
	}
	ed.y += 46
	ed.toggleAt("Tell me when the screen has an update", ed.x, ed.y, 340, !ws.ScreenNoNews, func(on bool) { ws.ScreenNoNews = !on })
	ed.y += 44
	ed.note("New screen software comes with the app. When your screen has an older version you'll see it at the top of the app and in the tray.", 2)
	if strings.TrimSpace(ws.ScreenSkip) != "" {
		ed.buttonAt("Stop skipping "+ws.ScreenSkip, ed.x, ed.y, 220, 30, "normal", func() { ws.ScreenSkip = ""; rebuild() })
		ed.y += 40
	}
	ed.caption("Version history")
	ed.edit(historyText(ScreenHistory, have), true, max(120, 620-ed.y-90), ES_READONLY, nil)
}
