//go:build windows

package main

import (
	"time"
)

// The guided "Set up deck" screen. It follows the deck as it's plugged in, gets CircuitPython,
// gets the Voltage Deck firmware and restarts as a plain keyboard, refreshing itself as the deck changes.

var (
	setupPopup *Popup
	setupBusy  bool      // a file dialog or a copy is running: don't rebuild under it
	setupDone  time.Time // when setup last copied the firmware (to show "restarting…")
	setupMsg   string    // result of the last action, shown under the steps
)

func setupDeckFlow() {
	app.refreshBoard()
	setupMsg = ""
	nextCloseText = "Close"
	setupPopup = openPopup("Set up deck", 600, 560, "", buildSetup, nil)
}

// setupRefresh is called by the status timer when the deck changes.
func setupRefresh() {
	if setupPopup != nil && app.popup == setupPopup && !setupBusy {
		rebuildPopup(nil)
	}
}

func buildSetup(ed *Editor) {
	s, hidden := app.deckState, app.deckHidden
	restarting := !setupDone.IsZero() && time.Since(setupDone) < 20*time.Second && !(s == DeckReady && hidden)

	// which step we're on: 0 plug in, 1 CircuitPython, 2 firmware, 3 done
	cur := 0
	switch s {
	case DeckInstallMode:
		cur = 1
	case DeckNeedsSetup:
		cur = 2
	case DeckReady:
		cur = 3
	}
	if restarting {
		cur = 3
	}
	steps := []string{"Plug in the deck", "Install firmware", "Copy the Voltage Deck files (CircuitPython only)", "Done: works as a keyboard"}
	for i, t := range steps {
		mark, style := "○", "nav"
		switch {
		case i < cur:
			mark = "✓"
		case i == cur:
			mark, style = "▶", "toggle"
		}
		h := ed.buttonAt(mark+"   "+t, ed.x, ed.y+i*40, ed.w, 34, style, nil)
		buttons[h].on = i == cur
	}
	ed.y += 4*40 + 14

	switch cur {
	case 0:
		ed.caption("Plug it in")
		ed.note("• Use a USB cable that carries data (some charge-only cables don't).\n• Set it up before? Its drive is hidden on purpose — this screen finds it anyway.\n• Brand-new board? Hold its BOOTSEL button while plugging it in.\nThis screen moves on by itself when the deck shows up.", 4)
	case 1:
		ed.caption("Recommended: Voltage firmware " + VoltageFirmwareVersion + " (beta)")
		ed.note("Built into this app — no download. Faster, no drive at all, and it unlocks hold and double-tap keys. The deck still works as plain keys when the app isn't running.", 3)
		ed.buttonAt("Install Voltage firmware", ed.x, ed.y, 230, 34, "primary", func() {
			_, boot, label := scanDrives()
			if boot == "" {
				setupMsg = "The board left setup mode. Hold BOOTSEL, plug it in again and retry."
			} else if err := installVoltageTo(boot, label); err != nil {
				setupMsg = "Couldn't install: " + err.Error()
			} else {
				setupMsg = ""
				setupDone = time.Now()
				app.toast("Installing Voltage firmware… the deck restarts by itself.", false)
			}
			rebuildPopup(nil)
		})
		ed.y += 50
		ed.caption("Or: CircuitPython (" + app.board.Model.Chip + " board)")
		page := app.board.Model.Page
		ed.buttonAt("1. Get CircuitPython", ed.x, ed.y, 190, 32, "primary", func() {
			shellOpen("https://circuitpython.org/board/"+page+"/", "")
		})
		ed.buttonAt("2. Install the downloaded .uf2…", ed.x+200, ed.y, 250, 32, "normal", func() {
			setupBusy = true
			defer func() { setupBusy = false }()
			f := fileDialog(app.popup.hwnd, false, "Choose the CircuitPython .uf2 file", "Firmware (*.uf2)|*.uf2", "", "")
			if f == "" {
				return
			}
			_, boot, _ := scanDrives()
			if boot == "" {
				setupMsg = "The board left setup mode. Hold BOOTSEL, plug it in again and retry."
			} else if err := installUF2(boot, f); err != nil {
				setupMsg = "Couldn't install: " + err.Error()
			} else {
				setupMsg = "Installing… the board restarts with CircuitPython, then this screen moves on."
			}
			rebuildPopup(nil)
		})
		ed.y += 46
		ed.note("Download the .uf2 file from the page that opens, then pick it with button 2.", 1)
	case 2:
		ed.caption("Copy the Voltage Deck firmware")
		ed.note("This copies the firmware, your key codes and a startup file onto the deck. Any other firmware on it is kept as a backup file. Afterwards the deck restarts once and its drive disappears.", 3)
		ed.buttonAt("Set up deck", ed.x, ed.y, 160, 34, "primary", runSetupCopy)
		ed.buttonAt("Switch to Voltage firmware (beta)", ed.x+172, ed.y, 270, 34, "normal", runSwitchToVoltage)
		ed.y += 48
	case 3:
		if restarting {
			ed.caption("Restarting…")
			ed.note("The deck is restarting. Its drive goes away and it comes back as a keyboard named \"Voltage Deck\".", 2)
		} else {
			ed.caption("All set")
			ed.note("Your deck shows up in Windows Settings → Bluetooth & devices as \"Voltage Deck\" and plugs in with the normal Windows sound — no drive pops up.", 2)
			if linkUp() {
				fw := linkInfo()
				ed.note("Running Voltage firmware "+fw.Version()+" on "+fw.Chip+". Hold and double-tap keys work.", 1)
				label := "Reinstall firmware"
				if firmwareOutdated() {
					label = "Update firmware to " + VoltageFirmwareVersion
				}
				if fwBusy == "" {
					ed.buttonAt(label, ed.x, ed.y, 230, 32, "primary", func() {
						fwBusy = "Updating firmware…"
						setupMsg = fwBusy
						rebuildPopup(nil)
						updateVoltageFirmware(fwDone)
					})
					ed.y += 44
				}
			} else {
				ed.note("Running CircuitPython. To update it, or to switch to the faster Voltage firmware: unplug the deck, hold K1 (the top-left key) while plugging it back in, then open this screen.", 2)
			}
			if !hidden {
				ed.buttonAt("Copy firmware again", ed.x, ed.y, 190, 32, "normal", runSetupCopy)
				ed.y += 44
			}
		}
	}
	if setupMsg != "" {
		ed.box(setupMsg, 34)
	}
}

func runSetupCopy() {
	snap := pollDeck(nil)
	if snap.Drive == "" || snap.Hidden || snap.State == DeckInstallMode {
		setupMsg = "Can't see the deck's drive — hold K1 while plugging it in, then try again."
		rebuildPopup(nil)
		return
	}
	labels := []string{}
	for _, k := range app.prof().Pages[0].Keys {
		labels = append(labels, k.Label)
	}
	setupBusy = true
	err := setupDeck(snap.Drive, labels)
	setupBusy = false
	if err != nil {
		setupMsg = "Couldn't write to the deck: " + err.Error()
	} else {
		setupMsg = ""
		setupDone = time.Now()
		app.toast("Deck set up! It restarts once and shows up in Windows as \"Voltage Deck\".", false)
	}
	app.refreshBoard()
	rebuildPopup(nil)
	call(pInvalidateRect, app.hwnd, 0, 0)
}

// runSwitchToVoltage moves a CircuitPython deck (drive showing) to Voltage firmware.
func runSwitchToVoltage() {
	snap := pollDeck(nil)
	if snap.Drive == "" || snap.Hidden || snap.State == DeckInstallMode {
		setupMsg = "Can't see the deck's drive — hold K1 while plugging it in, then try again."
		rebuildPopup(nil)
		return
	}
	fwBusy = "Restarting the deck into its installer…"
	setupMsg = fwBusy
	setupBusy = true
	rebuildPopup(nil)
	switchFromCircuitPython(snap.Drive, fwDone)
}

func fwDone(err error) {
	fwBusy = ""
	setupBusy = false
	if err != nil {
		setupMsg = "Couldn't install the firmware: " + err.Error()
	} else {
		setupMsg = ""
		setupDone = time.Now()
		app.toast("Voltage firmware installed. The deck restarts and connects by itself.", false)
	}
	app.refreshBoard()
	if setupPopup != nil && app.popup == setupPopup {
		rebuildPopup(nil)
	}
}
