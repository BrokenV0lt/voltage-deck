package main

// Twitch actions (beta): clip, stream marker, ad break and chat message.
// Sign-in uses Twitch's device code flow for public apps: the app shows a short code, you approve it on
// twitch.tv, and no client secret is needed. Only id.twitch.tv and api.twitch.tv are ever contacted.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	twitchIDHost  = "id.twitch.tv"
	twitchAPIHost = "api.twitch.tv"
	TwitchScopes  = "clips:edit channel:manage:broadcast channel:edit:commercial user:write:chat"
	TwitchChatMax = 500
	TwitchMarkMax = 140
)

var twitchClientRe = regexp.MustCompile(`^[a-z0-9]{10,64}$`)

// ValidTwitchClientID checks the shape of a Client ID from the Twitch developer console.
func ValidTwitchClientID(s string) bool { return twitchClientRe.MatchString(s) }

// TwitchToken is what's kept (encrypted) after signing in.
type TwitchToken struct {
	Access  string    `json:"access"`
	Refresh string    `json:"refresh"`
	Expires time.Time `json:"expires"`
	UserID  string    `json:"user_id"`
	Login   string    `json:"login"`
}

type Twitch struct {
	mu       sync.Mutex // guards Tok and ClientID; never held during network calls
	refresh  sync.Mutex // one refresh at a time
	ClientID string
	Tok      *TwitchToken
	OnTokens func(*TwitchToken) // called after a refresh so the new tokens get saved
	http     *http.Client
	idBase   string // overridable in tests
	apiBase  string
}

func NewTwitch(clientID string, tok *TwitchToken) *Twitch {
	t := &Twitch{ClientID: clientID, Tok: tok, idBase: "https://" + twitchIDHost, apiBase: "https://" + twitchAPIHost}
	t.http = &http.Client{
		Timeout: 15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return errors.New("twitch: unexpected redirect")
		},
	}
	return t
}

func (t *Twitch) SignedIn() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.Tok != nil && t.Tok.Refresh != "" && t.Tok.UserID != ""
}

// ---------- sign-in (device code flow) ----------

type TwitchDeviceCode struct {
	DeviceCode string `json:"device_code"`
	UserCode   string `json:"user_code"`
	URI        string `json:"verification_uri"`
	ExpiresIn  int    `json:"expires_in"`
	Interval   int    `json:"interval"`
}

func (t *Twitch) postForm(u string, v url.Values) (int, []byte, error) {
	resp, err := t.http.PostForm(u, v)
	if err != nil {
		return 0, nil, errors.New("couldn't reach Twitch")
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	return resp.StatusCode, b, nil
}

func (t *Twitch) StartSignIn() (*TwitchDeviceCode, error) {
	cid := t.clientID()
	if !ValidTwitchClientID(cid) {
		return nil, errors.New("enter your Twitch Client ID first")
	}
	code, b, err := t.postForm(t.idBase+"/oauth2/device", url.Values{"client_id": {cid}, "scopes": {TwitchScopes}})
	if err != nil {
		return nil, err
	}
	if code != 200 {
		return nil, fmt.Errorf("Twitch said no (%d) — check the Client ID and that the app is set to Public", code)
	}
	var d TwitchDeviceCode
	if json.Unmarshal(b, &d) != nil || d.DeviceCode == "" || d.UserCode == "" {
		return nil, errors.New("Twitch sent an unexpected answer")
	}
	if !strings.HasPrefix(d.URI, "https://www.twitch.tv/") && !strings.HasPrefix(d.URI, "https://twitch.tv/") {
		d.URI = "https://www.twitch.tv/activate"
	}
	if d.Interval < 1 || d.Interval > 30 {
		d.Interval = 5
	}
	return &d, nil
}

var ErrTwitchPending = errors.New("waiting for you to approve on twitch.tv")

type twitchTokenReply struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	Expires int    `json:"expires_in"`
	Message string `json:"message"`
}

// PollSignIn checks once whether the code was approved. It returns ErrTwitchPending until it is.
func (t *Twitch) PollSignIn(d *TwitchDeviceCode) error {
	code, b, err := t.postForm(t.idBase+"/oauth2/token", url.Values{
		"client_id": {t.clientID()}, "scopes": {TwitchScopes}, "device_code": {d.DeviceCode},
		"grant_type": {"urn:ietf:params:oauth:grant-type:device_code"},
	})
	if err != nil {
		return err
	}
	var r twitchTokenReply
	json.Unmarshal(b, &r)
	if code == 400 && strings.Contains(r.Message, "authorization_pending") {
		return ErrTwitchPending
	}
	if code != 200 || r.Access == "" || r.Refresh == "" {
		if r.Message != "" {
			return errors.New("Twitch: " + short(r.Message, 80))
		}
		return fmt.Errorf("sign-in failed (%d)", code)
	}
	tok := &TwitchToken{Access: r.Access, Refresh: r.Refresh, Expires: time.Now().Add(time.Duration(r.Expires) * time.Second)}
	if err := t.fillUser(tok); err != nil {
		return err
	}
	t.mu.Lock()
	t.Tok = tok
	t.mu.Unlock()
	if t.OnTokens != nil {
		t.OnTokens(tok)
	}
	return nil
}

func (t *Twitch) fillUser(tok *TwitchToken) error {
	req, _ := http.NewRequest("GET", t.apiBase+"/helix/users", nil)
	req.Header.Set("Authorization", "Bearer "+tok.Access)
	req.Header.Set("Client-Id", t.clientID())
	resp, err := t.http.Do(req)
	if err != nil {
		return errors.New("couldn't reach Twitch")
	}
	defer resp.Body.Close()
	var v struct {
		Data []struct {
			ID    string `json:"id"`
			Login string `json:"login"`
		} `json:"data"`
	}
	json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&v)
	if resp.StatusCode != 200 || len(v.Data) == 0 || v.Data[0].ID == "" {
		return errors.New("couldn't read your Twitch account")
	}
	tok.UserID, tok.Login = v.Data[0].ID, cleanToken(v.Data[0].Login, 40)
	return nil
}

func (t *Twitch) Login() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.Tok == nil {
		return ""
	}
	return t.Tok.Login
}

func (t *Twitch) SignOut() {
	t.mu.Lock()
	t.Tok = nil
	t.mu.Unlock()
}

// ---------- calls ----------

// access returns a fresh access token, refreshing it when it's about to run out.
func (t *Twitch) access() (string, string, error) {
	cur := func() (string, string, bool, error) {
		t.mu.Lock()
		defer t.mu.Unlock()
		if t.Tok == nil || t.Tok.Refresh == "" {
			return "", "", false, errors.New("sign in to Twitch in Settings → Streaming → Twitch")
		}
		return t.Tok.Access, t.Tok.UserID, time.Until(t.Tok.Expires) > 2*time.Minute, nil
	}
	a, u, fresh, err := cur()
	if err != nil || fresh {
		return a, u, err
	}
	t.refresh.Lock()
	defer t.refresh.Unlock()
	if a, u, fresh, err = cur(); err != nil || fresh { // another call refreshed it meanwhile
		return a, u, err
	}
	if err := t.doRefresh(); err != nil {
		return "", "", err
	}
	a, u, _, err = cur()
	return a, u, err
}

func (t *Twitch) clientID() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.ClientID
}

// SetClientID changes the Client ID (a sign-in belongs to one Client ID, so it signs out).
func (t *Twitch) SetClientID(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if id != t.ClientID {
		t.Tok = nil
	}
	t.ClientID = id
}

func (t *Twitch) doRefresh() error {
	t.mu.Lock()
	rt, cid := "", t.ClientID
	if t.Tok != nil {
		rt = t.Tok.Refresh
	}
	t.mu.Unlock()
	code, b, err := t.postForm(t.idBase+"/oauth2/token", url.Values{
		"client_id": {cid}, "grant_type": {"refresh_token"}, "refresh_token": {rt},
	})
	if err != nil {
		return err
	}
	var r twitchTokenReply
	json.Unmarshal(b, &r)
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.Tok == nil || t.Tok.Refresh != rt {
		return errors.New("the Twitch sign-in changed — try again")
	}
	if code != 200 || r.Access == "" {
		if code == 400 || code == 401 {
			t.Tok = nil // refresh tokens are single-use and can be revoked: sign in again
			if t.OnTokens != nil {
				go t.OnTokens(nil)
			}
			return errors.New("Twitch sign-in expired — sign in again in Settings")
		}
		return fmt.Errorf("couldn't refresh the Twitch sign-in (%d)", code)
	}
	t.Tok.Access, t.Tok.Expires = r.Access, time.Now().Add(time.Duration(r.Expires)*time.Second)
	if r.Refresh != "" {
		t.Tok.Refresh = r.Refresh
	}
	if t.OnTokens != nil {
		c := *t.Tok
		go t.OnTokens(&c)
	}
	return nil
}

func (t *Twitch) helix(method, path string, body any) (int, []byte, error) {
	tokStr, _, err := t.access()
	if err != nil {
		return 0, nil, err
	}
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, t.apiBase+path, rd)
	req.Header.Set("Authorization", "Bearer "+tokStr)
	req.Header.Set("Client-Id", t.clientID())
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := t.http.Do(req)
	if err != nil {
		return 0, nil, errors.New("couldn't reach Twitch")
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode == 401 {
		t.mu.Lock()
		if t.Tok != nil {
			t.Tok.Expires = time.Time{} // force a refresh next time
		}
		t.mu.Unlock()
	}
	return resp.StatusCode, b, nil
}

func twitchErr(code int, b []byte, what string) error {
	var v struct {
		Message string `json:"message"`
	}
	json.Unmarshal(b, &v)
	msg := short(v.Message, 90)
	switch code {
	case 401:
		return fmt.Errorf("Twitch: %s — sign in again in Settings", orDefault2(msg, "not allowed"))
	case 404:
		return fmt.Errorf("Twitch: %s (are you live?)", orDefault2(msg, what+" failed"))
	case 429:
		return fmt.Errorf("Twitch: %s", orDefault2(msg, "too soon, try again in a moment"))
	}
	return fmt.Errorf("Twitch: %s", orDefault2(msg, fmt.Sprintf("%s failed (%d)", what, code)))
}

func (t *Twitch) Clip() error {
	_, uid, err := t.access()
	if err != nil {
		return err
	}
	code, b, err := t.helix("POST", "/helix/clips?broadcaster_id="+url.QueryEscape(uid), nil)
	if err != nil {
		return err
	}
	if code != 202 && code != 200 {
		return twitchErr(code, b, "clip")
	}
	return nil
}

func (t *Twitch) Marker(desc string) error {
	_, uid, err := t.access()
	if err != nil {
		return err
	}
	body := map[string]string{"user_id": uid}
	if d := strings.TrimSpace(desc); d != "" {
		body["description"] = truncRunes(d, TwitchMarkMax)
	}
	code, b, err := t.helix("POST", "/helix/streams/markers", body)
	if err != nil {
		return err
	}
	if code != 200 {
		return twitchErr(code, b, "marker")
	}
	return nil
}

func (t *Twitch) Ad(secs int) error {
	_, uid, err := t.access()
	if err != nil {
		return err
	}
	code, b, err := t.helix("POST", "/helix/channels/commercial", map[string]any{"broadcaster_id": uid, "length": AdLength(secs)})
	if err != nil {
		return err
	}
	if code != 200 {
		return twitchErr(code, b, "ad break")
	}
	return nil
}

func (t *Twitch) Chat(msg string) error {
	msg = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(msg, "\r", " "), "\n", " "))
	if msg == "" {
		return errors.New("the chat message is empty")
	}
	_, uid, err := t.access()
	if err != nil {
		return err
	}
	code, b, err := t.helix("POST", "/helix/chat/messages", map[string]string{
		"broadcaster_id": uid, "sender_id": uid, "message": truncRunes(msg, TwitchChatMax),
	})
	if err != nil {
		return err
	}
	if code != 200 {
		return twitchErr(code, b, "chat message")
	}
	var v struct {
		Data []struct {
			Sent bool `json:"is_sent"`
			Drop *struct {
				Message string `json:"message"`
			} `json:"drop_reason"`
		} `json:"data"`
	}
	json.Unmarshal(b, &v)
	if len(v.Data) > 0 && !v.Data[0].Sent {
		if v.Data[0].Drop != nil && v.Data[0].Drop.Message != "" {
			return errors.New("Twitch didn't post it: " + short(v.Data[0].Drop.Message, 80))
		}
		return errors.New("Twitch didn't post the message")
	}
	return nil
}

// AdLength snaps a requested ad length to the lengths Twitch offers.
func AdLength(s int) int {
	for _, l := range []int{30, 60, 90, 120, 150, 180} {
		if s <= l {
			return l
		}
	}
	return 180
}

func truncRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}
