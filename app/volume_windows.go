package main

import (
	"fmt"
	"math"
	"runtime"
	"sync"
	"time"
	"unsafe"
)

var pCoUninitialize = ole32.NewProc("CoUninitialize")

// Results from Windows land here: package memory never moves, unlike a goroutine's stack. Guarded by volMu.
var volOut struct {
	p uintptr
	f float32
	n int32
}

func outP() uintptr { volOut.p = 0; return uintptr(unsafe.Pointer(&volOut.p)) }

var gEndpoint, gSessions, gSimple = guid(iidEndpointVolume), guid(iidSessionManager2), guid(iidSimpleAudioVolume)

const (
	clsidMMDeviceEnum    = "{BCDE0395-E52F-467C-8E3D-C4579291692E}"
	iidMMDeviceEnum      = "{A95664D2-9614-4F35-A746-DE8DB63617E6}"
	iidEndpointVolume    = "{5CDF2C82-841E-4546-9722-0CF74078229A}"
	iidSessionManager2   = "{77AA99A0-1BD6-484F-8BC7-2C654C9A9B6F}"
	iidSimpleAudioVolume = "{87CE5498-68D6-44E5-9215-6DA47EF883D8}"
)

var volMu sync.Mutex

// defaultOutput returns the default playback device and its ID.
func defaultOutput() (uintptr, string, error) {
	en, err := coCreate(clsidMMDeviceEnum, iidMMDeviceEnum)
	if err != nil {
		return 0, "", err
	}
	defer comRelease(en)
	if hr := comCall(en, 4, 0 /*render*/, 1 /*multimedia*/, outP()); uint32(hr) != 0 || volOut.p == 0 {
		return 0, "", fmt.Errorf("no sound output")
	}
	dev := volOut.p
	if hr := comCall(dev, 5, outP()); uint32(hr) != 0 || volOut.p == 0 {
		comRelease(dev)
		return 0, "", fmt.Errorf("no sound output")
	}
	id := volOut.p
	s := utf16PtrToString(id)
	call(pCoTaskMemFree, id)
	return dev, s, nil
}

func activate(dev uintptr, iid *GUID) uintptr {
	if hr := comCall(dev, 3, uintptr(unsafe.Pointer(iid)), 1, 0, outP()); uint32(hr) != 0 {
		return 0
	}
	return volOut.p
}

// appVolumes returns the volume control of every app that has sound open on the device.
func appVolumes(dev uintptr) []uintptr {
	mgr := activate(dev, gSessions)
	if mgr == 0 {
		return nil
	}
	defer comRelease(mgr)
	if hr := comCall(mgr, 5, outP()); uint32(hr) != 0 || volOut.p == 0 {
		return nil
	}
	list := volOut.p
	defer comRelease(list)
	volOut.n = 0
	comCall(list, 3, uintptr(unsafe.Pointer(&volOut.n)))
	n := volOut.n
	var out []uintptr
	for i := int32(0); i < n; i++ {
		if hr := comCall(list, 4, uintptr(i), outP()); uint32(hr) != 0 || volOut.p == 0 {
			continue
		}
		ctl := volOut.p
		if hr := comCall(ctl, 0, uintptr(unsafe.Pointer(gSimple)), outP()); uint32(hr) == 0 && volOut.p != 0 {
			out = append(out, volOut.p)
		}
		comRelease(ctl)
	}
	return out
}

func stepApps(dev uintptr, up bool) {
	vols := appVolumes(dev)
	var cur []float32
	var use []uintptr
	for _, v := range vols {
		defer comRelease(v)
		if hr := comCall(v, 4, uintptr(unsafe.Pointer(&volOut.f))); uint32(hr) == 0 {
			cur, use = append(cur, volOut.f), append(use, v)
		}
	}
	if len(use) == 0 {
		app.toast("Your headset keeps Windows at 100%, and no app is playing sound to turn up or down.", false)
		return
	}
	next, level := stepVolumes(cur, up)
	for i, v := range use {
		comCall(v, 3, uintptr(math.Float32bits(next[i])), 0)
	}
	app.toast(fmt.Sprintf("App volume %d%% (your headset keeps Windows itself at 100%%)", int(level*100+0.5)), false)
}

// pressVolume turns the current output up or down: an Arctis Nova Pro Wireless through its base station, anything
// else with the Windows volume key. An output that holds Windows at 100% gets the running apps turned instead.
func pressVolume(code string) {
	volMu.Lock()
	defer volMu.Unlock()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if hr := uint32(call(pCoInitializeEx, 0, 0)); hr == 0 || hr == 1 {
		defer call(pCoUninitialize)
	}
	up := code == "VOL_UP"
	dev, id, err := defaultOutput()
	if err != nil {
		sendMediaKey(code)
		return
	}
	defer comRelease(dev)
	name := deviceName(dev)
	if isArctisOutput(name) {
		if pct, err := stepArctis(up); err == nil {
			app.toast(fmt.Sprintf("Headset volume %d%% (Arctis Nova Pro)", pct), false)
			return
		}
	}
	ep := activate(dev, gEndpoint)
	if ep == 0 {
		sendMediaKey(code)
		return
	}
	defer comRelease(ep)
	level := func() float32 {
		if hr := comCall(ep, 9, uintptr(unsafe.Pointer(&volOut.f))); uint32(hr) != 0 {
			return -1
		}
		return volOut.f
	}
	full := level() > 0.995
	if full && app.cfg.Settings.FixedVolume == id {
		stepApps(dev, up)
		return
	}
	sendMediaKey(code)
	if !full || up {
		time.Sleep(120 * time.Millisecond)
		if v := level(); v >= 0 && name != "" {
			app.toast(fmt.Sprintf("Windows volume %d%% (%s)", int(v*100+0.5), name), false)
		}
		return
	}
	time.Sleep(250 * time.Millisecond)
	if level() > 0.995 { // still at 100% after "volume down": this output doesn't take Windows' volume
		app.uiDo(func() { app.cfg.Settings.FixedVolume = id; app.save() })
		stepApps(dev, up)
	}
}
