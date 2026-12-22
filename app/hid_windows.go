//go:build windows

package main

// Finds the deck as a USB keyboard named "Voltage Deck" (its boot.py sets that name and hides the drive).

import (
	"syscall"
	"unsafe"
)

var (
	hidDLL                        = syscall.NewLazyDLL("hid.dll")
	setupapi                      = syscall.NewLazyDLL("setupapi.dll")
	pHidD_GetHidGuid              = hidDLL.NewProc("HidD_GetHidGuid")
	pHidD_GetProductString        = hidDLL.NewProc("HidD_GetProductString")
	pSetupDiGetClassDevsW         = setupapi.NewProc("SetupDiGetClassDevsW")
	pSetupDiEnumDeviceInterfaces  = setupapi.NewProc("SetupDiEnumDeviceInterfaces")
	pSetupDiGetDeviceInterfaceDtl = setupapi.NewProc("SetupDiGetDeviceInterfaceDetailW")
	pSetupDiDestroyDeviceInfoList = setupapi.NewProc("SetupDiDestroyDeviceInfoList")
)

const DeckUSBProduct = "Voltage Deck"

type spDeviceInterfaceData struct {
	Size     uint32
	Guid     GUID
	Flags    uint32
	Reserved uintptr
}

// voltageDeckHID reports whether a deck is plugged in as a keyboard (normal mode, drive hidden).
func voltageDeckHID() bool {
	var g GUID
	if pHidD_GetHidGuid.Find() != nil || pSetupDiGetClassDevsW.Find() != nil {
		return false
	}
	call(pHidD_GetHidGuid, uintptr(unsafe.Pointer(&g)))
	set := call(pSetupDiGetClassDevsW, uintptr(unsafe.Pointer(&g)), 0, 0, 0x2|0x10 /*PRESENT|DEVICEINTERFACE*/)
	if set == 0 || set == ^uintptr(0) {
		return false
	}
	defer call(pSetupDiDestroyDeviceInfoList, set)
	for i := uintptr(0); i < 256; i++ {
		var d spDeviceInterfaceData
		d.Size = uint32(unsafe.Sizeof(d))
		if call(pSetupDiEnumDeviceInterfaces, set, 0, uintptr(unsafe.Pointer(&g)), i, uintptr(unsafe.Pointer(&d))) == 0 {
			break
		}
		// SP_DEVICE_INTERFACE_DETAIL_DATA_W: DWORD cbSize, then the path (cbSize is 8 on 64-bit Windows)
		buf := make([]byte, 2048)
		*(*uint32)(unsafe.Pointer(&buf[0])) = 8
		if call(pSetupDiGetDeviceInterfaceDtl, set, uintptr(unsafe.Pointer(&d)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0, 0) == 0 {
			continue
		}
		path := (*uint16)(unsafe.Pointer(&buf[4]))
		h := call(pCreateFileW, uintptr(unsafe.Pointer(path)), 0, 0x1|0x2 /*share read|write*/, 0, 3 /*OPEN_EXISTING*/, 0, 0)
		if h == ^uintptr(0) {
			continue
		}
		name := make([]uint16, 127)
		ok := call(pHidD_GetProductString, h, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)*2)) != 0
		call(pCloseHandle, h)
		if ok && IsDeckProduct(syscall.UTF16ToString(name)) {
			return true
		}
	}
	return false
}
