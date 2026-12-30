package main

import (
	"bufio"
	"bytes"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// --- fake OBS WebSocket v5 server ---
func fakeOBS(t *testing.T, password string, got chan map[string]any) (int, func()) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				br := bufio.NewReader(c)
				req, err := http.ReadRequest(br)
				if err != nil {
					return
				}
				h := sha1.Sum([]byte(req.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
				c.Write([]byte("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " +
					base64.StdEncoding.EncodeToString(h[:]) + "\r\n\r\n"))
				send := func(v any) { b, _ := json.Marshal(v); srvWrite(c, b) }
				salt, chal := "SALT123", "CHAL456"
				send(map[string]any{"op": 0, "d": map[string]any{"rpcVersion": 1, "authentication": map[string]any{"salt": salt, "challenge": chal}}})
				m, err := wsRead(br, c, &sync.Mutex{})
				if err != nil {
					return
				}
				var id struct {
					D struct {
						Auth string `json:"authentication"`
					} `json:"d"`
				}
				json.Unmarshal(m, &id)
				if id.D.Auth != OBSAuth(password, salt, chal) {
					srvClose(c)
					return
				}
				send(map[string]any{"op": 2, "d": map[string]any{"negotiatedRpcVersion": 1}})
				for {
					m, err := wsRead(br, c, &sync.Mutex{})
					if err != nil {
						return
					}
					var r struct {
						D map[string]any `json:"d"`
					}
					json.Unmarshal(m, &r)
					got <- r.D
					resp := map[string]any{"requestType": r.D["requestType"], "requestId": r.D["requestId"], "requestStatus": map[string]any{"result": true, "code": 100}}
					switch r.D["requestType"] {
					case "GetSceneList":
						resp["responseData"] = map[string]any{"scenes": []any{
							map[string]any{"sceneName": "Ending", "sceneIndex": 0}, map[string]any{"sceneName": "BRB", "sceneIndex": 1},
							map[string]any{"sceneName": "Gameplay", "sceneIndex": 2}, map[string]any{"sceneName": "Starting Soon", "sceneIndex": 3}}}
					case "GetSceneItemId":
						resp["responseData"] = map[string]any{"sceneItemId": 7}
					case "GetSceneItemEnabled":
						resp["responseData"] = map[string]any{"sceneItemEnabled": true}
					}
					send(map[string]any{"op": 7, "d": resp})
				}
			}(c)
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, func() { ln.Close() }
}

func srvWrite(c net.Conn, p []byte) { // server frames are unmasked
	h := []byte{0x81}
	if len(p) < 126 {
		h = append(h, byte(len(p)))
	} else {
		h = append(h, 126, byte(len(p)>>8), byte(len(p)))
	}
	c.Write(append(h, p...))
}
func srvClose(c net.Conn) { c.Write([]byte{0x88, 0}) }

func TestOBSClient(t *testing.T) {
	got := make(chan map[string]any, 20)
	port, stop := fakeOBS(t, "hunter2", got)
	defer stop()
	o := NewOBS()
	o.Start("127.0.0.1", port, "hunter2")
	defer o.Stop()
	deadline := time.Now().Add(3 * time.Second)
	for !o.Connected() && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if !o.Connected() {
		t.Fatalf("not connected: %s", o.LastError())
	}
	sc := o.Scenes()
	if strings.Join(sc, ",") != "Starting Soon,Gameplay,BRB,Ending" {
		t.Fatalf("scene order: %v", sc)
	}
	<-got
	cases := []struct {
		a    *Action
		want string
	}{
		{&Action{Type: "obs_scene", Scene: "BRB"}, "SetCurrentProgramScene"},
		{&Action{Type: "obs_mute", Input: "Mic/Aux", Mode: "toggle"}, "ToggleInputMute"},
		{&Action{Type: "obs_mute", Input: "Mic/Aux", Mode: "mute"}, "SetInputMute"},
		{&Action{Type: "obs_stream", Mode: "toggle"}, "ToggleStream"},
		{&Action{Type: "obs_stream", Mode: "start"}, "StartStream"},
		{&Action{Type: "obs_record", Mode: "stop"}, "StopRecord"},
		{&Action{Type: "obs_record"}, "ToggleRecord"},
		{&Action{Type: "obs_replay"}, "SaveReplayBuffer"},
	}
	for _, c := range cases {
		if err := o.RunAction(c.a); err != nil {
			t.Fatal(err)
		}
		r := <-got
		if r["requestType"] != c.want {
			t.Fatalf("%v sent %v, want %s", c.a, r["requestType"], c.want)
		}
	}
	// source toggle: id lookup, read state, then set the opposite
	if err := o.RunAction(&Action{Type: "obs_source", Scene: "Gameplay", Source: "Chat", Mode: "toggle"}); err != nil {
		t.Fatal(err)
	}
	<-got
	<-got
	r := <-got
	rd := r["requestData"].(map[string]any)
	if r["requestType"] != "SetSceneItemEnabled" || rd["sceneItemEnabled"] != false || rd["sceneItemId"].(float64) != 7 {
		t.Fatalf("source toggle wrong: %v", r)
	}
}

func TestOBSWrongPassword(t *testing.T) {
	got := make(chan map[string]any, 5)
	port, stop := fakeOBS(t, "right", got)
	defer stop()
	o := NewOBS()
	o.Start("127.0.0.1", port, "wrong")
	defer o.Stop()
	time.Sleep(600 * time.Millisecond)
	if o.Connected() || !strings.Contains(o.LastError(), "password") {
		t.Fatalf("expected password error, got connected=%v err=%q", o.Connected(), o.LastError())
	}
}

func TestConfigRoundTripAndDeckJSON(t *testing.T) {
	c := DefaultConfig()
	c.Profiles[0].Pages[0].Keys[4].Action = &Action{Type: "toggle", A: &Action{Type: "obs_mute", Input: "Mic/Aux", Mode: "mute"}, B: &Action{Type: "obs_mute", Input: "Mic/Aux", Mode: "unmute"}}
	p := filepath.Join(t.TempDir(), "x", "config.json")
	if err := SaveConfig(p, c); err != nil {
		t.Fatal(err)
	}
	c2, err := LoadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	if c2.Profiles[0].Pages[0].Keys[4].Action.B.Mode != "unmute" || len(c2.Profiles[0].Pages) != 2 {
		t.Fatal("round trip lost data")
	}
	// broken/partial config gets repaired
	os.WriteFile(p, []byte(`{"profiles":[{"name":"x","pages":[{"keys":[{"label":"A"}]}]}]}`), 0o644)
	c3, err := LoadConfig(p)
	if err != nil || len(c3.Profiles[0].Pages[0].Keys) != 12 || c3.Profiles[0].Pages[0].Keys[11].Action.Type != "none" || c3.Settings.OBSPort != 4455 {
		t.Fatalf("normalize failed: %v", err)
	}
	b := DeckKeysJSON([]string{"START"})
	if !IsPCModeKeysJSON(b) {
		t.Fatal("deck json not recognised")
	}
	var v struct {
		Pages []struct {
			Keys []struct {
				Action Action `json:"action"`
			} `json:"keys"`
		} `json:"pages"`
	}
	json.Unmarshal(b, &v)
	if len(v.Pages[0].Keys) != 12 || strings.Join(v.Pages[0].Keys[11].Action.Keys, "+") != "CTRL+ALT+SHIFT+F24" {
		t.Fatalf("deck mapping wrong: %+v", v.Pages[0].Keys[11])
	}
	for _, at := range ActionTypes {
		a := NewAction(at.ID)
		_ = Summary(a)
	}
}

func TestVersionsAndReleases(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{{"1.1.0", "1.0.0", 1}, {"v1.2", "1.2.0", 0}, {"1.9.0", "1.10.0", -1}, {"2.0", "1.99.99", 1}}
	for _, c := range cases {
		if got := CompareVersions(c.a, c.b); got != c.want {
			t.Fatalf("CompareVersions(%q,%q)=%d want %d", c.a, c.b, got, c.want)
		}
	}
	gh := `{"tag_name":"v1.2.0","body":"New stuff","assets":[{"name":"notes.txt","browser_download_url":"x"},{"name":"Voltage.Deck.exe","browser_download_url":"https://e/x.exe","digest":"sha256:abc"}]}`
	u, err := parseRelease([]byte(gh))
	if err != nil || u.Version != "1.2.0" || u.URL != "https://e/x.exe" || u.SHA256 != "abc" || u.Notes != "New stuff" {
		t.Fatalf("github parse: %+v %v", u, err)
	}
	u, err = parseRelease([]byte(`{"version":"1.3.0","url":"https://e/y.exe","notes":"n"}`))
	if err != nil || u.Version != "1.3.0" || u.URL != "https://e/y.exe" {
		t.Fatalf("manifest parse: %+v %v", u, err)
	}
	if _, err := parseRelease([]byte(`{"tag_name":"v2","assets":[]}`)); err == nil {
		t.Fatal("expected error for release without exe")
	}
}

func TestMigrationDefaults(t *testing.T) {
	c := &Config{Version: 1, Profiles: DefaultConfig().Profiles}
	c.Normalize()
	s := c.Settings
	if c.Version != 2 || !s.FlashKeys || !s.Notifications || !s.CheckUpdates || s.DeckName == "" || s.Theme.Accent == "" {
		t.Fatalf("1.0 config not upgraded: %+v", s)
	}
	if PresetTheme("brokenv0lt").Accent != "#ff2a4d" {
		t.Fatal("preset lookup")
	}
}

func TestGearRaster(t *testing.T) {
	m := rasterize(gearPolys, 24, 24)
	center := m[12*24+12] // the hole in the middle is empty
	ring := m[12*24+9]    // the ring around it is filled
	corner := m[0]
	if center > 40 || ring < 200 || corner != 0 {
		t.Fatalf("center=%d ring=%d corner=%d", center, ring, corner)
	}
}

func TestShortcutValidation(t *testing.T) {
	others := map[string][]string{"next": {"CTRL", "ALT", "RIGHT"}}
	cases := []struct {
		keys []string
		ok   bool
	}{
		{[]string{"A"}, false},
		{[]string{"F9"}, true},
		{[]string{"CTRL", "ALT", "1"}, true},
		{[]string{"CTRL", "ALT", "SHIFT", "F15"}, false},
		{[]string{"CTRL", "ALT", "SHIFT", "F5"}, true},
		{[]string{"ALT", "CTRL", "RIGHT"}, false},
		{[]string{"CTRL"}, false},
	}
	for _, c := range cases {
		if got := ValidateShortcut(c.keys, others, "prev") == ""; got != c.ok {
			t.Fatalf("%v: ok=%v want %v", c.keys, got, c.ok)
		}
	}
	if ValidateShortcut([]string{"CTRL", "ALT", "RIGHT"}, others, "next") != "" {
		t.Fatal("re-recording the same slot should be allowed")
	}
}

func TestHostileConfigAndUpdates(t *testing.T) {
	var c Config
	if err := json.Unmarshal([]byte(`{"profiles":[null,{"name":"x","pages":[null,{"keys":[null,{"label":"A"}]}]}],"activeProfile":7}`), &c); err != nil {
		t.Fatal(err)
	}
	c.Normalize()
	if len(c.Profiles) != 1 || len(c.Profiles[0].Pages) != 1 || c.Profiles[0].Pages[0].Keys[0] == nil || c.Profiles[0].Pages[0].Keys[0].Action == nil || c.ActiveProfile != 0 {
		t.Fatalf("nulls not repaired: %+v", c.Profiles)
	}
	if riskyKeys([]*Profile{{Pages: []*Page{{Keys: []*Key{{Action: &Action{Type: "multi", Steps: []*Action{{Type: "launch"}}}}}}}}}) != 1 {
		t.Fatal("nested launch not counted")
	}
	good := &UpdateInfo{Version: "1.2.0", URL: "https://brokenv0lt.github.io/voltage-deck/v.exe", SHA256: strings.Repeat("ab", 32)}
	if err := CheckUpdateInfo(good); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []UpdateInfo{
		{Version: "1.2.0", URL: "http://brokenv0lt.github.io/x.exe", SHA256: good.SHA256},
		{Version: "1.2.0", URL: "https://evil.example/x.exe", SHA256: good.SHA256},
		{Version: "1.2.0", URL: "https://brokenv0lt.github.io.evil.example/x.exe", SHA256: good.SHA256},
		{Version: "1.2.0", URL: good.URL},
		{Version: "1.2.0; rm", URL: good.URL, SHA256: good.SHA256},
	} {
		b := bad
		if CheckUpdateInfo(&b) == nil {
			t.Fatalf("accepted bad update %+v", b)
		}
	}
	for _, u := range []string{"javascript:alert(1)", "file:///C:/x.exe", "ms-settings:"} {
		if _, err := WebsiteURL(u); err == nil {
			t.Fatalf("website allowed %q", u)
		}
	}
	if u, err := WebsiteURL("dashboard.twitch.tv"); err != nil || u != "https://dashboard.twitch.tv" {
		t.Fatalf("website normalize: %q %v", u, err)
	}
}

func TestAppIcon(t *testing.T) {
	var s Settings
	s.Icon.normalize()
	if s.Icon.IsCustom() || s.Icon.Preset != "Voltage" {
		t.Fatalf("default icon should not be custom: %+v", s.Icon)
	}
	red := IconPresets[1]
	if !red.IsCustom() {
		t.Fatal("BrokenV0lt preset should be custom")
	}
	ico := BuildICO(red)
	if len(ico) < 100 || ico[2] != 1 || int(ico[4]) != len(IconSizes) {
		t.Fatalf("bad ico header % x", ico[:6])
	}
	img := RenderIcon(red, 64)
	c := img.RGBAAt(32, 40) // lower facet of the bolt is the main color
	if c.R < 200 || c.G > 120 {
		t.Fatalf("bolt color wrong: %+v", c)
	}
	if img.RGBAAt(1, 1).A > 40 { // rounded corner stays transparent
		t.Fatalf("corner not transparent: %+v", img.RGBAAt(1, 1))
	}
}

func TestBoardRecognition(t *testing.T) {
	pico2 := "Adafruit CircuitPython 9.2.1 on 2024-11-20; Raspberry Pi Pico 2 with rp2350a\nBoard ID:raspberry_pi_pico2\nUID:E6614C311B4A8C2B\nboot.py output:\n"
	b := ParseBootOut(pico2)
	if b.Model.Name != "Raspberry Pi Pico 2" || b.Model.Chip != "RP2350" || b.Model.Connector != "micro-USB" || b.CircuitPy != "9.2.1" || b.UID != "E6614C311B4A8C2B" || !b.Detected {
		t.Fatalf("pico2: %+v", b)
	}
	if b.Short() != "Pico 2" {
		t.Fatalf("short %q", b.Short())
	}
	pico := "Adafruit CircuitPython 10.2.1 on 2026-05-01; Raspberry Pi Pico with rp2040\r\nBoard ID:raspberry_pi_pico\r\nUID:AAAA\r\n"
	b = ParseBootOut(pico)
	if b.Model.Chip != "RP2040" || b.Model.Connector != "micro-USB" || b.CircuitPy != "10.2.1" {
		t.Fatalf("pico: %+v", b)
	}
	// a USB-C clone running the Pico build: the user's pick wins, remembered by UID
	b = ApplyPick(b, map[string]string{"AAAA": "usbc_rp2040_clone"})
	if b.Model.Connector != "USB-C" || !b.Picked {
		t.Fatalf("pick: %+v", b)
	}
	yd := "Adafruit CircuitPython 9.1.0 on 2024-07-10; YD-RP2040 with rp2040\nBoard ID:vcc_gnd_yd_rp2040\nUID:1\n"
	if b := ParseBootOut(yd); b.Model.Connector != "USB-C" {
		t.Fatalf("yd: %+v", b)
	}
	vp := "Adafruit CircuitPython 10.3.0 on 2027-01-10; Voltage Pico with rp2350a\nBoard ID:voltage_pico\nUID:2\n"
	if b := ParseBootOut(vp); b.Model.Name != "Voltage Pico" || b.Model.Connector != "USB-C" {
		t.Fatalf("voltage pico: %+v", b)
	}
	unk := "Adafruit CircuitPython 9.2.0 on 2024-10-28; Some Board with rp2350b\nBoard ID:some_board\nUID:3\n"
	if b := ParseBootOut(unk); b.Model.Name != "Some Board" || b.Model.Chip != "RP2350" {
		t.Fatalf("unknown: %+v", b)
	}
	if b := ParseInfoUF2("UF2 Bootloader v1.0\nModel: Raspberry Pi RP2350\nBoard-ID: RP2350\n", "RP2350"); b.Model.Chip != "RP2350" || !b.InstallMode {
		t.Fatalf("uf2 2350: %+v", b)
	}
	if b := ParseInfoUF2("UF2 Bootloader v3.0\nModel: Raspberry Pi RP2\nBoard-ID: RPI-RP2\n", "RPI-RP2"); b.Model.Chip != "RP2040" {
		t.Fatalf("uf2 2040: %+v", b)
	}
	if !IsBootloaderVolume("rpi-rp2") || IsBootloaderVolume("CIRCUITPY") {
		t.Fatal("volume labels")
	}
}

func TestBoardInputCleaning(t *testing.T) {
	evil := "Adafruit CircuitPython 9.2.1\"><script> on x; " + strings.Repeat("A", 500) + "\x07 with rp2040\nBoard ID:../../etc/passwd?x=1\nUID:" + strings.Repeat("F", 300) + "\n"
	b := ParseBootOut(evil)
	if len(b.UID) > 32 || len(b.RawName) > 64 || strings.ContainsAny(b.Model.ID, "/?=") || strings.ContainsAny(b.CircuitPy, "\"<>") {
		t.Fatalf("not cleaned: %+v", b)
	}
	sb := SaveBoard(ParseBootOut("Adafruit CircuitPython 9.2.1 on 2024-11-20; Raspberry Pi Pico 2 with rp2350a\nBoard ID:raspberry_pi_pico2\nUID:ABC\n"))
	if i := sb.Info(nil); i.Model.Name != "Raspberry Pi Pico 2" || i.UID != "ABC" {
		t.Fatalf("saved board: %+v", i)
	}
	if i := sb.Info(map[string]string{"ABC": "usbc_rp2350_clone"}); i.Model.Connector != "USB-C" {
		t.Fatalf("saved board pick: %+v", i)
	}
	var none *SavedBoard
	if none.Info(nil).Model.Name != "" {
		t.Fatal("nil saved board")
	}
}

func TestHistory(t *testing.T) {
	h := VersionHistory()
	if len(h) < 3 || h[0].Version != AppVersion {
		t.Fatalf("history must start with the current version %s: %+v", AppVersion, h)
	}
	if !strings.Contains(HistoryText(), "you have this") {
		t.Fatal("current version not marked")
	}
}

func TestBackups(t *testing.T) {
	dir := t.TempDir()
	c := DefaultConfig()
	c.Settings.OBSPassword, c.Settings.OBSPasswordProtected = "hunter2", "ENC"
	data, err := BackupBytes(c)
	if err != nil || strings.Contains(string(data), "hunter2") || strings.Contains(string(data), "ENC") {
		t.Fatalf("backup leaks password or failed: %v", err)
	}
	if c.Settings.OBSPassword != "hunter2" {
		t.Fatal("backup changed the live config")
	}
	day := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	for i := 0; i < 20; i++ {
		if _, err := WriteAutoBackup(dir, data, day.AddDate(0, 0, i)); err != nil {
			t.Fatal(err)
		}
	}
	if f, _ := WriteAutoBackup(dir, data, day.AddDate(0, 0, 19)); f != "" {
		t.Fatal("unchanged backup rewritten")
	}
	os.WriteFile(filepath.Join(dir, "my-notes.json"), []byte("keep me"), 0o644)
	list := ListAutoBackups(dir)
	if len(list) != autoBackupKeep || list[0].Day.Day() != 20 {
		t.Fatalf("kept %d, newest %v", len(list), list[0].Day)
	}
	if _, err := os.Stat(filepath.Join(dir, "my-notes.json")); err != nil {
		t.Fatal("deleted a file that isn't ours")
	}
	b, err := LoadBackup(list[0].Path)
	if err != nil || len(b.Profiles) == 0 {
		t.Fatalf("load: %v", err)
	}
	cur := DefaultConfig()
	cur.Settings.OBSPassword = "pw"
	cur.Settings.BoardPicks = map[string]string{"U1": "voltage_pico"}
	r := RestoreKeepingSecrets(b, cur)
	if r.Settings.OBSPassword != "pw" || r.Settings.BoardPicks["U1"] != "voltage_pico" {
		t.Fatal("restore lost this PC's password or board pick")
	}
	os.WriteFile(filepath.Join(dir, "bad.json"), []byte(`{"profiles":[]}`), 0o644)
	if _, err := LoadBackup(filepath.Join(dir, "bad.json")); err == nil {
		t.Fatal("empty backup accepted")
	}
	big := filepath.Join(dir, "big.json")
	os.WriteFile(big, make([]byte, maxBackupSize+1), 0o644)
	if _, err := LoadBackup(big); err == nil {
		t.Fatal("huge file accepted")
	}
	if !strings.Contains(backupSummary(b), "profile") {
		t.Fatal("summary")
	}
}

func TestBackupRejectsNonBackups(t *testing.T) {
	dir := t.TempDir()
	for i, s := range []string{`{}`, `{"settings":{"deckName":"x"}}`, `[1,2]`, `not json`} {
		f := filepath.Join(dir, fmt.Sprint(i, ".json"))
		os.WriteFile(f, []byte(s), 0o644)
		if _, err := LoadBackup(f); err == nil {
			t.Fatalf("%q accepted as a backup", s)
		}
	}
}

func TestModesAndTint(t *testing.T) {
	th := PresetTheme("BrokenV0lt")
	if EffectiveTheme(th, "dark") != th {
		t.Fatal("dark must keep the theme's own colors")
	}
	if l := EffectiveTheme(th, "light"); l.Bg != "#f2f3f5" || l.Accent != th.Accent {
		t.Fatalf("light: %+v", l)
	}
	tl := EffectiveTheme(th, "tinted-light")
	if h := hueOf(tl.Bg); math.Abs(h-hueOf(th.Accent)) > 3 {
		t.Fatalf("tinted light hue %v vs accent %v", h, hueOf(th.Accent))
	}
	td := EffectiveTheme(PresetTheme("Ice"), "tinted-dark")
	if r, g, b := hexRGB(td.Bg); r+g+b > 3*40 || b <= r {
		t.Fatalf("tinted dark should be a dark blue: %s", td.Bg)
	}
	for _, c := range []struct {
		mode  string
		match bool
		light bool
		want  string
	}{
		{"", false, true, "dark"}, {"light", false, false, "light"}, {"dark", true, true, "light"},
		{"light", true, false, "dark"}, {"tinted-dark", true, true, "tinted-light"}, {"tinted-light", true, false, "tinted-dark"},
		{"bogus", false, false, "dark"},
	} {
		if got := ResolveMode(c.mode, c.match, c.light); got != c.want {
			t.Errorf("ResolveMode(%q,%v,%v)=%q want %q", c.mode, c.match, c.light, got, c.want)
		}
	}
	if hslHex(0, 1, 0.5) != "#ff0000" || hslHex(120, 1, 0.5) != "#00ff00" || hslHex(240, 1, 0.25) != "#000080" {
		t.Fatal("hslHex")
	}
	if math.Abs(hueOf("#ff2a4d")-351) > 1.5 {
		t.Fatalf("hue %v", hueOf("#ff2a4d"))
	}
}

func TestKeyIconsAndClone(t *testing.T) {
	seen := map[string]bool{}
	for _, ic := range KeyIcons {
		if ic.ID == "" || seen[ic.ID] {
			t.Fatalf("bad or repeated icon id %q", ic.ID)
		}
		seen[ic.ID] = true
		m := ic.IconMask(24)
		on := 0
		for _, v := range m {
			if v > 128 {
				on++
			}
		}
		if on < 20 || on > 24*24*3/4 {
			t.Fatalf("icon %s looks empty or solid (%d px)", ic.ID, on)
		}
	}
	k := &Key{Label: "MIC", Color: "#ff2a4d", Icon: "mic", Action: &Action{Type: "hotkey", Keys: []string{"CTRL", "F5"}}}
	c := k.Clone()
	c.Action.Keys[0] = "ALT"
	c.Icon = "cam"
	if k.Action.Keys[0] != "CTRL" || k.Icon != "mic" {
		t.Fatal("Clone shares data")
	}
	cfg := DefaultConfig()
	cfg.Profiles[0].Pages[0].Keys[0].Icon = "../../evil"
	cfg.Settings.Mode = "neon"
	cfg.Normalize()
	if cfg.Profiles[0].Pages[0].Keys[0].Icon != "" || cfg.Settings.Mode != "" {
		t.Fatal("Normalize kept a bad icon or mode")
	}
}

func TestWallpaper(t *testing.T) {
	dir := t.TempDir()
	// a 200×100 picture: left half red, right half blue
	img := image.NewRGBA(image.Rect(0, 0, 200, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 200; x++ {
			c := color.RGBA{230, 30, 60, 255}
			if x >= 100 {
				c = color.RGBA{30, 90, 240, 255}
			}
			img.Set(x, y, c)
		}
	}
	src := filepath.Join(dir, "pic.png")
	f, _ := os.Create(src)
	png.Encode(f, img)
	f.Close()
	pic, err := LoadWallpaper(src)
	if err != nil || pic.Rect.Dx() != 200 {
		t.Fatalf("load: %v", err)
	}
	// too large, and not a picture
	big := filepath.Join(dir, "big.png")
	f, _ = os.Create(big)
	png.Encode(f, image.NewGray(image.Rect(0, 0, wallMaxSide+1, 1)))
	f.Close()
	if _, err := LoadWallpaper(big); err == nil {
		t.Fatal("accepted a picture wider than the limit")
	}
	bad := filepath.Join(dir, "bad.jpg")
	os.WriteFile(bad, []byte("not a picture at all"), 0o644)
	if _, err := LoadWallpaper(bad); err == nil {
		t.Fatal("accepted a non-picture")
	}
	// layouts
	fill := RenderWallpaper(pic, 100, 100, "fill", 0, color.RGBA{})
	if fill.Pix[0] < 200 || fill.Pix[len(fill.Pix)-4+2] < 200 {
		t.Fatal("fill should cover with both halves")
	}
	fit := RenderWallpaper(pic, 100, 100, "fit", 0, color.RGBA{1, 2, 3, 255})
	if fit.Pix[0] != 1 { // top-left is letterbox
		t.Fatalf("fit letterbox %v", fit.Pix[:4])
	}
	dim := RenderWallpaper(pic, 100, 100, "fill", 50, color.RGBA{})
	if d := int(dim.Pix[0]); d < 110 || d > 120 {
		t.Fatalf("dim 50%% gave %d", d)
	}
	tile := RenderWallpaper(pic, 450, 50, "tile", 0, color.RGBA{})
	if tile.Pix[(0*tile.Stride)+210*4+2] < 200 && tile.Pix[(0*tile.Stride)+210*4] < 200 {
		t.Fatal("tile")
	}
	soft := Blurred(fill, 8)
	GlassRect(fill, soft, image.Rect(10, 10, 90, 90), 12, color.RGBA{18, 20, 25, 255}, 0.5)
	if fill.Pix[0] < 200 { // outside the panel untouched
		t.Fatal("glass painted outside its rectangle")
	}
	if c := fill.Pix[50*fill.Stride+50*4]; c > 200 {
		t.Fatal("glass not applied inside")
	}
	if fill.Pix[10*fill.Stride+10*4] < 200 { // the rounded corner stays clear
		t.Fatal("corner not rounded")
	}
	a1, a2, ok := PictureColors(pic)
	if !ok || a1 == a2 {
		t.Fatalf("picture colors %v %v %v", a1, a2, ok)
	}
	if h1, h2 := hueOf(a1), hueOf(a2); !((h1 > 300 || h1 < 20) && h2 > 200 && h2 < 250) && !((h2 > 300 || h2 < 20) && h1 > 200 && h1 < 250) {
		t.Fatalf("expected red and blue, got %s (%v) and %s (%v)", a1, h1, a2, h2)
	}
	// copies live only in our folder and are cleaned up
	cfgDir := filepath.Join(dir, "cfg")
	n1, err := CopyWallpaper(src, cfgDir)
	if err != nil || !ValidWallpaperName(n1) {
		t.Fatalf("copy %q %v", n1, err)
	}
	n2, _ := CopyWallpaper(src, cfgDir)
	os.WriteFile(filepath.Join(cfgDir, "config.json"), []byte("{}"), 0o644)
	CleanupWallpapers(cfgDir, n2)
	if _, err := os.Stat(filepath.Join(cfgDir, n1)); err == nil {
		t.Fatal("old copy not removed")
	}
	if _, err := os.Stat(filepath.Join(cfgDir, "config.json")); err != nil {
		t.Fatal("removed a file that isn't a wallpaper")
	}
	if _, err := CopyWallpaper(bad, cfgDir); err == nil {
		t.Fatal("copied a non-picture")
	}
	c := DefaultConfig()
	for _, v := range []string{"../evil.jpg", `C:\Windows\x.png`, "wallpaper-1.exe", "wallpaper-12.png/../../x"} {
		c.Settings.Wallpaper = v
		c.Settings.WallDim = 500
		c.Settings.WallFit = "stretch"
		c.Normalize()
		if c.Settings.Wallpaper != "" || c.Settings.WallDim != 80 || c.Settings.WallFit != "fill" {
			t.Fatalf("Normalize kept %q / %d / %q", c.Settings.Wallpaper, c.Settings.WallDim, c.Settings.WallFit)
		}
	}
	c.Settings.Wallpaper = n2
	c.Normalize()
	if c.Settings.Wallpaper != n2 {
		t.Fatal("valid name dropped")
	}
}

func TestParseProfilesHostile(t *testing.T) {
	for _, s := range []string{`{"profiles":[null]}`, `{}`, `[]`, `nope`, `{"profiles":[]}`} {
		if _, err := ParseProfiles([]byte(s)); err == nil {
			t.Fatalf("%s accepted", s)
		}
	}
	ps, err := ParseProfiles([]byte(`{"profiles":[null,{"name":"A","pages":[null,{"name":"P","keys":[null,{"label":"X","icon":"../x","action":null}]}]}]}`))
	if err != nil || len(ps) != 1 || len(ps[0].Pages) != 1 || len(ps[0].Pages[0].Keys) != NumKeys {
		t.Fatalf("repair failed: %v %+v", err, ps)
	}
	k := ps[0].Pages[0].Keys[1]
	if k.Label != "X" || k.Icon != "" || k.Action == nil || ps[0].Pages[0].Keys[0] == nil {
		t.Fatalf("key not repaired: %+v", k)
	}
	if _, err := ParseProfiles(make([]byte, 8<<20+1)); err == nil {
		t.Fatal("huge file accepted")
	}
	c := DefaultConfig()
	c.Settings.DeckName = "Keep me"
	c.Settings.OBSPort = 4466
	c.Profiles = []*Profile{nil}
	c.Normalize()
	if c.Settings.DeckName != "Keep me" || c.Settings.OBSPort != 4466 || len(c.Profiles) == 0 {
		t.Fatal("empty profiles wiped the settings")
	}
}

func TestGestures(t *testing.T) {
	hold := map[int]bool{1: true, 3: true}
	dbl := map[int]bool{2: true, 3: true}
	g := &Gestures{HasHold: func(i int) bool { return hold[i] }, HasDouble: func(i int) bool { return dbl[i] }}
	eq := func(got []Fire, want ...Fire) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("got %v want %v", got, want)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("got %v want %v", got, want)
			}
		}
	}
	// plain key fires on press
	eq(g.Down(0, 0), Fire{0, GestureTap})
	eq(g.Up(0, 50))
	// hold key: short press = tap on release; long press = hold (by Tick), nothing on release
	eq(g.Down(1, 100))
	eq(g.Up(1, 200), Fire{1, GestureTap})
	eq(g.Down(1, 300))
	if d := g.NextDeadline(); d != 300+HoldMs {
		t.Fatalf("deadline %d", d)
	}
	eq(g.Tick(300 + HoldMs - 1))
	eq(g.Tick(300+HoldMs), Fire{1, GestureHold})
	eq(g.Up(1, 2000))
	// double key: two quick taps = double; one tap = tap after the window
	eq(g.Down(2, 3000))
	eq(g.Up(2, 3050))
	eq(g.Down(2, 3150), Fire{2, GestureDouble})
	eq(g.Up(2, 3200))
	eq(g.Tick(4000))
	eq(g.Down(2, 5000))
	eq(g.Up(2, 5050))
	eq(g.Tick(5050 + DoubleMs))
	eq(g.Tick(5050+DoubleMs+1), Fire{2, GestureTap})
	// a late second press: first tap, then a new press waiting
	eq(g.Down(2, 6000))
	eq(g.Up(2, 6040))
	eq(g.Down(2, 6040+DoubleMs+50), Fire{2, GestureTap})
	eq(g.Up(2, 6040+DoubleMs+90))
	eq(g.Tick(99999), Fire{2, GestureTap})
	// both hold and double on one key
	eq(g.Down(3, 10000))
	eq(g.Tick(10000+HoldMs), Fire{3, GestureHold})
	eq(g.Up(3, 11000))
	eq(g.Down(3, 12000))
	eq(g.Up(3, 12100))
	eq(g.Down(3, 12200), Fire{3, GestureDouble})
	eq(g.Tick(12200 + HoldMs + 10)) // the second press of a double never turns into a hold
	eq(g.Up(3, 13000))
	// a plain key that switches to a page where the same key has hold or double: the press is already spent
	for _, m := range []map[int]bool{hold, dbl} {
		g.Reset()
		eq(g.Down(4, 20000), Fire{4, GestureTap})
		m[4] = true // the page changed while the finger is still down
		if d := g.NextDeadline(); d != 0 {
			t.Fatalf("spent press still waiting: %d", d)
		}
		eq(g.Tick(20000 + HoldMs + 1))
		eq(g.Up(4, 20600))
		eq(g.Tick(30000))
		delete(m, 4)
	}
	// and the other way: a hold key whose page changes to a plain key still fires its tap once
	g.Reset()
	eq(g.Down(1, 40000))
	hold[1] = false
	eq(g.Up(1, 40100), Fire{1, GestureTap})
	hold[1] = true
	g.Reset()
	// release without press, bad keys
	eq(g.Up(5, 1))
	eq(g.Down(-1, 1))
	eq(g.Down(NumKeys, 1))
	g.Reset()
	if g.NextDeadline() != 0 {
		t.Fatal("reset")
	}
}

func TestVDLink(t *testing.T) {
	r := make([]byte, 64)
	r[0], r[2], r[3], r[4], r[5], r[6], r[7] = vdCmdHello|vdAck, 0, 1, 2, 0, 0x35, 12
	copy(r[8:], []byte{0xde, 0xad, 0xbe, 0xef, 1, 2, 3, 4})
	copy(r[16:], "pico2\x00junk")
	r[48] = 1
	f, err := ParseHello(r)
	if err != nil || f.Chip != "RP2350" || f.Version() != "2.0" || f.UID != "DEADBEEF01020304" || f.Board != "pico2" || !f.HasLED {
		t.Fatalf("hello %+v %v", f, err)
	}
	r[2] = 1
	if _, err := ParseHello(r); err == nil {
		t.Fatal("error status accepted")
	}
	copy(r[16:48], `pi<co"/../x`+string(make([]byte, 30)))
	r[2] = 0
	if f, _ := ParseHello(r); strings.ContainsAny(f.Board, `<"/`) {
		t.Fatalf("board name not cleaned: %q", f.Board)
	}
	ev := make([]byte, 64)
	ev[0], ev[2], ev[3] = vdEvtKey, 4, 1
	ev[4], ev[8] = 100, 0x10
	if k, ok := ParseKeyEvent(ev); !ok || k.Key != 4 || !k.Down || k.Ms != 100 || k.Held != 0x10 {
		t.Fatalf("event %+v", k)
	}
	ev[2] = 12
	if _, ok := ParseKeyEvent(ev); ok {
		t.Fatal("key 13 accepted")
	}
	e := StandaloneEntry(&Key{Action: &Action{Type: "hotkey", Keys: []string{"CTRL", "SHIFT", "F5"}}})
	if e.Type != vdKeyKeyboard || e.Mods != 3 || e.Codes[0] != 0x3E {
		t.Fatalf("hotkey entry %+v", e)
	}
	if e := StandaloneEntry(&Key{Action: &Action{Type: "media", Code: "VOL_UP"}}); e.Type != vdKeyConsumer || e.Usage != 0xE9 {
		t.Fatalf("media entry %+v", e)
	}
	if e := StandaloneEntry(&Key{Action: &Action{Type: "obs_scene"}}); e.Type != vdKeySignal {
		t.Fatal("obs should be the signal")
	}
	if e := StandaloneEntry(&Key{Action: &Action{Type: "hotkey", Keys: []string{"NOPE"}}}); e.Type != vdKeySignal {
		t.Fatal("unknown key")
	}
	if parseVDEntry(e.bytes()) != e {
		t.Fatal("entry round trip")
	}
	if c := vdCmd(vdCmdSetKey, 9, 3, 2); len(c) != 64 || c[0] != 3 || c[1] != 9 || c[2] != 3 {
		t.Fatal("cmd")
	}
	// the app's names match the firmware's: every hotkey key name has a code
	for _, k := range KeyNames {
		if _, ok := hidKeyCodes[k]; !ok {
			t.Fatalf("no HID code for %s", k)
		}
	}
}

func TestHeldKeys(t *testing.T) {
	var h HeldKeys
	is := func(got []string, want string) {
		t.Helper()
		if s := strings.Join(got, "+"); s != want {
			t.Fatalf("got %q want %q", s, want)
		}
	}
	is(h.Press(0, []string{"Z"}), "Z")
	is(h.Press(0, []string{"Z"}), "") // a second down without an up changes nothing
	is(h.Press(1, []string{"SHIFT", "A"}), "SHIFT+A")
	is(h.Press(2, []string{"SHIFT", "B"}), "B") // Shift is already down
	is(h.Release(1), "A")                       // K3 still needs Shift
	is(h.Release(2), "B+SHIFT")
	is(h.Release(0), "Z")
	is(h.Release(0), "")
	is(h.Press(3, []string{"C", "C"}), "C")
	is(h.Press(4, nil), "")
	if !h.Held(4) || h.Held(5) || h.Held(-1) || h.Held(NumKeys) {
		t.Fatal("held")
	}
	is(h.Press(-1, []string{"X"}), "")
	is(h.Press(5, []string{"X"}), "X")
	is(h.ReleaseAll(), "C+X")
	if len(h.n) != 0 || h.Held(3) || h.Held(4) {
		t.Fatal("something stayed down")
	}
}

func TestMidi(t *testing.T) {
	if NoteName(60) != "C5" || NoteName(61) != "C#5" || NoteName(0) != "C0" || NoteName(127) != "G10" {
		t.Fatal("note names")
	}
	on, off := midiMessages(NewAction("midi"))
	if on != (midiMsg{0x90, 60, 100}) || off != (midiMsg{0x80, 60, 0}) {
		t.Fatal(on, off)
	}
	// numbers from a hand-edited or shared file can't make an invalid message
	for _, a := range []*Action{{Num: 999, Chan: 99, Vel: 999}, {Num: -5, Chan: -1, Vel: -9}, {Mode: "cc", Num: 300}, {Mode: "cctoggle", Num: -1, Chan: 17}} {
		on, off := midiMessages(a)
		for _, m := range []midiMsg{on, off} {
			if s := m[0] >> 4; (s != 8 && s != 9 && s != 0xB) || m[1] > 127 || m[2] > 127 {
				t.Fatalf("%+v: % x", a, m)
			}
		}
		if on[2] == 0 || off[2] != 0 {
			t.Fatal("press and release", on, off)
		}
		_ = Summary(&Action{Type: "midi", Num: a.Num, Mode: a.Mode})
	}
	if b := midiArgs([]midiMsg{{0x90, 1, 2}, {0x80, 1, 0}}); len(b) != 7 || b[0] != 2 || b[4] != 0x80 {
		t.Fatal(b)
	}
	if 2+1+3*vdMidiMax > vdReport {
		t.Fatal("a full batch must fit one report")
	}
	e := StandaloneEntry(&Key{Action: NewAction("midi")})
	if e.Type != vdKeyMidi || e.Codes != [4]byte{0x90, 60, 100, 0} || parseVDEntry(e.bytes()) != e {
		t.Fatalf("%+v", e)
	}
	if e.forFirmware("2.0").Type != vdKeyNone || e.forFirmware("2.1") != e || (VDEntry{Type: vdKeyKeyboard, Mods: 1}).forFirmware("2.0").Mods != 1 {
		t.Fatal("old firmware must not get MIDI keys")
	}
	for _, kind := range []string{"notes", "pads", "buttons"} {
		p, seen := MidiPage(kind), map[int]bool{}
		for i, k := range p.Keys {
			if kind != "notes" && i == NumKeys-1 {
				if k.Action.Type != "page" {
					t.Fatal("K12")
				}
				continue
			}
			if k.Action.Type != "midi" || seen[k.Action.Num] {
				t.Fatalf("%s K%d %+v", kind, i+1, k.Action)
			}
			seen[k.Action.Num] = true
		}
	}
}

func TestScreen(t *testing.T) {
	c := DefaultConfig()
	c.Normalize()
	p, st := c.Profiles[0], &c.Settings
	p.Pages[0].Keys[0].Label = "ÄÖÜÄÖÜÄÖÜ" // 18 bytes: cut to whole characters
	p.Pages[0].Keys[1].Label = ""
	p.Pages[0].Keys[2].Action = &Action{Type: "obs_mute"}
	var live [NumKeys]KeyLive
	live[2] = LiveAlert
	look := ScreenColors{Main: [3]byte{255, 42, 77}}
	v := MakeScreenView(p, 0, st, ScreenColorsFrom(st, look), live, true, "PC")
	k := v.Pages[0].Keys
	if k[0].Label != "ÄÖÜÄÖÜÄÖ" || k[1].Label == "" || v.Lit != 4 || v.Flags != vsDeck|vsMuted || v.Bright != 80 || v.Colors != look || !v.Remember || len(v.Pages) != len(p.Pages) {
		t.Fatalf("%+v", v)
	}
	st.ScreenOwn, st.ScreenOneColor = true, true
	if c := ScreenColorsFrom(st, look); c.Main != [3]byte{0x9b, 0x5c, 0xff} || !c.One {
		t.Fatal(c)
	}
	// the open page comes first and is shown before the others are sent
	sent := screenSent{}
	all := sent.missing(v)
	if len(all) != 2+5+3+5*(len(v.Pages)-1) || all[0][0] != vsTheme || all[2][0] != vsPage || all[7][0] != vsShow || all[8][0] != vsState {
		t.Fatal(len(all))
	}
	for _, m := range all {
		if len(m) != vsLen {
			t.Fatal("length")
		}
		sent.mark(m)
	}
	if m := all[3]; m[0] != vsLabels || m[1] != 0 || m[2] != 0 || string(m[6:22]) != "ÄÖÜÄÖÜÄÖ" {
		t.Fatalf("% x", m)
	}
	step := func(v ScreenView, want ...byte) {
		t.Helper()
		got := []byte{}
		for _, m := range sent.missing(v) {
			got = append(got, m[0])
			sent.mark(m)
		}
		if string(got) != string(want) || len(sent.missing(v)) != 0 {
			t.Fatalf("% x, want % x", got, want)
		}
	}
	step(v)
	w := v
	w.Lit = 0
	step(w, vsState)
	w.Pages = append([]screenPage(nil), v.Pages...)
	w.Pages[0].Keys[11].Label = "X"
	step(w, vsLabels, vsShow) // the open page: drawn again
	w.Pages = append([]screenPage(nil), w.Pages...)
	w.Pages[1].Keys[4].Label = "Y"
	step(w, vsLabels) // another page: only remembered
	w.Page = 1
	step(w, vsShow, vsState) // changing pages is two small messages
	w.Colors.Bg[0]++
	step(w, vsTheme)
}

func TestScreenWire(t *testing.T) {
	var p wireParser
	rnd := uint32(7)
	next := func() byte { rnd = rnd*1664525 + 1013904223; return byte(rnd >> 24) }
	var line []byte
	var want [][]byte
	for i := 0; i < 3000; i++ {
		m := make([]byte, vsLen)
		for j := range m {
			m[j] = next()
			if next() < 40 {
				m[j] = 0xA5
			}
		}
		f := wirePack(m)
		if next() < 50 {
			f[2+int(next())%60]++ // damaged
		} else {
			want = append(want, m)
		}
		line = append(append(line, "boot: hello\n"[:next()%12]...), f...)
	}
	var got [][]byte
	for len(line) > 0 {
		n := min(int(next())+1, len(line))
		got = append(got, p.Feed(line[:n])...)
		line = line[n:]
	}
	if len(got) != len(want) {
		t.Fatal(len(got), len(want))
	}
	for i := range got {
		if !bytes.Equal(got[i], want[i]) {
			t.Fatal(i)
		}
	}
	if crc16([]byte("123456789")) != 0x29B1 { // the same check as in wire.c
		t.Fatal("crc")
	}
	for _, z := range [][]byte{screenFw, screenBoot} {
		if _, err := unpack(z); err != nil {
			t.Fatal(err)
		}
	}
}

func TestScreenThemes(t *testing.T) {
	seen := map[[3]byte]string{}
	lum := func(c [3]byte) int { return (int(c[0])*54 + int(c[1])*183 + int(c[2])*19) / 256 }
	for _, p := range ThemePresets {
		for _, mode := range []string{"dark", "tinted-dark", "light", "tinted-light"} {
			c := ScreenThemeColors(p, mode)
			if d := lum(c.Text) - lum(c.Key); d < 110 && d > -110 {
				t.Errorf("%s %s: text %v on %v", p.Preset, mode, c.Text, c.Key)
			}
			if mode == "dark" { // each theme has a background of its own
				if o := seen[c.Bg]; o != "" {
					t.Errorf("%s and %s have the same background", o, p.Preset)
				}
				seen[c.Bg] = p.Preset
			}
		}
	}
	own := Theme{Accent: "#112233", Bg: "#445566", Panel: "#223344", Text: "#ffffff"}
	if c := ScreenThemeColors(own, "dark"); c.Bg != [3]byte{0x44, 0x55, 0x66} {
		t.Error("hand-picked colors are kept")
	}
}

func TestScreenUpload(t *testing.T) {
	major, minor, size, err := screenFwInfo(screenFw)
	if err != nil || major != 0 || minor < 2 || size < 200000 || len(screenFw) > 1<<24 {
		t.Fatal(major, minor, size, err)
	}
	// a pretend screen that loses pieces now and then
	run := func(loss int, dead int) (*ScreenUpload, []byte) {
		u := NewScreenUpload(screenFw, size)
		var got []byte
		var in [][]byte
		n, asked := 0, -1
		answer := func(st byte) {
			u.Ack([]byte{vsUpdAck, byte(len(got)), byte(len(got) >> 8), byte(len(got) >> 16), st, 0})
		}
		if b := u.Begin(); binary.LittleEndian.Uint32(b[1:]) != uint32(len(screenFw)) || u.Next() != nil {
			t.Fatal("begin")
		}
		answer(vsUOK)
		for ticks := 0; u.Active() && ticks < 100000; {
			m := u.Next()
			if m != nil {
				if n = (n*1103515245 + 12345) & 0x7fffffff; loss == 0 || (n>>8)%loss != 0 {
					in = append(in, m)
				}
			}
			if dead > 0 && len(got) > dead {
				in = nil
			}
			if m == nil && len(in) == 0 {
				u.Tick()
				ticks++
			}
			if len(in) > 0 && (m == nil || len(in) > 5) {
				q := in[0]
				in = in[1:]
				if q[0] == vsUpdEnd {
					if !bytes.Equal(got, screenFw) {
						t.Fatal("wrong bytes")
					}
					answer(vsUDone)
					continue
				}
				at := int(q[1]) | int(q[2])<<8 | int(q[3])<<16
				if at != len(got) {
					if asked != len(got) {
						asked = len(got)
						answer(vsUAgain)
					}
					continue
				}
				got = append(got, q[4:4+min(vsUpdChunk, len(screenFw)-at)]...)
				if at/vsUpdChunk%8 == 7 || len(got) == len(screenFw) {
					answer(vsUOK)
				}
			}
		}
		return u, got
	}
	for _, loss := range []int{0, 50, 7} {
		if u, _ := run(loss, 0); !u.Done || u.Percent() != 100 {
			t.Fatal(loss, u.Err, u.Percent())
		}
	}
	if u, _ := run(0, 100000); u.Done || u.Err == "" {
		t.Fatal("a silent screen must end the update")
	}
	u := NewScreenUpload(screenFw, size)
	u.Ack([]byte{vsUpdAck, 0, 0, 0, vsUBattery})
	if u.Active() || u.Next() != nil {
		t.Fatal("refused")
	}
}

func TestRemap(t *testing.T) {
	seen := map[string]bool{}
	for i, c := range KeyboardCaps {
		if seen[c.ID] || c.X < 0 || c.X+c.W > kbWidth+1e-9 || c.Y+c.H > kbHeight+1e-9 {
			t.Fatalf("%+v", c)
		}
		seen[c.ID] = true
		for _, d := range KeyboardCaps[:i] {
			if c.X < d.X+d.W-1e-9 && d.X < c.X+c.W-1e-9 && c.Y < d.Y+d.H-1e-9 && d.Y < c.Y+c.H-1e-9 {
				t.Fatalf("%s covers %s", c.ID, d.ID)
			}
		}
		a := RemapAction(c.ID, nil)
		if id, mods := RemapOf(a); id != c.ID || len(mods) != 0 || RemapText(a) == "" {
			t.Fatalf("%s: %q %v", c.ID, id, mods)
		}
		if e := StandaloneEntry(&Key{Action: a}); e.Type != vdKeyKeyboard && e.Type != vdKeyConsumer { // works with the app closed too
			t.Fatalf("%s: %+v", c.ID, e)
		}
	}
	if len(KeyboardCaps) != 108 {
		t.Fatal(len(KeyboardCaps))
	}
	a := RemapAction("C", []string{"SHIFT", "CTRL"})
	if RemapText(a) != "Ctrl + Shift + C" || remapLabel(a) != "CTRL+SHIFT" {
		t.Fatal(RemapText(a), remapLabel(a))
	}
	if b := RemapAction("CTRL", []string{"SHIFT"}); len(b.Keys) != 1 || RemapText(b) != "Ctrl" {
		t.Fatal(b.Keys)
	}
	if id, _ := RemapOf(&Action{Type: "hotkey", Keys: []string{"A"}}); id != "" {
		t.Fatal("a key combo is not a remap")
	}
	k := &Key{Label: "START", Icon: "mic", Action: hk("CTRL", "F1"), Hold: hk("A")}
	ApplyRemap(k, RemapAction("LBRACKET", nil))
	if k.Label != "[" || k.Icon != "" || k.Hold != nil {
		t.Fatalf("%+v", k)
	}
	ApplyRemap(k, RemapAction("SPACE", nil))
	if k.Label != "SPACE" {
		t.Fatal(k.Label)
	}
	k.Label = "JUMP" // a name the user chose stays
	ApplyRemap(k, RemapAction("X", nil))
	if k.Label != "JUMP" {
		t.Fatal(k.Label)
	}
}

func TestPianoPages(t *testing.T) {
	for _, major := range []bool{false, true} {
		p := PianoPage(major)
		seen := map[string]bool{}
		for i, k := range p.Keys {
			if major && i == NumKeys-1 {
				if k.Action.Type != "page" {
					t.Fatal("K12 should go back")
				}
				continue
			}
			if k.Action.Type != "kbd" || len(k.Action.Keys) != 1 || seen[k.Action.Keys[0]] {
				t.Fatalf("K%d: %+v", i+1, k.Action)
			}
			seen[k.Action.Keys[0]] = true
			// the deck holds the same key by itself when the app is closed
			if e := StandaloneEntry(k); e.Type != vdKeyKeyboard || e.Codes[0] != hidKeyCodes[k.Action.Keys[0]] {
				t.Fatalf("standalone %+v", e)
			}
		}
		if p.Keys[8].Label != "C" || p.Keys[8].Action.Keys[0] != "Z" {
			t.Fatal("the lowest C belongs bottom-left")
		}
	}
}

func TestIsDeckProduct(t *testing.T) {
	for s, want := range map[string]bool{"Voltage Deck": true, "Voltage Deck keys": true, "voltage deck link": true, " Voltage Deck ": true, "Voltage Decker": false, "Keyboard": false, "": false} {
		if IsDeckProduct(s) != want {
			t.Fatal(s)
		}
	}
}

func TestStepVolumes(t *testing.T) {
	v, top := stepVolumes([]float32{1, 0.5}, false)
	if top < 0.949 || top > 0.951 || v[1] < 0.474 || v[1] > 0.476 {
		t.Fatalf("down: %v %v", v, top)
	}
	for i := 0; i < 60; i++ {
		v, top = stepVolumes(v, false)
	}
	if top != volFloor || v[1] <= 0 {
		t.Fatalf("floor: %v %v", v, top)
	}
	for i := 0; i < 60; i++ {
		v, top = stepVolumes(v, true)
	}
	if top != 1 || v[0] < 0.999 || v[1] < 0.49 || v[1] > 0.51 {
		t.Fatalf("balance lost: %v %v", v, top)
	}
	if v, _ := stepVolumes(nil, true); len(v) != 0 {
		t.Fatal("empty")
	}
	if v, _ := stepVolumes([]float32{0}, true); v[0] != 0 {
		t.Fatal("silent app must stay silent")
	}
}

func TestArctisVolume(t *testing.T) {
	r := make([]byte, 64)
	r[0], r[1], r[3] = 6, 0x20, 20
	if v, ok := arctisLevel(r); !ok || v != 20 {
		t.Fatal("status not read")
	}
	for _, bad := range [][]byte{nil, {6, 0x20}, {7, 0x25, 1, 1}, {6, 0xB0, 0, 5}, {6, 0x20, 0, 57}} {
		if _, ok := arctisLevel(bad); ok {
			t.Fatalf("accepted %v", bad)
		}
	}
	for v := byte(0); v <= arctisQuiet; v++ {
		u, d := arctisNext(v, true), arctisNext(v, false)
		if u > v || v-u > arctisStep || d < v || d-v > arctisStep || d > arctisQuiet {
			t.Fatalf("jump at %d: up %d down %d", v, u, d)
		}
	}
	if arctisPercent(0) != 100 || arctisPercent(56) != 0 || arctisPercent(28) != 50 {
		t.Fatal("percent")
	}
}

func TestRenameProfileLinks(t *testing.T) {
	c := DefaultConfig()
	k := c.Profiles[0].Pages[0].Keys[11]
	k.Hold = &Action{Type: "profile", To: "Work PC"}
	k.Double = &Action{Type: "multi", Steps: []*Action{{Type: "profile", To: "work pc"}, {Type: "text", Text: "Work PC"}}}
	RenameProfileLinks(c.Profiles, "Work PC", "Office")
	if k.Hold.To != "Office" || k.Double.Steps[0].To != "Office" || k.Double.Steps[1].Text != "Work PC" {
		t.Fatal("links not renamed")
	}
}

func TestScreenKnowsHoldKeys(t *testing.T) {
	c := DefaultConfig()
	ks := c.Profiles[0].Pages[0].Keys
	ks[11].Hold = &Action{Type: "profile", To: "x"}
	ks[10].Hold = &Action{Type: "profile", To: "x"}
	ks[10].Action = &Action{Type: "kbd", Keys: []string{"A"}}
	v := MakeScreenView(c.Profiles[0], 0, &c.Settings, ScreenColors{}, [NumKeys]KeyLive{}, true, "PC")
	if m := pageMessages(v, 0); m[4][60] != 4 || m[1][60] != 0 || len(m[4]) != vsLen {
		t.Fatal("hold bits", m[4][60], m[1][60])
	}
}

func TestScreenHistory(t *testing.T) {
	ma, mi, _, err := screenFwInfo(screenFw)
	if v := fmt.Sprintf("%d.%d", ma, mi); err != nil || ScreenHistory[0].Version != v {
		t.Fatal("newest entry is", ScreenHistory[0].Version, "but the packed software is", v, err)
	}
	for i := 1; i < len(ScreenHistory); i++ {
		if CompareVersions(ScreenHistory[i-1].Version, ScreenHistory[i].Version) <= 0 {
			t.Fatal("order", i)
		}
	}
	for have, n := range map[string]int{"0.5": 1, "0.4": 2, "0.6": 1, "": 1, "0.3": 4} {
		if got := strings.Count(ScreenNews(have), "•"); got != n {
			t.Fatal(have, got, n)
		}
	}
}

func TestScreenProfiles(t *testing.T) {
	c := DefaultConfig()
	st := &c.Settings
	view := func(show int) ScreenView {
		v := MakeScreenView(c.Profiles[0], 0, st, ScreenColors{}, [NumKeys]KeyLive{}, true, "PC")
		v.AddProfiles(c.Profiles, 1, show)
		return v
	}
	c.Profiles = c.Profiles[:1]
	own := len(c.Profiles[0].Pages)
	if len(view(1).Pages) != own || view(1).Page != 0 {
		t.Fatal("one profile needs no list")
	}
	for i := 1; i < 14; i++ {
		p := *c.Profiles[0]
		p.Name = fmt.Sprintf("Profile number %d", i)
		c.Profiles = append(c.Profiles, &p)
	}
	v := view(0)
	if len(v.Pages) != own+2 || v.Page != 0 {
		t.Fatal("pages", len(v.Pages), v.Page)
	}
	v = view(1)
	if v.Page != own || v.Lit != 2 || v.Pages[own].Keys[1].Label != "Profile number 1" || v.Pages[own+1].Keys[1].Label == "" || v.Pages[own+1].Keys[2].Label != "" {
		t.Fatalf("%+v", v.Pages[own])
	}
	if v = view(2); v.Page != own+1 || v.Lit != 0 {
		t.Fatal("second list", v.Page, v.Lit)
	}
	s := screenSent{}
	for _, m := range s.missing(view(0)) {
		s.mark(m)
	}
	if m := s.missing(view(1)); len(m) != 2 || m[0][0] != vsShow || int(m[0][1]) != own {
		t.Fatal("opening the list should only need show and lights, got", len(m))
	}
	for len(c.Profiles[0].Pages) < vsPages {
		c.Profiles[0].Pages = append(c.Profiles[0].Pages, c.Profiles[0].Pages[0])
	}
	if v = view(1); len(v.Pages) != vsPages || v.Page != 0 {
		t.Fatal("no room", len(v.Pages), v.Page)
	}
}
