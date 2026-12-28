//go:build windows

package main

// The app's live connection to a deck running Voltage firmware (raw HID, usage page 0xFF60).
// One goroutine owns the connection: it finds the deck, says hello, keeps it pinged, keeps the deck's
// standalone keys in step with the app, and hands key presses to the UI thread.

import (
	"errors"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

var (
	pHidD_GetPreparsedData  = hidDLL.NewProc("HidD_GetPreparsedData")
	pHidD_FreePreparsedData = hidDLL.NewProc("HidD_FreePreparsedData")
	pHidP_GetCaps           = hidDLL.NewProc("HidP_GetCaps")
	pReadFile               = kernel32.NewProc("ReadFile")
	pWriteFile              = kernel32.NewProc("WriteFile")
	pCancelIoEx             = kernel32.NewProc("CancelIoEx")
)

type hidpCaps struct {
	Usage, UsagePage                           uint16
	InputLen, OutputLen, FeatureLen            uint16
	Reserved                                   [17]uint16
	NumLinkColl, NumInBtn, NumInVal, NumInData uint16
	NumOutBtn, NumOutVal, NumOutData           uint16
	NumFeatBtn, NumFeatVal, NumFeatData        uint16
}

// hidPaths lists HID device interface paths.
func hidPaths() []string {
	var g GUID
	if pHidD_GetHidGuid.Find() != nil {
		return nil
	}
	call(pHidD_GetHidGuid, uintptr(unsafe.Pointer(&g)))
	return interfacePaths(g)
}

// interfacePaths lists the paths of the connected devices of one kind.
func interfacePaths(g GUID) []string {
	set := call(pSetupDiGetClassDevsW, uintptr(unsafe.Pointer(&g)), 0, 0, 0x2|0x10)
	if set == 0 || set == ^uintptr(0) {
		return nil
	}
	defer call(pSetupDiDestroyDeviceInfoList, set)
	var out []string
	for i := uintptr(0); i < 256; i++ {
		var d spDeviceInterfaceData
		d.Size = uint32(unsafe.Sizeof(d))
		if call(pSetupDiEnumDeviceInterfaces, set, 0, uintptr(unsafe.Pointer(&g)), i, uintptr(unsafe.Pointer(&d))) == 0 {
			break
		}
		buf := make([]byte, 2048)
		*(*uint32)(unsafe.Pointer(&buf[0])) = 8
		if call(pSetupDiGetDeviceInterfaceDtl, set, uintptr(unsafe.Pointer(&d)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0, 0) == 0 {
			continue
		}
		u := unsafe.Slice((*uint16)(unsafe.Pointer(&buf[4])), (len(buf)-4)/2)
		out = append(out, syscall.UTF16ToString(u))
	}
	return out
}

// findLinkPath finds the deck's link interface: product "Voltage Deck", usage page 0xFF60, usage 0x61.
func findLinkPath() string {
	for _, p := range hidPaths() {
		h := call(pCreateFileW, wptr(p), 0, 0x1|0x2, 0, 3, 0, 0)
		if h == ^uintptr(0) {
			continue
		}
		var pp uintptr
		ok := false
		if call(pHidD_GetPreparsedData, h, uintptr(unsafe.Pointer(&pp))) != 0 {
			var caps hidpCaps
			if call(pHidP_GetCaps, pp, uintptr(unsafe.Pointer(&caps))) == 0x110000 /*HIDP_STATUS_SUCCESS*/ {
				ok = caps.UsagePage == vdLinkUsagePage && caps.Usage == vdLinkUsage && caps.OutputLen >= vdReport+1
			}
			call(pHidD_FreePreparsedData, pp)
		}
		if ok {
			name := make([]uint16, 127)
			ok = call(pHidD_GetProductString, h, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)*2)) != 0 &&
				IsDeckProduct(syscall.UTF16ToString(name))
		}
		call(pCloseHandle, h)
		if ok {
			return p
		}
	}
	return ""
}

type vdConn struct {
	rd, wr  uintptr
	seq     uint32
	mu      sync.Mutex
	replies map[byte]chan []byte
	events  chan KeyEvent
	dead    chan struct{}
	once    sync.Once
}

func openLink(path string) (*vdConn, error) {
	const genericRead, genericWrite = 0x80000000, 0x40000000
	rd := call(pCreateFileW, wptr(path), genericRead, 0x1|0x2, 0, 3, 0, 0)
	if rd == ^uintptr(0) {
		return nil, errors.New("couldn't open the deck")
	}
	wr := call(pCreateFileW, wptr(path), genericWrite, 0x1|0x2, 0, 3, 0, 0)
	if wr == ^uintptr(0) {
		call(pCloseHandle, rd)
		return nil, errors.New("couldn't open the deck for writing")
	}
	c := &vdConn{rd: rd, wr: wr, replies: map[byte]chan []byte{}, events: make(chan KeyEvent, 64), dead: make(chan struct{})}
	go c.readLoop()
	return c, nil
}

func (c *vdConn) readLoop() {
	defer c.close()
	buf := make([]byte, vdReport+1)
	for {
		var n uint32
		if call(pReadFile, c.rd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&n)), 0) == 0 || n < 2 {
			return // unplugged or closed
		}
		r := append([]byte(nil), buf[1:n]...) // skip the report ID
		if len(r) < vdReport {
			r = append(r, make([]byte, vdReport-len(r))...)
		}
		if ev, ok := ParseKeyEvent(r); ok {
			select {
			case c.events <- ev:
			default:
			}
			continue
		}
		if r[0]&vdAck != 0 {
			c.mu.Lock()
			ch := c.replies[r[1]]
			delete(c.replies, r[1])
			c.mu.Unlock()
			if ch != nil {
				ch <- r
			}
		}
	}
}

func (c *vdConn) close() {
	c.once.Do(func() {
		close(c.dead)
		call(pCancelIoEx, c.rd, 0)
		call(pCloseHandle, c.rd)
		call(pCloseHandle, c.wr)
	})
}

// do sends a command and waits for its reply.
func (c *vdConn) do(cmd byte, args ...byte) ([]byte, error) {
	seq := byte(atomic.AddUint32(&c.seq, 1))
	ch := make(chan []byte, 1)
	c.mu.Lock()
	c.replies[seq] = ch
	c.mu.Unlock()
	pkt := append([]byte{0}, vdCmd(cmd, seq, args...)...)
	var n uint32
	if call(pWriteFile, c.wr, uintptr(unsafe.Pointer(&pkt[0])), uintptr(len(pkt)), uintptr(unsafe.Pointer(&n)), 0) == 0 {
		c.close()
		return nil, errors.New("the deck stopped answering")
	}
	select {
	case r := <-ch:
		if r[2] != 0 {
			return r, errors.New("the deck refused the command")
		}
		return r, nil
	case <-c.dead:
		return nil, errors.New("the deck was unplugged")
	case <-time.After(1500 * time.Millisecond):
		c.mu.Lock()
		delete(c.replies, seq)
		c.mu.Unlock()
		return nil, errors.New("the deck didn't answer")
	}
}

// ---------- the link manager ----------

var link struct {
	mu      sync.Mutex
	conn    *vdConn
	fw      FirmwareInfo
	up      atomic.Bool
	want    chan [NumKeys]VDEntry // the standalone keys the deck should have
	bootsel chan chan error       // a request to restart the deck into its bootloader
	stop    chan struct{}
}

func linkUp() bool { return link.up.Load() }

func linkInfo() FirmwareInfo {
	link.mu.Lock()
	defer link.mu.Unlock()
	return link.fw
}

func startLink() {
	link.want = make(chan [NumKeys]VDEntry, 1)
	link.bootsel = make(chan chan error, 1)
	link.stop = make(chan struct{})
	startMidi()
	go linkLoop(link.want, link.bootsel, link.stop)
}

// stopLink tells the deck the app is closing, so its keys go back to standalone right away.
func stopLink() {
	link.mu.Lock()
	c := link.conn
	link.mu.Unlock()
	if c != nil {
		c.do(vdCmdBye)
		c.close()
	}
	if link.stop != nil {
		close(link.stop)
		link.stop = nil
	}
}

// wantDeckKeys asks the link to keep the deck's standalone keys like these (the first page of the active profile).
func (a *App) wantDeckKeys() {
	if link.want == nil || len(a.cfg.Profiles) == 0 {
		return
	}
	var w [NumKeys]VDEntry
	pg := a.cfg.Profiles[a.cfg.ActiveProfile].Pages[0]
	for i := 0; i < NumKeys; i++ {
		w[i] = StandaloneEntry(pg.Keys[i])
	}
	select {
	case <-link.want:
	default:
	}
	link.want <- w
}

func linkLoop(wantCh chan [NumKeys]VDEntry, bootCh chan chan error, stop chan struct{}) {
	var want [NumKeys]VDEntry
	haveWant := false
	synced := false
	idle := 0 // seconds until the next look for a deck
	tick := time.NewTicker(1 * time.Second)
	defer tick.Stop()
	for {
		link.mu.Lock()
		c := link.conn
		link.mu.Unlock()
		if c == nil && idle > 0 {
			idle-- // looking opens every HID device on the PC, so only every 3 s while no deck is connected
		} else if c == nil {
			idle = 2
			if p := findLinkPath(); p != "" {
				if nc, err := openLink(p); err == nil {
					if r, err := nc.do(vdCmdHello); err == nil {
						if fw, err := ParseHello(r); err == nil && fw.Proto == vdProto {
							link.mu.Lock()
							link.conn, link.fw = nc, fw
							link.mu.Unlock()
							link.up.Store(true)
							c, synced = nc, false
							go forwardEvents(nc)
							app.later(func() { app.onLinkChanged() })
						} else {
							nc.close()
						}
					} else {
						nc.close()
					}
				}
			}
		}
		if c != nil && haveWant && !synced {
			synced = syncKeys(c, want) == nil
		}
		select {
		case w := <-wantCh:
			want, haveWant, synced = w, true, false
			continue
		case req := <-bootCh:
			if c == nil {
				req <- errors.New("the deck isn't connected")
				continue
			}
			_, err := c.do(vdCmdBootsel)
			req <- err
			continue
		case <-tick.C:
		case <-stop:
			return
		}
		if c != nil {
			if _, err := c.do(vdCmdPing); err != nil {
				select {
				case <-c.dead:
				default:
					if _, err2 := c.do(vdCmdPing); err2 == nil {
						continue
					}
				}
				c.close()
				link.mu.Lock()
				link.conn = nil
				link.mu.Unlock()
				link.up.Store(false)
				app.later(func() { app.onLinkChanged() })
			}
		}
	}
}

// syncKeys sets only the keys that differ and saves once, so flash is written only when something changed.
func syncKeys(c *vdConn, want [NumKeys]VDEntry) error {
	changed, fw := false, linkInfo().Version()
	for i := 0; i < NumKeys; i++ {
		r, err := c.do(vdCmdGetKey, byte(i))
		if err != nil {
			return err
		}
		e := want[i].forFirmware(fw)
		if parseVDEntry(r[4:12]) == e {
			continue
		}
		if _, err := c.do(vdCmdSetKey, append([]byte{byte(i)}, e.bytes()...)...); err != nil {
			return err
		}
		changed = true
	}
	if changed {
		_, err := c.do(vdCmdSave)
		return err
	}
	return nil
}

func forwardEvents(c *vdConn) {
	for {
		select {
		case ev := <-c.events:
			app.later(func() { app.onDeckKey(ev) })
		case <-c.dead:
			return
		}
	}
}

// linkBootsel restarts the deck into its USB bootloader (for a firmware update).
func linkBootsel() error {
	if link.bootsel == nil {
		return errors.New("not connected")
	}
	ch := make(chan error, 1)
	link.bootsel <- ch
	select {
	case err := <-ch:
		return err
	case <-time.After(5 * time.Second):
		return errors.New("the deck didn't answer")
	}
}
