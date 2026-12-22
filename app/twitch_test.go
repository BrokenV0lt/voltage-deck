package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestTwitchFlow(t *testing.T) {
	polls, refreshes := 0, 0
	var lastChat map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		switch r.URL.Path {
		case "/oauth2/device":
			if r.Form.Get("client_id") != "abcdefghij12" || r.Form.Get("scopes") != TwitchScopes {
				w.WriteHeader(400)
				return
			}
			io.WriteString(w, `{"device_code":"dc","user_code":"ABCD","verification_uri":"https://evil.example/x","expires_in":600,"interval":1}`)
		case "/oauth2/token":
			switch r.Form.Get("grant_type") {
			case "urn:ietf:params:oauth:grant-type:device_code":
				polls++
				if polls < 2 {
					w.WriteHeader(400)
					io.WriteString(w, `{"status":400,"message":"authorization_pending"}`)
					return
				}
				io.WriteString(w, `{"access_token":"a1","refresh_token":"r1","expires_in":1}`)
			case "refresh_token":
				refreshes++
				if r.Form.Get("refresh_token") != "r1" || r.Form.Get("client_secret") != "" {
					w.WriteHeader(400)
					return
				}
				io.WriteString(w, `{"access_token":"a2","refresh_token":"r2","expires_in":14400}`)
			}
		case "/helix/users":
			if r.Header.Get("Client-Id") != "abcdefghij12" {
				w.WriteHeader(401)
				return
			}
			io.WriteString(w, `{"data":[{"id":"42","login":"brokenv0lt"}]}`)
		case "/helix/clips":
			if r.URL.Query().Get("broadcaster_id") != "42" || r.Header.Get("Authorization") != "Bearer a2" {
				w.WriteHeader(401)
				return
			}
			w.WriteHeader(202)
			io.WriteString(w, `{"data":[{"id":"c"}]}`)
		case "/helix/chat/messages":
			json.NewDecoder(r.Body).Decode(&lastChat)
			io.WriteString(w, `{"data":[{"message_id":"m","is_sent":true}]}`)
		case "/helix/streams/markers":
			w.WriteHeader(404)
			io.WriteString(w, `{"message":"user is not live"}`)
		case "/helix/channels/commercial":
			var v map[string]any
			json.NewDecoder(r.Body).Decode(&v)
			if v["length"].(float64) != 90 {
				w.WriteHeader(400)
				return
			}
			io.WriteString(w, `{"data":[{"length":90}]}`)
		}
	}))
	defer srv.Close()

	tw := NewTwitch("abcdefghij12", nil)
	tw.idBase, tw.apiBase = srv.URL, srv.URL
	var saved atomic.Int32
	tw.OnTokens = func(*TwitchToken) { saved.Add(1) }
	if err := tw.Clip(); err == nil {
		t.Fatal("clip without sign-in should fail")
	}
	d, err := tw.StartSignIn()
	if err != nil {
		t.Fatal(err)
	}
	if d.URI != "https://www.twitch.tv/activate" {
		t.Fatal("a non-Twitch verification link must be replaced:", d.URI)
	}
	if err := tw.PollSignIn(d); err != ErrTwitchPending {
		t.Fatal("want pending, got", err)
	}
	if err := tw.PollSignIn(d); err != nil {
		t.Fatal(err)
	}
	if !tw.SignedIn() || tw.Tok.UserID != "42" || tw.Tok.Login != "brokenv0lt" {
		t.Fatalf("bad sign-in %+v", tw.Tok)
	}
	// token expires in 1 s: the next call must refresh (no client secret) and use the new token
	if err := tw.Clip(); err != nil {
		t.Fatal(err)
	}
	if refreshes != 1 || tw.Tok.Refresh != "r2" {
		t.Fatal("refresh didn't happen", refreshes, tw.Tok.Refresh)
	}
	if err := tw.Chat("hi\nthere " + strings.Repeat("x", 600)); err != nil {
		t.Fatal(err)
	}
	if lastChat["broadcaster_id"] != "42" || lastChat["sender_id"] != "42" || len([]rune(lastChat["message"])) != TwitchChatMax || strings.Contains(lastChat["message"], "\n") {
		t.Fatalf("bad chat body %+v", lastChat)
	}
	if err := tw.Chat("   "); err == nil {
		t.Fatal("empty chat should fail")
	}
	if err := tw.Marker("x"); err == nil || !strings.Contains(err.Error(), "not live") {
		t.Fatal("marker error should say not live:", err)
	}
	if err := tw.Ad(75); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if saved.Load() < 2 {
		t.Fatal("tokens should be handed back for saving", saved.Load())
	}
	if NewTwitch("x", nil).http.CheckRedirect(nil, nil) == nil {
		t.Fatal("redirects must be refused")
	}
	for _, c := range []struct{ in, out int }{{0, 30}, {31, 60}, {180, 180}, {999, 180}} {
		if AdLength(c.in) != c.out {
			t.Fatal("AdLength", c)
		}
	}
	if ValidTwitchClientID("ABC") || ValidTwitchClientID("abc def ghijk") || !ValidTwitchClientID("abcdefghij12") {
		t.Fatal("client id check")
	}
}

func TestGestureKeysAndSecrets(t *testing.T) {
	c := DefaultConfig()
	k := c.Profiles[0].Pages[0].Keys[0]
	k.Hold = &Action{Type: "launch", Path: "calc.exe"}
	k.Double = &Action{Type: "none"}
	c.Settings.TwitchClientID = "  ABCDEFGHIJ12 "
	c.Settings.TwitchAuth = "secret-blob"
	c.Normalize()
	if k.Double != nil {
		t.Fatal("an empty double-tap should be removed")
	}
	if c.Settings.TwitchClientID != "abcdefghij12" {
		t.Fatal("client id not cleaned:", c.Settings.TwitchClientID)
	}
	cl := k.Clone()
	cl.Hold.Path = "x"
	if k.Hold.Path != "calc.exe" {
		t.Fatal("Clone must deep-copy Hold")
	}
	if k.ActionFor(GestureHold) != k.Hold || k.ActionFor(GestureTap) != k.Action {
		t.Fatal("ActionFor")
	}
	if riskyKeys(c.Profiles) < 1 {
		t.Fatal("a risky hold action must count for the import warning")
	}
	b, err := BackupBytes(c)
	if err != nil || strings.Contains(string(b), "secret-blob") {
		t.Fatal("backups must not carry the Twitch sign-in")
	}
	bk := DefaultConfig()
	bk.Settings.TwitchAuth = "from-backup"
	r := RestoreKeepingSecrets(bk, c)
	if r.Settings.TwitchAuth != "secret-blob" {
		t.Fatal("restore must keep this PC's sign-in")
	}
	raw, _ := json.Marshal(c)
	var back Config
	json.Unmarshal(raw, &back)
	if back.Profiles[0].Pages[0].Keys[0].Hold == nil {
		t.Fatal("hold must survive save/load")
	}
	b2 := BoardFromFirmware(FirmwareInfo{Major: 2, Chip: "RP2350", UID: "E66118604B1F2A2B", Board: "pico2"}, nil)
	if b2.Model.ID != "raspberry_pi_pico2" || b2.Firmware != "Voltage 2.0" || !b2.Detected {
		t.Fatalf("BoardFromFirmware %+v", b2)
	}
}

func TestTwitchNoLockDuringRefresh(t *testing.T) {
	block := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-block
		io.WriteString(w, `{"access_token":"a2","refresh_token":"r2","expires_in":14400}`)
	}))
	defer srv.Close()
	tw := NewTwitch("abcdefghij12", &TwitchToken{Access: "a1", Refresh: "r1", UserID: "42"})
	tw.idBase, tw.apiBase = srv.URL, srv.URL
	go tw.access()
	time.Sleep(100 * time.Millisecond)
	done := make(chan bool)
	go func() { tw.SignedIn(); tw.Login(); done <- true }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("SignedIn blocked while a refresh was in flight")
	}
	close(block)
}
