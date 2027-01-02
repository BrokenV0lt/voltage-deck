//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const shareProgID = "VoltageDeck.Profile"

// shareProfile saves the current profile as a .voltagedeck file someone else can import.
func shareProfile() {
	p := app.prof()
	withSounds := true
	hasSounds := false
	eachAction(p, func(_ string, a *Action) { hasSounds = hasSounds || (a.Type == "sound" && a.Path != "") })
	openPopup("Share profile", 520, 300, "Save file…", func(ed *Editor) {
		ed.note(fmt.Sprintf("Saves \"%s\" (%d pages) as one file. Send it to anyone with Voltage Deck; they open it or use More → Import profiles. Your OBS password and Twitch sign-in are never included.", p.Name, len(p.Pages)), 3)
		if hasSounds {
			ed.toggleAt("Include the sound files its keys play (WAV/MP3, up to 24 MB)", ed.x, ed.y, ed.w, withSounds, func(on bool) { withSounds = on })
			ed.y += 40
		}
		ed.note("Programs and websites stay in the file as they are, and the person importing sees a list of them first.", 2)
	}, func() bool {
		name := strings.Map(func(r rune) rune {
			if strings.ContainsRune(`\/:*?"<>|`, r) || r < 32 {
				return '_'
			}
			return r
		}, p.Name)
		f := fileDialog(app.hwnd, true, "Share profile", "Voltage Deck profile (*.voltagedeck)|*.voltagedeck", "voltagedeck", name+ShareExt)
		if f == "" {
			return false
		}
		b, sum, err := BuildShare(p, withSounds && hasSounds, func(path string) ([]byte, error) {
			if st, err := os.Stat(path); err != nil || st.Size() > ShareMaxSound {
				return nil, fmt.Errorf("skip")
			}
			return os.ReadFile(path)
		})
		if err != nil {
			app.toast("Couldn't share it: "+err.Error(), true)
			return false
		}
		if err := os.WriteFile(f, b, 0o644); err != nil {
			app.toast("Couldn't save: "+err.Error(), true)
			return false
		}
		msg := "Saved " + base(f)
		if sum.Sounds > 0 {
			msg += fmt.Sprintf(" with %d sound(s)", sum.Sounds)
		}
		if sum.MissingSounds > 0 {
			msg += fmt.Sprintf(". %d sound key(s) point to files that weren't included", sum.MissingSounds)
		}
		app.toast(msg+".", sum.MissingSounds > 0)
		shellOpen(filepath.Dir(f), "")
		return true
	})
}

// importShareFile shows what a .voltagedeck file holds and adds it after a confirm.
func importShareFile(path string) {
	st, err := os.Stat(path)
	if err != nil || st.Size() > ShareMaxFile {
		app.toast("Import failed: that file is missing or too big.", true)
		return
	}
	b, err := os.ReadFile(path)
	if err != nil {
		app.toast("Import failed: "+err.Error(), true)
		return
	}
	p, sounds, sum, err := ParseShare(b)
	if err != nil {
		app.toast("Import failed: "+err.Error()+".", true)
		return
	}
	var t strings.Builder
	fmt.Fprintf(&t, "Add the profile \"%s\": %d page(s)", sum.Name, sum.Pages)
	if sum.Sounds > 0 {
		fmt.Fprintf(&t, " and %d sound file(s)", sum.Sounds)
	}
	t.WriteString(".")
	if sum.MissingSounds > 0 {
		fmt.Fprintf(&t, "\n\n%d sound key(s) need their sound files picked again.", sum.MissingSounds)
	}
	if len(sum.Risky) > 0 {
		t.WriteString("\n\nCheck these keys first. Only add profiles from people you trust:")
		for i, r := range sum.Risky {
			if i == 8 {
				fmt.Fprintf(&t, "\n• …and %d more", len(sum.Risky)-8)
				break
			}
			t.WriteString("\n• " + r)
		}
	}
	confirm("Import profile", t.String(), "Add profile", func() {
		if len(app.cfg.Profiles) >= 50 {
			app.toast("You already have 50 profiles, the most the app keeps. Delete some first.", true)
			return
		}
		if len(sounds) > 0 {
			dir := filepath.Join(ConfigDir(), "sounds", fmt.Sprintf("%d", time.Now().UnixNano()))
			if err := os.MkdirAll(dir, 0o755); err == nil {
				if err := SaveShareSounds(p, sounds, dir, func(path string, b []byte) error { return os.WriteFile(path, b, 0o644) }); err != nil {
					app.toast("Some sounds couldn't be saved: "+err.Error(), true)
				}
			}
		}
		p.Name = uniqueProfileName(p.Name)
		app.cfg.Profiles = append(app.cfg.Profiles, p)
		app.cfg.Normalize()
		app.save()
		refreshProfileCombo()
		app.gotoProfile(len(app.cfg.Profiles)-1, true)
		app.toast("Added the profile \""+p.Name+"\".", false)
	})
}

// registerShareType lets a double-click on a .voltagedeck file open it in Voltage Deck (this user only).
func registerShareType(exe string) {
	set := func(key, name, val string) {
		var hk uintptr
		if call(pRegCreateKeyExW, HKEY_CURRENT_USER, wptr(`Software\Classes\`+key), 0, 0, 0, 0x20006, 0, uintptr(unsafe.Pointer(&hk)), 0) != 0 {
			return
		}
		defer call(pRegCloseKey, hk)
		regSetString(hk, name, val)
	}
	set(ShareExt, "", shareProgID)
	set(shareProgID, "", "Voltage Deck profile")
	set(shareProgID+`\DefaultIcon`, "", `"`+exe+`",0`)
	set(shareProgID+`\shell\open\command`, "", `"`+exe+`" --import "%1"`)
	call(pSHChangeNotify, 0x08000000, 0, 0, 0)
}

func unregisterShareType() {
	call(pRegDeleteTreeW, HKEY_CURRENT_USER, wptr(`Software\Classes\`+shareProgID))
	call(pRegDeleteTreeW, HKEY_CURRENT_USER, wptr(`Software\Classes\`+ShareExt))
}

// ---------- handing a file to the running app ----------

type copyDataStruct struct {
	Data uintptr
	Len  uint32
	Ptr  uintptr
}

const copyDataImport = 0x56444931 // "VDI1"

// sendImportToRunning passes a file path to an already-running Voltage Deck.
func sendImportToRunning(w uintptr, path string) {
	u, err := syscall.UTF16FromString(path)
	if err != nil {
		return
	}
	cd := copyDataStruct{Data: copyDataImport, Len: uint32(len(u) * 2), Ptr: uintptr(unsafe.Pointer(&u[0]))}
	call(pSendMessageW, w, 0x004A /*WM_COPYDATA*/, 0, uintptr(unsafe.Pointer(&cd)))
}

// onCopyData receives a path from sendImportToRunning.
func onCopyData(lp uintptr) uintptr {
	cd := (*copyDataStruct)(unsafe.Pointer(lp))
	if cd == nil || cd.Data != copyDataImport && cd.Data != copyDataRunKey || cd.Len < 2 || cd.Len > 4096 || cd.Ptr == 0 {
		return 0
	}
	u := unsafe.Slice((*uint16)(unsafe.Pointer(cd.Ptr)), cd.Len/2)
	path := syscall.UTF16ToString(u)
	if cd.Data == copyDataRunKey {
		return onRunKey(path)
	}
	if !strings.EqualFold(filepath.Ext(path), ShareExt) {
		return 0
	}
	app.later(func() {
		showMain()
		importShareFile(path)
	})
	return 1
}
