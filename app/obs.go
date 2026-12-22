package main

// Minimal OBS WebSocket v5 client (OBS 28+ has this server built in: Tools > WebSocket Server Settings).
// Pure standard library: our own WebSocket handshake + framing.

import (
	"bufio"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

type OBS struct {
	mu        sync.Mutex
	conn      net.Conn
	br        *bufio.Reader
	wmu       sync.Mutex
	pending   map[string]chan json.RawMessage
	nextID    int
	connected bool
	lastErr   string
	stop      chan struct{}
	host      string
	port      int
	password  string
	OnStatus  func(connected bool, msg string)
}

func NewOBS() *OBS { return &OBS{pending: map[string]chan json.RawMessage{}} }

func (o *OBS) Connected() bool   { o.mu.Lock(); defer o.mu.Unlock(); return o.connected }
func (o *OBS) LastError() string { o.mu.Lock(); defer o.mu.Unlock(); return o.lastErr }

// Run keeps a connection open until Stop is called, reconnecting every few seconds.
func (o *OBS) Start(host string, port int, password string) {
	o.Stop()
	o.mu.Lock()
	o.host, o.port, o.password = host, port, password
	o.stop = make(chan struct{})
	stop := o.stop
	o.mu.Unlock()
	go func() {
		for {
			err := o.session(stop)
			o.setStatus(false, errString(err))
			select {
			case <-stop:
				return
			case <-time.After(4 * time.Second):
			}
		}
	}()
}

func (o *OBS) Stop() {
	o.mu.Lock()
	if o.stop != nil {
		close(o.stop)
		o.stop = nil
	}
	c := o.conn
	o.mu.Unlock()
	if c != nil {
		c.Close()
	}
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func (o *OBS) setStatus(c bool, msg string) {
	o.mu.Lock()
	changed := o.connected != c || o.lastErr != msg
	o.connected, o.lastErr = c, msg
	cb := o.OnStatus
	o.mu.Unlock()
	if changed && cb != nil {
		cb(c, msg)
	}
}

func (o *OBS) session(stop chan struct{}) error {
	addr := fmt.Sprintf("%s:%d", o.host, o.port)
	conn, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		return errors.New("OBS isn't reachable (is OBS open with the WebSocket server on?)")
	}
	br := bufio.NewReader(conn)
	if err := wsHandshake(conn, br, addr); err != nil {
		conn.Close()
		return err
	}
	o.mu.Lock()
	o.conn, o.br = conn, br
	o.mu.Unlock()
	defer func() {
		conn.Close()
		o.mu.Lock()
		o.conn = nil
		for id, ch := range o.pending {
			close(ch)
			delete(o.pending, id)
		}
		o.mu.Unlock()
	}()
	go func() { <-stop; conn.Close() }()

	// Hello (op 0) -> Identify (op 1) -> Identified (op 2)
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	msg, err := wsRead(br, conn, &o.wmu)
	if err != nil {
		return err
	}
	var hello struct {
		Op int `json:"op"`
		D  struct {
			Auth *struct {
				Challenge string `json:"challenge"`
				Salt      string `json:"salt"`
			} `json:"authentication"`
		} `json:"d"`
	}
	if json.Unmarshal(msg, &hello) != nil || hello.Op != 0 {
		return errors.New("that port isn't OBS WebSocket")
	}
	ident := map[string]any{"rpcVersion": 1, "eventSubscriptions": 0}
	if hello.D.Auth != nil {
		if o.password == "" {
			return errors.New("OBS asks for a password - add it in Settings")
		}
		ident["authentication"] = OBSAuth(o.password, hello.D.Auth.Salt, hello.D.Auth.Challenge)
	}
	if err := o.send(map[string]any{"op": 1, "d": ident}); err != nil {
		return err
	}
	msg, err = wsRead(br, conn, &o.wmu)
	if err != nil {
		return errors.New("OBS refused the connection - check the password")
	}
	var idd struct {
		Op int `json:"op"`
	}
	json.Unmarshal(msg, &idd)
	if idd.Op != 2 {
		return errors.New("OBS refused the connection - check the password")
	}
	conn.SetReadDeadline(time.Time{})
	o.setStatus(true, "")
	for {
		msg, err := wsRead(br, conn, &o.wmu)
		if err != nil {
			return errors.New("lost connection to OBS")
		}
		var env struct {
			Op int `json:"op"`
			D  struct {
				RequestID string `json:"requestId"`
			} `json:"d"`
		}
		if json.Unmarshal(msg, &env) == nil && env.Op == 7 {
			o.mu.Lock()
			ch := o.pending[env.D.RequestID]
			delete(o.pending, env.D.RequestID)
			o.mu.Unlock()
			if ch != nil {
				ch <- msg
			}
		}
	}
}

func OBSAuth(password, salt, challenge string) string {
	s := sha256.Sum256([]byte(password + salt))
	secret := base64.StdEncoding.EncodeToString(s[:])
	a := sha256.Sum256([]byte(secret + challenge))
	return base64.StdEncoding.EncodeToString(a[:])
}

func (o *OBS) send(v any) error {
	b, _ := json.Marshal(v)
	o.mu.Lock()
	c := o.conn
	o.mu.Unlock()
	if c == nil {
		return errors.New("OBS isn't connected")
	}
	o.wmu.Lock()
	defer o.wmu.Unlock()
	return wsWrite(c, b)
}

type OBSResult struct {
	OK      bool
	Comment string
	Data    json.RawMessage
}

// Request sends one request and waits for the answer.
func (o *OBS) Request(reqType string, data map[string]any) (OBSResult, error) {
	if !o.Connected() {
		return OBSResult{}, errors.New("OBS isn't connected - turn on OBS control in Settings")
	}
	o.mu.Lock()
	o.nextID++
	id := fmt.Sprintf("bv%d", o.nextID)
	ch := make(chan json.RawMessage, 1)
	o.pending[id] = ch
	o.mu.Unlock()
	d := map[string]any{"requestType": reqType, "requestId": id}
	if data != nil {
		d["requestData"] = data
	}
	if err := o.send(map[string]any{"op": 6, "d": d}); err != nil {
		return OBSResult{}, err
	}
	select {
	case msg, ok := <-ch:
		if !ok {
			return OBSResult{}, errors.New("OBS disconnected")
		}
		var r struct {
			D struct {
				Status struct {
					Result  bool   `json:"result"`
					Comment string `json:"comment"`
				} `json:"requestStatus"`
				Data json.RawMessage `json:"responseData"`
			} `json:"d"`
		}
		json.Unmarshal(msg, &r)
		res := OBSResult{OK: r.D.Status.Result, Comment: r.D.Status.Comment, Data: r.D.Data}
		if !res.OK {
			return res, errors.New("OBS: " + orDefault2(res.Comment, "request failed"))
		}
		return res, nil
	case <-time.After(4 * time.Second):
		o.mu.Lock()
		delete(o.pending, id)
		o.mu.Unlock()
		return OBSResult{}, errors.New("OBS didn't answer")
	}
}

func orDefault2(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

func (o *OBS) Scenes() []string {
	r, err := o.Request("GetSceneList", nil)
	if err != nil {
		return nil
	}
	var v struct {
		Scenes []struct {
			Name string `json:"sceneName"`
			Idx  int    `json:"sceneIndex"`
		} `json:"scenes"`
	}
	json.Unmarshal(r.Data, &v)
	out := make([]string, len(v.Scenes))
	for _, s := range v.Scenes { // OBS lists bottom-up; show top-down like the OBS dock
		if s.Idx >= 0 && s.Idx < len(out) {
			out[len(out)-1-s.Idx] = s.Name
		}
	}
	return compact(out)
}

func (o *OBS) Inputs() []string {
	r, err := o.Request("GetInputList", nil)
	if err != nil {
		return nil
	}
	var v struct {
		Inputs []struct {
			Name string `json:"inputName"`
		} `json:"inputs"`
	}
	json.Unmarshal(r.Data, &v)
	out := []string{}
	for _, i := range v.Inputs {
		out = append(out, i.Name)
	}
	// global audio devices
	r2, err := o.Request("GetSpecialInputs", nil)
	if err == nil {
		var s map[string]any
		json.Unmarshal(r2.Data, &s)
		for _, v := range s {
			if n, ok := v.(string); ok && n != "" && !contains(out, n) {
				out = append(out, n)
			}
		}
	}
	return out
}

func (o *OBS) SceneSources(scene string) []string {
	r, err := o.Request("GetSceneItemList", map[string]any{"sceneName": scene})
	if err != nil {
		return nil
	}
	var v struct {
		Items []struct {
			Name string `json:"sourceName"`
		} `json:"sceneItems"`
	}
	json.Unmarshal(r.Data, &v)
	out := []string{}
	for _, i := range v.Items {
		out = append(out, i.Name)
	}
	return out
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func compact(l []string) []string {
	out := []string{}
	for _, s := range l {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// RunOBSAction performs one OBS action.
func (o *OBS) RunAction(a *Action) error {
	mode := a.Mode
	if mode == "" {
		mode = "toggle"
	}
	var err error
	switch a.Type {
	case "obs_scene":
		_, err = o.Request("SetCurrentProgramScene", map[string]any{"sceneName": a.Scene})
	case "obs_mute":
		switch mode {
		case "mute":
			_, err = o.Request("SetInputMute", map[string]any{"inputName": a.Input, "inputMuted": true})
		case "unmute":
			_, err = o.Request("SetInputMute", map[string]any{"inputName": a.Input, "inputMuted": false})
		default:
			_, err = o.Request("ToggleInputMute", map[string]any{"inputName": a.Input})
		}
	case "obs_stream":
		_, err = o.Request(map[string]string{"start": "StartStream", "stop": "StopStream"}[mode]+tgl(mode, "ToggleStream"), nil)
	case "obs_record":
		_, err = o.Request(map[string]string{"start": "StartRecord", "stop": "StopRecord", "pause": "ToggleRecordPause"}[mode]+tgl(mode, "ToggleRecord"), nil)
	case "obs_replay":
		_, err = o.Request("SaveReplayBuffer", nil)
	case "obs_source":
		var r OBSResult
		r, err = o.Request("GetSceneItemId", map[string]any{"sceneName": a.Scene, "sourceName": a.Source})
		if err != nil {
			return err
		}
		var id struct {
			ID int `json:"sceneItemId"`
		}
		json.Unmarshal(r.Data, &id)
		enable := mode == "show"
		if mode == "toggle" {
			r2, e2 := o.Request("GetSceneItemEnabled", map[string]any{"sceneName": a.Scene, "sceneItemId": id.ID})
			if e2 != nil {
				return e2
			}
			var en struct {
				E bool `json:"sceneItemEnabled"`
			}
			json.Unmarshal(r2.Data, &en)
			enable = !en.E
		}
		_, err = o.Request("SetSceneItemEnabled", map[string]any{"sceneName": a.Scene, "sceneItemId": id.ID, "sceneItemEnabled": enable})
	}
	return err
}

func tgl(mode, def string) string {
	if mode == "toggle" || mode == "" {
		return def
	}
	return ""
}

// ---------- tiny WebSocket client ----------

func wsHandshake(c net.Conn, br *bufio.Reader, host string) error {
	k := make([]byte, 16)
	rand.Read(k)
	key := base64.StdEncoding.EncodeToString(k)
	req := "GET / HTTP/1.1\r\nHost: " + host + "\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
		"Sec-WebSocket-Key: " + key + "\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Protocol: obswebsocket.json\r\n\r\n"
	c.SetDeadline(time.Now().Add(4 * time.Second))
	defer c.SetDeadline(time.Time{})
	if _, err := c.Write([]byte(req)); err != nil {
		return err
	}
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		return errors.New("that port isn't OBS WebSocket")
	}
	resp.Body.Close()
	if resp.StatusCode != 101 {
		return fmt.Errorf("OBS WebSocket refused the upgrade (%d)", resp.StatusCode)
	}
	h := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	if strings.TrimSpace(resp.Header.Get("Sec-WebSocket-Accept")) != base64.StdEncoding.EncodeToString(h[:]) {
		return errors.New("bad WebSocket handshake")
	}
	return nil
}

func wsWrite(c net.Conn, payload []byte) error {
	hdr := []byte{0x81} // FIN + text
	n := len(payload)
	switch {
	case n < 126:
		hdr = append(hdr, 0x80|byte(n))
	case n < 65536:
		hdr = append(hdr, 0x80|126, byte(n>>8), byte(n))
	default:
		hdr = append(hdr, 0x80|127)
		b := make([]byte, 8)
		binary.BigEndian.PutUint64(b, uint64(n))
		hdr = append(hdr, b...)
	}
	mask := make([]byte, 4)
	rand.Read(mask)
	hdr = append(hdr, mask...)
	out := make([]byte, n)
	for i := range payload {
		out[i] = payload[i] ^ mask[i%4]
	}
	_, err := c.Write(append(hdr, out...))
	return err
}

// wsRead returns the next complete text/binary message, answering pings.
func wsRead(br *bufio.Reader, c net.Conn, wmu *sync.Mutex) ([]byte, error) {
	var msg []byte
	for {
		h := make([]byte, 2)
		if _, err := io.ReadFull(br, h); err != nil {
			return nil, err
		}
		fin, op := h[0]&0x80 != 0, h[0]&0x0f
		masked, n := h[1]&0x80 != 0, uint64(h[1]&0x7f)
		if n == 126 {
			b := make([]byte, 2)
			if _, err := io.ReadFull(br, b); err != nil {
				return nil, err
			}
			n = uint64(binary.BigEndian.Uint16(b))
		} else if n == 127 {
			b := make([]byte, 8)
			if _, err := io.ReadFull(br, b); err != nil {
				return nil, err
			}
			n = binary.BigEndian.Uint64(b)
		}
		if n > 64<<20 {
			return nil, errors.New("message too large")
		}
		var mk []byte
		if masked {
			mk = make([]byte, 4)
			if _, err := io.ReadFull(br, mk); err != nil {
				return nil, err
			}
		}
		p := make([]byte, n)
		if _, err := io.ReadFull(br, p); err != nil {
			return nil, err
		}
		if masked {
			for i := range p {
				p[i] ^= mk[i%4]
			}
		}
		switch op {
		case 0x8:
			return nil, errors.New("closed")
		case 0x9: // ping -> pong (control frames carry at most 125 bytes)
			if len(p) > 125 {
				return nil, errors.New("bad ping")
			}
			hdr := []byte{0x8A, 0x80 | byte(len(p))}
			m := make([]byte, 4)
			rand.Read(m)
			out := make([]byte, len(p))
			for i := range p {
				out[i] = p[i] ^ m[i%4]
			}
			wmu.Lock()
			c.Write(append(append(hdr, m...), out...))
			wmu.Unlock()
			continue
		case 0xA:
			continue
		}
		msg = append(msg, p...)
		if len(msg) > 64<<20 {
			return nil, errors.New("message too large")
		}
		if fin {
			return msg, nil
		}
	}
}

// KeyLive is what an OBS key's light shows: unknown, off, or on (and whether "on" is a warning colour).
type KeyLive int8

const (
	LiveUnknown KeyLive = iota
	LiveOff
	LiveOn    // scene showing, source visible
	LiveAlert // live, recording, muted
)

// LiveStates asks OBS for the state behind each key's action (one request per distinct thing asked).
func (o *OBS) LiveStates(acts []*Action) []KeyLive {
	out := make([]KeyLive, len(acts))
	if !o.Connected() {
		return out
	}
	cache := map[string]KeyLive{}
	scene, sceneAsked := "", false
	ask := func(key string, f func() KeyLive) KeyLive {
		if v, ok := cache[key]; ok {
			return v
		}
		v := f()
		cache[key] = v
		return v
	}
	onOff := func(b, alert bool) KeyLive {
		switch {
		case !b:
			return LiveOff
		case alert:
			return LiveAlert
		}
		return LiveOn
	}
	boolField := func(req string, data map[string]any, field string) (bool, bool) {
		r, err := o.Request(req, data)
		if err != nil {
			return false, false
		}
		var m map[string]any
		if json.Unmarshal(r.Data, &m) != nil {
			return false, false
		}
		b, ok := m[field].(bool)
		return b, ok
	}
	for i, a := range acts {
		if a == nil {
			continue
		}
		switch a.Type {
		case "obs_stream":
			out[i] = ask("stream", func() KeyLive {
				b, ok := boolField("GetStreamStatus", nil, "outputActive")
				if !ok {
					return LiveUnknown
				}
				return onOff(b, true)
			})
		case "obs_record":
			out[i] = ask("record", func() KeyLive {
				b, ok := boolField("GetRecordStatus", nil, "outputActive")
				if !ok {
					return LiveUnknown
				}
				return onOff(b, true)
			})
		case "obs_mute":
			if a.Input == "" {
				continue
			}
			out[i] = ask("mute\x00"+a.Input, func() KeyLive {
				b, ok := boolField("GetInputMute", map[string]any{"inputName": a.Input}, "inputMuted")
				if !ok {
					return LiveUnknown
				}
				return onOff(b, true)
			})
		case "obs_scene":
			if a.Scene == "" {
				continue
			}
			if !sceneAsked {
				sceneAsked = true
				if r, err := o.Request("GetCurrentProgramScene", nil); err == nil {
					var v struct {
						Name  string `json:"currentProgramSceneName"`
						Name2 string `json:"sceneName"`
					}
					json.Unmarshal(r.Data, &v)
					scene = v.Name
					if scene == "" {
						scene = v.Name2
					}
				}
			}
			if scene != "" {
				out[i] = onOff(scene == a.Scene, false)
			}
		case "obs_source":
			if a.Scene == "" || a.Source == "" {
				continue
			}
			out[i] = ask("src\x00"+a.Scene+"\x00"+a.Source, func() KeyLive {
				r, err := o.Request("GetSceneItemId", map[string]any{"sceneName": a.Scene, "sourceName": a.Source})
				if err != nil {
					return LiveUnknown
				}
				var id struct {
					ID int `json:"sceneItemId"`
				}
				json.Unmarshal(r.Data, &id)
				b, ok := boolField("GetSceneItemEnabled", map[string]any{"sceneName": a.Scene, "sceneItemId": id.ID}, "sceneItemEnabled")
				if !ok {
					return LiveUnknown
				}
				return onOff(b, false)
			})
		}
	}
	return out
}
