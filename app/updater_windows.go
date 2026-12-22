//go:build windows

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

var (
	lastUpdateCheck time.Time
	lastUpdateErr   string
	balloonedFor    string
	updating        bool
)

func startUpdateChecks() {
	if UpdateURL == "" {
		return
	}
	go func() {
		time.Sleep(8 * time.Second)
		for {
			if app.cfg.Settings.CheckUpdates {
				checkForUpdate(false)
			}
			time.Sleep(6 * time.Hour)
		}
	}()
}

func checkForUpdate(manual bool) {
	info, err := fetchUpdateInfo()
	if err == nil {
		err = CheckUpdateInfo(info)
	}
	app.uiDo(func() {
		lastUpdateCheck = time.Now()
		lastUpdateErr = ""
		if err != nil {
			lastUpdateErr = err.Error()
		}
	})
	if err != nil {
		return
	}
	if CompareVersions(info.Version, AppVersion) <= 0 {
		app.uiDo(func() { app.update = nil; call(pInvalidateRect, app.hwnd, 0, 0) })
		return
	}
	if !manual && strings.EqualFold(info.Version, app.cfg.Settings.SkippedVersion) {
		return
	}
	app.uiDo(func() {
		app.update = info
		call(pInvalidateRect, app.hwnd, 0, 0)
		if balloonedFor != info.Version && app.cfg.Settings.Notifications {
			balloonedFor = info.Version
			balloon(AppName+" "+info.Version+" is available", "Open the app and click the update badge at the top to install it.")
		}
	})
}

// safeClient refuses plain HTTP and redirects to hosts that aren't on the update allowlist.
func safeClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) > 5 || !AllowedUpdateURL(req.URL.String()) {
			return errors.New("redirected to an untrusted address")
		}
		return nil
	}}
}

func fetchUpdateInfo() (*UpdateInfo, error) {
	if !AllowedUpdateURL(UpdateURL) {
		return nil, errors.New("the update address isn't trusted")
	}
	c := safeClient(20 * time.Second)
	req, _ := http.NewRequest("GET", UpdateURL, nil)
	req.Header.Set("User-Agent", "VoltageDeck/"+AppVersion)
	req.Header.Set("Accept", "application/vnd.github+json, application/json")
	resp, err := c.Do(req)
	if err != nil {
		return nil, errors.New("no internet connection, or the update server didn't answer")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("update server answered %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	return parseRelease(b)
}

func showUpdatePopup() {
	u := app.update
	if u == nil {
		app.toast("You're up to date.", false)
		return
	}
	var status uintptr
	var build func(ed *Editor)
	build = func(ed *Editor) {
		ed.note(fmt.Sprintf("%s %s is ready — you have %s. Your profiles, keys and settings are kept.", AppName, u.Version, AppVersion), 2)
		ed.caption("What's new")
		notes := strings.ReplaceAll(strings.ReplaceAll(orDefault2(strings.TrimSpace(u.Notes), "Bug fixes and improvements."), "\r\n", "\n"), "\n", "\r\n")
		ed.edit(notes, true, 210, ES_READONLY, nil)
		status = ed.box("", 30)
		ed.buttonAt("Skip this version", 22, 460-54, 150, 34, "normal", func() {
			app.cfg.Settings.SkippedVersion = u.Version
			app.save()
			app.update = nil
			closePopup()
		})
	}
	openPopup("Update available", 560, 460, "Update now", build, func() bool {
		if updating {
			return false
		}
		updating = true
		setText(status, "Downloading…")
		go func() {
			err := installUpdate(u, func(msg string) {
				app.uiDo(func() {
					if app.popup != nil {
						setText(status, msg)
					}
				})
			})
			updating = false
			if err != nil {
				app.uiDo(func() {
					if app.popup != nil {
						setText(status, "Update failed: "+err.Error())
					}
				})
			}
		}()
		return false // the window stays open to show progress
	})
}

type progressWriter struct {
	total, done int64
	last        time.Time
	report      func(string)
}

func (p *progressWriter) Write(b []byte) (int, error) {
	p.done += int64(len(b))
	if time.Since(p.last) > 150*time.Millisecond {
		p.last = time.Now()
		if p.total > 0 {
			p.report(fmt.Sprintf("Downloading… %d%%", p.done*100/p.total))
		} else {
			p.report(fmt.Sprintf("Downloading… %.1f MB", float64(p.done)/1e6))
		}
	}
	return len(b), nil
}

// installUpdate downloads the new exe next to this one, swaps them, and restarts into the new version.
func installUpdate(u *UpdateInfo, report func(string)) error {
	if err := CheckUpdateInfo(u); err != nil {
		return err
	}
	exe := exePath()
	tmp := exe + ".new"
	c := safeClient(10 * time.Minute)
	req, _ := http.NewRequest("GET", u.URL, nil)
	req.Header.Set("User-Agent", "VoltageDeck/"+AppVersion)
	resp, err := c.Do(req)
	if err != nil {
		return errors.New("couldn't download it — check your internet connection")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("download failed (%d)", resp.StatusCode)
	}
	f, err := os.Create(tmp)
	if err != nil {
		return openInBrowserInstead(u, "this folder can't be written to")
	}
	h := sha256.New()
	pw := &progressWriter{total: resp.ContentLength, report: report}
	_, err = io.Copy(io.MultiWriter(f, h, pw), io.LimitReader(resp.Body, 200<<20))
	f.Close()
	if err != nil {
		os.Remove(tmp)
		return errors.New("the download was interrupted")
	}
	if !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), strings.TrimSpace(u.SHA256)) {
		os.Remove(tmp)
		return errors.New("the download didn't match its checksum, so it wasn't installed")
	}
	head := make([]byte, 2)
	if g, e := os.Open(tmp); e == nil {
		g.Read(head)
		g.Close()
	}
	if string(head) != "MZ" {
		os.Remove(tmp)
		return errors.New("the download isn't a Windows program")
	}
	report("Installing…")
	old := exe + ".old"
	os.Remove(old)
	if err := os.Rename(exe, old); err != nil {
		os.Remove(tmp)
		return openInBrowserInstead(u, "the app file is locked")
	}
	if err := os.Rename(tmp, exe); err != nil {
		os.Rename(old, exe)
		return openInBrowserInstead(u, "the new version couldn't be put in place")
	}
	report("Restarting…")
	app.uiDo(func() {
		if app.dirty {
			app.saveDraft() // never lose an edit to an update
		}
		app.save()
		shellOpen(exe, "--updated")
		app.popup = nil
		call(pDestroyWindow, app.hwnd)
	})
	return nil
}

func openInBrowserInstead(u *UpdateInfo, why string) error {
	app.uiDo(func() { shellOpen(u.URL, "") })
	return errors.New(why + " — the new version opened in your browser to download instead")
}

func cleanupAfterUpdate() {
	exe := exePath()
	os.Remove(exe + ".old")
	os.Remove(exe + ".new")
}
