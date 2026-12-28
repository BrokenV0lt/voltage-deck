package main

import (
	"errors"
	"strings"
	"syscall"
	"unsafe"
)

var (
	pCreateEventW        = kernel32.NewProc("CreateEventW")
	pGetOverlappedResult = kernel32.NewProc("GetOverlappedResult")
	pWaitForSingleObj    = kernel32.NewProc("WaitForSingleObject")
	pPropVariantClear    = ole32.NewProc("PropVariantClear")
)

// Windows writes into these while a call is under way, so they live in package memory. Guarded by volMu.
var arc struct {
	path  string
	ov    [4]uint64 // OVERLAPPED (32 bytes)
	buf   [arctisReport]byte
	n     uint32
	pp    uintptr
	caps  hidpCaps
	prop  [3]uint64 // PROPVARIANT (24 bytes)
	key   propKey
	event uintptr
}

// deviceName is the output's name as Windows shows it, for example "Headphones (Arctis Nova Pro Wireless)".
func deviceName(dev uintptr) string {
	if hr := comCall(dev, 4, 0 /*read*/, outP()); uint32(hr) != 0 || volOut.p == 0 {
		return ""
	}
	store := volOut.p
	defer comRelease(store)
	arc.key = propKey{Fmtid: *guid("{a45c254e-df1c-4efd-8020-67d146a850e0}"), Pid: 14}
	arc.prop = [3]uint64{}
	if hr := comCall(store, 5, uintptr(unsafe.Pointer(&arc.key)), uintptr(unsafe.Pointer(&arc.prop[0]))); uint32(hr) != 0 {
		return ""
	}
	defer call(pPropVariantClear, uintptr(unsafe.Pointer(&arc.prop[0])))
	if uint16(arc.prop[0]) != 31 /*VT_LPWSTR*/ || arc.prop[1] == 0 {
		return ""
	}
	return utf16PtrToString(uintptr(arc.prop[1]))
}

// isArctisOutput says whether sound goes to an Arctis Nova Pro, directly or through SteelSeries Sonar.
func isArctisOutput(name string) bool {
	n := strings.ToLower(name)
	return strings.Contains(n, "arctis nova pro") || strings.Contains(n, "steelseries sonar")
}

func openArctis(path string) uintptr {
	return call(pCreateFileW, wptr(path), 0x80000000|0x40000000, 0x1|0x2, 0, 3, 0x40000000 /*FILE_FLAG_OVERLAPPED*/, 0)
}

// findArctis finds the control interface of an Arctis Nova Pro Wireless base station (PC/PlayStation 12E0, Xbox 12E5).
func findArctis() string {
	for _, p := range hidPaths() {
		l := strings.ToLower(p)
		if !strings.Contains(l, "vid_1038&pid_12e0") && !strings.Contains(l, "vid_1038&pid_12e5") {
			continue
		}
		h := call(pCreateFileW, wptr(p), 0, 0x1|0x2, 0, 3, 0, 0)
		if h == ^uintptr(0) {
			continue
		}
		ok := false
		arc.pp = 0
		if call(pHidD_GetPreparsedData, h, uintptr(unsafe.Pointer(&arc.pp))) != 0 {
			if call(pHidP_GetCaps, arc.pp, uintptr(unsafe.Pointer(&arc.caps))) == 0x110000 {
				ok = arc.caps.UsagePage == 0xFFC0 && arc.caps.OutputLen == arctisReport && arc.caps.InputLen >= 4 && arc.caps.InputLen <= arctisReport
			}
			call(pHidD_FreePreparsedData, arc.pp)
		}
		call(pCloseHandle, h)
		if ok {
			return p
		}
	}
	return ""
}

// arcIO runs one read or write on arc.buf and waits up to ms for it.
func arcIO(h uintptr, write bool, ms uintptr) bool {
	arc.ov = [4]uint64{}
	arc.ov[3] = uint64(arc.event)
	arc.n = 0
	proc := pReadFile
	if write {
		proc = pWriteFile
	}
	r, _, err := proc.Call(h, uintptr(unsafe.Pointer(&arc.buf[0])), arctisReport, 0, uintptr(unsafe.Pointer(&arc.ov[0])))
	if r == 0 && !isIOPending(err) {
		return false
	}
	if call(pWaitForSingleObj, arc.event, ms) != 0 {
		call(pCancelIoEx, h, uintptr(unsafe.Pointer(&arc.ov[0])))
		call(pGetOverlappedResult, h, uintptr(unsafe.Pointer(&arc.ov[0])), uintptr(unsafe.Pointer(&arc.n)), 1) // let the cancel finish
		return false
	}
	return call(pGetOverlappedResult, h, uintptr(unsafe.Pointer(&arc.ov[0])), uintptr(unsafe.Pointer(&arc.n)), 0) != 0 && arc.n > 0
}

func arcSend(h uintptr, b ...byte) bool {
	arc.buf = [arctisReport]byte{}
	copy(arc.buf[:], b)
	return arcIO(h, true, 300)
}

// arcRead asks the base station for the headset's volume.
func arcRead(h uintptr) (byte, bool) {
	if !arcSend(h, 0x06, 0x20) {
		return 0, false
	}
	for i := 0; i < 8; i++ { // other reports can come first
		arc.buf = [arctisReport]byte{}
		if !arcIO(h, false, 250) {
			return 0, false
		}
		if v, ok := arctisLevel(arc.buf[:]); ok {
			return v, true
		}
	}
	return 0, false
}

// stepArctis turns the headset itself up or down one step and returns its new level in percent.
// It never sets a volume without having read the current one first.
func stepArctis(up bool) (int, error) {
	if arc.event == 0 {
		if arc.event = call(pCreateEventW, 0, 1 /*manual reset*/, 0, 0); arc.event == 0 {
			return 0, errors.New("no event")
		}
	}
	h := ^uintptr(0)
	if arc.path != "" {
		h = openArctis(arc.path)
	}
	if h == ^uintptr(0) {
		if arc.path = findArctis(); arc.path == "" {
			return 0, errors.New("no Arctis base station found")
		}
		if h = openArctis(arc.path); h == ^uintptr(0) {
			return 0, errors.New("couldn't open the base station")
		}
	}
	defer call(pCloseHandle, h)
	v, ok := arcRead(h)
	if !ok {
		return 0, errors.New("the base station didn't answer")
	}
	next := arctisNext(v, up)
	if next == v {
		return arctisPercent(v), nil
	}
	if !arcSend(h, 0x06, 0x25, next) {
		return 0, errors.New("the base station didn't take the volume")
	}
	if now, ok := arcRead(h); ok && now == v {
		return 0, errors.New("the base station ignored the volume")
	}
	return arctisPercent(next), nil
}

func isIOPending(err error) bool {
	en, ok := err.(syscall.Errno)
	return ok && en == 997 // ERROR_IO_PENDING
}
