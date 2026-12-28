//go:build windows

package main

import (
	"errors"
	"sort"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// Serial ports, for a Voltage Screen on a USB cable.

var (
	pGetCommState       = kernel32.NewProc("GetCommState")
	pSetCommState       = kernel32.NewProc("SetCommState")
	pSetCommTimeouts    = kernel32.NewProc("SetCommTimeouts")
	pEscapeCommFunction = kernel32.NewProc("EscapeCommFunction")
	pPurgeComm          = kernel32.NewProc("PurgeComm")
	pClearCommError     = kernel32.NewProc("ClearCommError")
	pSetupComm          = kernel32.NewProc("SetupComm")
)

// comPort is an open port. Reading and writing may happen at the same time, each from one goroutine.
type comPort struct {
	h      uintptr
	rd, wr comIO
	state  [4]uint32 // error flags, then COMSTAT: flags, bytes waiting to be read, bytes waiting to be sent
}

type comIO struct { // lives as long as the port: Windows writes into it
	ov    [4]uint64
	event uintptr
	n     uint32
	buf   [4096]byte
}

var errPortGone = errors.New("the screen was unplugged")

func openCom(path string) (*comPort, error) {
	h := call(pCreateFileW, wptr(path), 0x80000000|0x40000000, 0, 0, 3, 0x40000000 /*overlapped*/, 0)
	if h == ^uintptr(0) {
		return nil, errors.New("another program is using the screen's USB port")
	}
	c := &comPort{h: h}
	c.rd.event, c.wr.event = call(pCreateEventW, 0, 1, 0, 0), call(pCreateEventW, 0, 1, 0, 0)
	call(pSetupComm, h, 16384, 16384)
	c.Lines(false, false) // both off, in an order that doesn't restart the board
	var dcb [7]uint32     // DCB, 28 bytes
	dcb[0] = 28
	if call(pGetCommState, h, uintptr(unsafe.Pointer(&dcb))) == 0 {
		c.Close()
		return nil, errPortGone
	}
	dcb[1] = 115200
	dcb[2] = 1 // binary, no flow control, both lines off
	b := (*[28]byte)(unsafe.Pointer(&dcb))
	b[18], b[19], b[20] = 8, 0, 0 // 8 bits, no parity, 1 stop bit
	if call(pSetCommState, h, uintptr(unsafe.Pointer(&dcb))) == 0 {
		c.Close()
		return nil, errPortGone
	}
	t := [5]uint32{^uint32(0), 0, 0, 0, 2000} // a read returns at once with what there is; a write gives up after 2 s
	call(pSetCommTimeouts, h, uintptr(unsafe.Pointer(&t)))
	call(pPurgeComm, h, 0xF)
	return c, nil
}

func (c *comPort) Close() {
	call(pCancelIoEx, c.h, 0)
	time.Sleep(20 * time.Millisecond) // a read on another goroutine lets go of its buffer
	call(pCloseHandle, c.h)
	call(pCloseHandle, c.rd.event)
	call(pCloseHandle, c.wr.event)
}

func (c *comPort) io(proc *syscall.LazyProc, x *comIO, n int, ms uintptr) bool {
	x.ov = [4]uint64{}
	x.ov[3] = uint64(x.event)
	x.n = 0
	r, _, err := proc.Call(c.h, uintptr(unsafe.Pointer(&x.buf[0])), uintptr(n), 0, uintptr(unsafe.Pointer(&x.ov[0])))
	if r == 0 && !isIOPending(err) {
		return false
	}
	if call(pWaitForSingleObj, x.event, ms) != 0 {
		call(pCancelIoEx, c.h, uintptr(unsafe.Pointer(&x.ov[0])))
		call(pGetOverlappedResult, c.h, uintptr(unsafe.Pointer(&x.ov[0])), uintptr(unsafe.Pointer(&x.n)), 1)
		return false
	}
	return call(pGetOverlappedResult, c.h, uintptr(unsafe.Pointer(&x.ov[0])), uintptr(unsafe.Pointer(&x.n)), 0) != 0
}

// Read asks how much is waiting and takes that, instead of leaving a read open: this works the same with every driver.
func (c *comPort) Read(wait time.Duration) ([]byte, error) {
	for until := time.Now().Add(wait); ; time.Sleep(3 * time.Millisecond) {
		if call(pClearCommError, c.h, uintptr(unsafe.Pointer(&c.state[0])), uintptr(unsafe.Pointer(&c.state[1]))) == 0 {
			return nil, errPortGone
		}
		if n := int(c.state[2]); n > 0 {
			if !c.io(pReadFile, &c.rd, min(n, len(c.rd.buf)), 2000) {
				return nil, errPortGone
			}
			return append([]byte(nil), c.rd.buf[:c.rd.n]...), nil
		}
		if time.Now().After(until) {
			return nil, nil
		}
	}
}

func (c *comPort) Write(b []byte) error {
	for len(b) > 0 {
		n := copy(c.wr.buf[:], b)
		if !c.io(pWriteFile, &c.wr, n, 5000) || int(c.wr.n) != n {
			return errPortGone
		}
		b = b[n:]
	}
	return nil
}

// Lines sets the control lines. On this board RTS alone means restart, so the way from one state to the next
// mustn't pass through it by accident: RTS goes off first and on last.
func (c *comPort) Lines(dtr, rts bool) {
	const setRTS, clrRTS, setDTR, clrDTR = 3, 4, 5, 6
	d := uintptr(clrDTR)
	if dtr {
		d = setDTR
	}
	if !rts {
		call(pEscapeCommFunction, c.h, clrRTS)
	}
	call(pEscapeCommFunction, c.h, d)
	if rts {
		call(pEscapeCommFunction, c.h, setRTS) // Windows passes DTR on together with this
	} else {
		call(pEscapeCommFunction, c.h, clrRTS)
	}
}

// screenPorts lists boards with the screen's kind of chip (Espressif's built-in USB port).
var screenPorts = func() []string {
	var out []string
	for _, p := range interfacePaths(GUID{0x86E0D1E0, 0x8089, 0x11D0, [8]byte{0x9C, 0xE4, 0x08, 0x00, 0x3E, 0x30, 0x1F, 0x73}}) {
		if strings.Contains(strings.ToLower(p), "vid_303a&pid_1001") {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}
