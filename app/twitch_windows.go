//go:build windows

package main

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
)

var (
	twitch       *Twitch
	twitchSignIn *TwitchDeviceCode // a sign-in waiting for approval
	twitchStatus string
)

// startTwitch loads the saved (encrypted) sign-in.
func startTwitch() {
	st := &app.cfg.Settings
	var tok *TwitchToken
	if st.TwitchAuth != "" {
		var t TwitchToken
		if raw := unprotectString(st.TwitchAuth); raw != "" && json.Unmarshal([]byte(raw), &t) == nil && t.Refresh != "" {
			tok = &t
		}
	}
	twitch = NewTwitch(st.TwitchClientID, tok)
	twitch.OnTokens = func(t *TwitchToken) { app.later(func() { saveTwitchTokens(t) }) }
}

func saveTwitchTokens(t *TwitchToken) {
	st := &app.cfg.Settings
	st.TwitchAuth = ""
	if t != nil {
		b, _ := json.Marshal(t)
		st.TwitchAuth = protectString(string(b))
		if st.TwitchAuth == "" {
			app.toast("Couldn't store the Twitch sign-in safely, so it's kept only until the app closes.", true)
		}
	}
	app.save()
}

func twitchReady() bool { return twitch != nil && twitch.SignedIn() }

func twitchSignOut() {
	twitchSignIn = nil
	if twitch != nil {
		twitch.SignOut()
		twitch.SetClientID(app.cfg.Settings.TwitchClientID)
	}
	app.cfg.Settings.TwitchAuth = ""
}

func runTwitch(a *Action) error {
	if twitch == nil || !twitch.SignedIn() {
		return errors.New("Twitch isn't signed in — Settings → Streaming → Twitch (beta)")
	}
	switch a.Type {
	case "twitch_clip":
		return twitch.Clip()
	case "twitch_marker":
		return twitch.Marker(a.Text)
	case "twitch_ad":
		return twitch.Ad(a.Secs)
	case "twitch_chat":
		return twitch.Chat(a.Text)
	}
	return nil
}

func settingsTwitch(ed *Editor, ws *Settings, rebuildNow func()) {
	pp := app.popup
	rebuild := func() { // safe to call later: only rebuilds if this Settings window is still open
		if app.popup != nil && app.popup == pp {
			rebuildNow()
		}
	}
	ed.note("Beta. Lets keys make clips, drop stream markers, run ads and post chat messages. The app talks only to twitch.tv, and your sign-in is stored encrypted for your Windows account.", 3)
	ed.caption("1. Your Twitch app's Client ID")
	ed.note("At dev.twitch.tv → Your Console → Register Your Application: any name, OAuth Redirect URL http://localhost, Client Type Public. Paste its Client ID here.", 3)
	ed.edit(ws.TwitchClientID, false, 30, 0, func(s string) { ws.TwitchClientID = strings.ToLower(strings.TrimSpace(s)) })
	ed.buttonAt("Open the Twitch console", ed.x, ed.y, 210, 30, "normal", func() { shellOpen("https://dev.twitch.tv/console/apps", "") })
	ed.y += 44

	ed.caption("2. Sign in")
	switch {
	case twitchReady():
		login := twitch.Login()
		ed.box("✓ Signed in as "+orDefault2(login, "you"), 30)
		ed.buttonAt("Sign out", ed.x, ed.y, 120, 30, "normal", func() {
			twitchSignOut()
			app.save()
			rebuild()
		})
		ed.y += 42
	case twitchSignIn != nil:
		ed.box("Enter code  "+twitchSignIn.UserCode+"  on twitch.tv/activate", 34)
		ed.buttonAt("Open twitch.tv/activate", ed.x, ed.y, 210, 30, "primary", func() { shellOpen(twitchSignIn.URI, "") })
		ed.buttonAt("Cancel", ed.x+220, ed.y, 100, 30, "normal", func() { twitchSignIn = nil; rebuild() })
		ed.y += 42
		ed.note(orDefault2(twitchStatus, "Waiting for you to approve…"), 1)
	default:
		ed.buttonAt("Sign in with Twitch", ed.x, ed.y, 190, 32, "primary", func() {
			id := ws.TwitchClientID
			if !ValidTwitchClientID(id) {
				twitchStatus = "That Client ID doesn't look right — copy it again from the Twitch console."
				rebuild()
				return
			}
			app.cfg.Settings.TwitchClientID = id
			twitch.SetClientID(id)
			twitchStatus = ""
			go func() {
				d, err := twitch.StartSignIn()
				app.later(func() {
					if err != nil {
						twitchStatus = err.Error()
					} else {
						twitchSignIn = d
						shellOpen(d.URI, "")
						go pollTwitchSignIn(d, rebuild)
					}
					rebuild()
				})
			}()
		})
		ed.y += 44
		if twitchStatus != "" {
			ed.note(twitchStatus, 2)
		}
	}
	ed.note("Clips and markers need you to be live. Ads need Affiliate or Partner. Chat messages are sent as you.", 2)
}

func pollTwitchSignIn(d *TwitchDeviceCode, rebuild func()) {
	end := time.Now().Add(time.Duration(d.ExpiresIn) * time.Second)
	if d.ExpiresIn <= 0 || d.ExpiresIn > 1800 {
		end = time.Now().Add(10 * time.Minute)
	}
	for time.Now().Before(end) {
		time.Sleep(time.Duration(d.Interval) * time.Second)
		cur := make(chan bool, 1)
		app.later(func() { cur <- twitchSignIn == d })
		if !<-cur {
			return // cancelled or replaced
		}
		err := twitch.PollSignIn(d)
		if errors.Is(err, ErrTwitchPending) {
			continue
		}
		app.later(func() {
			twitchSignIn = nil
			if err != nil {
				twitchStatus = err.Error()
			} else {
				twitchStatus = ""
				app.toast("Signed in to Twitch.", false)
			}
			rebuild()
		})
		return
	}
	app.later(func() {
		if twitchSignIn == d {
			twitchSignIn, twitchStatus = nil, "The code expired — click Sign in again."
			rebuild()
		}
	})
}
