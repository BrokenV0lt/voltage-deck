//go:build windows

package main

// Win32 bindings through syscall only (no third-party packages).

import (
	"syscall"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	comdlg32 = syscall.NewLazyDLL("comdlg32.dll")
	winmm    = syscall.NewLazyDLL("winmm.dll")
	advapi32 = syscall.NewLazyDLL("advapi32.dll")
	comctl32 = syscall.NewLazyDLL("comctl32.dll")
	dwmapi   = syscall.NewLazyDLL("dwmapi.dll")
	uxtheme  = syscall.NewLazyDLL("uxtheme.dll")
	ole32    = syscall.NewLazyDLL("ole32.dll")

	pRegisterClassExW         = user32.NewProc("RegisterClassExW")
	pCreateWindowExW          = user32.NewProc("CreateWindowExW")
	pDefWindowProcW           = user32.NewProc("DefWindowProcW")
	pGetMessageW              = user32.NewProc("GetMessageW")
	pTranslateMessage         = user32.NewProc("TranslateMessage")
	pDispatchMessageW         = user32.NewProc("DispatchMessageW")
	pIsDialogMessageW         = user32.NewProc("IsDialogMessageW")
	pPostQuitMessage          = user32.NewProc("PostQuitMessage")
	pPostMessageW             = user32.NewProc("PostMessageW")
	pSendMessageW             = user32.NewProc("SendMessageW")
	pShowWindow               = user32.NewProc("ShowWindow")
	pUpdateWindow             = user32.NewProc("UpdateWindow")
	pDestroyWindow            = user32.NewProc("DestroyWindow")
	pMoveWindow               = user32.NewProc("MoveWindow")
	pSetWindowTextW           = user32.NewProc("SetWindowTextW")
	pGetWindowTextW           = user32.NewProc("GetWindowTextW")
	pGetWindowTextLengthW     = user32.NewProc("GetWindowTextLengthW")
	pInvalidateRect           = user32.NewProc("InvalidateRect")
	pBeginPaint               = user32.NewProc("BeginPaint")
	pEndPaint                 = user32.NewProc("EndPaint")
	pGetClientRect            = user32.NewProc("GetClientRect")
	pAdjustWindowRectEx       = user32.NewProc("AdjustWindowRectEx")
	pFillRect                 = user32.NewProc("FillRect")
	pDrawTextW                = user32.NewProc("DrawTextW")
	pLoadCursorW              = user32.NewProc("LoadCursorW")
	pLoadIconW                = user32.NewProc("LoadIconW")
	pLoadImageW               = user32.NewProc("LoadImageW")
	pSetTimer                 = user32.NewProc("SetTimer")
	pKillTimer                = user32.NewProc("KillTimer")
	pRegisterHotKey           = user32.NewProc("RegisterHotKey")
	pUnregisterHotKey         = user32.NewProc("UnregisterHotKey")
	pSendInput                = user32.NewProc("SendInput")
	pMapVirtualKeyW           = user32.NewProc("MapVirtualKeyW")
	pGetAsyncKeyState         = user32.NewProc("GetAsyncKeyState")
	pSetWindowsHookExW        = user32.NewProc("SetWindowsHookExW")
	pUnhookWindowsHookEx      = user32.NewProc("UnhookWindowsHookEx")
	pCallNextHookEx           = user32.NewProc("CallNextHookEx")
	pGetForegroundWindow      = user32.NewProc("GetForegroundWindow")
	pSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	pGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
	pEnableWindow             = user32.NewProc("EnableWindow")
	pIsWindowVisible          = user32.NewProc("IsWindowVisible")
	pIsWindow                 = user32.NewProc("IsWindow")
	pGetParent                = user32.NewProc("GetParent")
	pScreenToClient           = user32.NewProc("ScreenToClient")
	pCreatePatternBrush       = gdi32.NewProc("CreatePatternBrush")
	pSetBrushOrgEx            = gdi32.NewProc("SetBrushOrgEx")
	pIsIconic                 = user32.NewProc("IsIconic")
	pSetFocus                 = user32.NewProc("SetFocus")
	pCreatePopupMenu          = user32.NewProc("CreatePopupMenu")
	pAppendMenuW              = user32.NewProc("AppendMenuW")
	pTrackPopupMenu           = user32.NewProc("TrackPopupMenu")
	pDestroyMenu              = user32.NewProc("DestroyMenu")
	pGetCursorPos             = user32.NewProc("GetCursorPos")
	pFindWindowW              = user32.NewProc("FindWindowW")
	pRegisterWindowMessageW   = user32.NewProc("RegisterWindowMessageW")
	pGetSystemMetrics         = user32.NewProc("GetSystemMetrics")
	pSystemParametersInfoW    = user32.NewProc("SystemParametersInfoW")
	pSetProcessDPIAware       = user32.NewProc("SetProcessDPIAware")
	pGetDC                    = user32.NewProc("GetDC")
	pReleaseDC                = user32.NewProc("ReleaseDC")
	pEnumWindows              = user32.NewProc("EnumWindows")
	pSetWindowPos             = user32.NewProc("SetWindowPos")
	pGetWindowRect            = user32.NewProc("GetWindowRect")
	pSetCapture               = user32.NewProc("SetCapture")
	pReleaseCapture           = user32.NewProc("ReleaseCapture")
	pClientToScreen           = user32.NewProc("ClientToScreen")
	pGetClassNameW            = user32.NewProc("GetClassNameW")
	pSetCursor                = user32.NewProc("SetCursor")
	pMessageBoxW              = user32.NewProc("MessageBoxW")
	pFrameRect                = user32.NewProc("FrameRect")

	pCreateSolidBrush       = gdi32.NewProc("CreateSolidBrush")
	pCreatePen              = gdi32.NewProc("CreatePen")
	pSelectObject           = gdi32.NewProc("SelectObject")
	pDeleteObject           = gdi32.NewProc("DeleteObject")
	pGetStockObject         = gdi32.NewProc("GetStockObject")
	pRoundRect              = gdi32.NewProc("RoundRect")
	pPolygon                = gdi32.NewProc("Polygon")
	pPolyline               = gdi32.NewProc("Polyline")
	pEllipse                = gdi32.NewProc("Ellipse")
	pSetTextColor           = gdi32.NewProc("SetTextColor")
	pSetBkColor             = gdi32.NewProc("SetBkColor")
	pSetBkMode              = gdi32.NewProc("SetBkMode")
	pCreateFontW            = gdi32.NewProc("CreateFontW")
	pCreateCompatibleDC     = gdi32.NewProc("CreateCompatibleDC")
	pCreateCompatibleBitmap = gdi32.NewProc("CreateCompatibleBitmap")
	pBitBlt                 = gdi32.NewProc("BitBlt")
	pDeleteDC               = gdi32.NewProc("DeleteDC")
	pGetDeviceCaps          = gdi32.NewProc("GetDeviceCaps")
	pGetTextExtentPoint32W  = gdi32.NewProc("GetTextExtentPoint32W")

	pGetModuleHandleW           = kernel32.NewProc("GetModuleHandleW")
	pGetModuleFileNameW         = kernel32.NewProc("GetModuleFileNameW")
	pCreateMutexW               = kernel32.NewProc("CreateMutexW")
	pGetLastError               = kernel32.NewProc("GetLastError")
	pGetLogicalDriveStringsW    = kernel32.NewProc("GetLogicalDriveStringsW")
	pGetDriveTypeW              = kernel32.NewProc("GetDriveTypeW")
	pGetVolumeInformationW      = kernel32.NewProc("GetVolumeInformationW")
	pSetErrorMode               = kernel32.NewProc("SetErrorMode")
	pOpenProcess                = kernel32.NewProc("OpenProcess")
	pCloseHandle                = kernel32.NewProc("CloseHandle")
	pCreateFileW                = kernel32.NewProc("CreateFileW")
	pQueryFullProcessImageNameW = kernel32.NewProc("QueryFullProcessImageNameW")
	pGetCurrentProcessId        = kernel32.NewProc("GetCurrentProcessId")
	pGetProcAddress             = kernel32.NewProc("GetProcAddress")
	pLoadLibraryW               = kernel32.NewProc("LoadLibraryW")

	pShellExecuteW    = shell32.NewProc("ShellExecuteW")
	pShellNotifyIconW = shell32.NewProc("Shell_NotifyIconW")

	pGetOpenFileNameW = comdlg32.NewProc("GetOpenFileNameW")
	pGetSaveFileNameW = comdlg32.NewProc("GetSaveFileNameW")

	pMciSendStringW = winmm.NewProc("mciSendStringW")

	pRegOpenKeyExW    = advapi32.NewProc("RegOpenKeyExW")
	pRegSetValueExW   = advapi32.NewProc("RegSetValueExW")
	pRegDeleteValueW  = advapi32.NewProc("RegDeleteValueW")
	pRegQueryValueExW = advapi32.NewProc("RegQueryValueExW")
	pRegCloseKey      = advapi32.NewProc("RegCloseKey")

	pInitCommonControlsEx  = comctl32.NewProc("InitCommonControlsEx")
	pDwmSetWindowAttribute = dwmapi.NewProc("DwmSetWindowAttribute")
	pSetWindowTheme        = uxtheme.NewProc("SetWindowTheme")
	pCoInitializeEx        = ole32.NewProc("CoInitializeEx")
)

func call(p *syscall.LazyProc, a ...uintptr) uintptr {
	if p.Find() != nil {
		return 0
	}
	r, _, _ := p.Call(a...)
	return r
}

func wstr(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }
func wptr(s string) uintptr { return uintptr(unsafe.Pointer(wstr(s))) }

const (
	WS_OVERLAPPED       = 0x00000000
	WS_CAPTION          = 0x00C00000
	WS_SYSMENU          = 0x00080000
	WS_MINIMIZEBOX      = 0x00020000
	WS_CHILD            = 0x40000000
	WS_VISIBLE          = 0x10000000
	WS_TABSTOP          = 0x00010000
	WS_VSCROLL          = 0x00200000
	WS_BORDER           = 0x00800000
	WS_CLIPCHILDREN     = 0x02000000
	WS_POPUP            = 0x80000000
	WS_EX_CLIENTEDGE    = 0x00000200
	WS_EX_DLGMODALFRAME = 0x00000001
	WS_EX_TOOLWINDOW    = 0x00000080
	WS_EX_CONTROLPARENT = 0x00010000

	ES_AUTOHSCROLL       = 0x0080
	ES_MULTILINE         = 0x0004
	ES_WANTRETURN        = 0x1000
	ES_AUTOVSCROLL       = 0x0040
	ES_PASSWORD          = 0x0020
	ES_NUMBER            = 0x2000
	CBS_DROPDOWN         = 0x0002
	CBS_DROPDOWNLIST     = 0x0003
	CBS_AUTOHSCROLL      = 0x0040
	LBS_NOTIFY           = 0x0001
	LBS_NOINTEGRALHEIGHT = 0x0100
	BS_OWNERDRAW         = 0x000B
	SS_LEFT              = 0x0000
	SS_NOTIFY            = 0x0100

	WM_CREATE          = 0x0001
	WM_DESTROY         = 0x0002
	WM_SIZE            = 0x0005
	WM_SETFOCUS        = 0x0007
	WM_PAINT           = 0x000F
	WM_CLOSE           = 0x0010
	WM_ERASEBKGND      = 0x0014
	WM_SETCURSOR       = 0x0020
	WM_GETMINMAXINFO   = 0x0024
	WM_SETFONT         = 0x0030
	WM_NOTIFY          = 0x004E
	WM_KEYDOWN         = 0x0100
	WM_SYSKEYDOWN      = 0x0104
	WM_COMMAND         = 0x0111
	WM_TIMER           = 0x0113
	WM_MOUSEMOVE       = 0x0200
	WM_LBUTTONDOWN     = 0x0201
	WM_LBUTTONUP       = 0x0202
	WM_LBUTTONDBLCLK   = 0x0203
	WM_RBUTTONUP       = 0x0205
	WM_HOTKEY          = 0x0312
	WM_DRAWITEM        = 0x002B
	WM_CTLCOLOREDIT    = 0x0133
	WM_CTLCOLORLISTBOX = 0x0134
	WM_CTLCOLORBTN     = 0x0135
	WM_CTLCOLORSTATIC  = 0x0138
	WM_APP             = 0x8000

	CB_ADDSTRING     = 0x0143
	CB_GETCURSEL     = 0x0147
	CB_SETCURSEL     = 0x014E
	CB_RESETCONTENT  = 0x014B
	CB_GETLBTEXT     = 0x0148
	CB_GETLBTEXTLEN  = 0x0149
	CB_SETITEMHEIGHT = 0x0153
	CB_SETMINVISIBLE = 0x1701
	CBN_SELCHANGE    = 1
	CBN_EDITCHANGE   = 5
	LB_ADDSTRING     = 0x0180
	LB_GETCURSEL     = 0x0188
	LB_SETCURSEL     = 0x0186
	LB_RESETCONTENT  = 0x0184
	LBN_DBLCLK       = 2
	EN_CHANGE        = 0x0300
	BN_CLICKED       = 0
	EM_SETLIMITTEXT  = 0x00C5

	SW_HIDE       = 0
	SW_SHOWNORMAL = 1
	SW_SHOW       = 5
	SW_RESTORE    = 9

	DT_CENTER       = 0x1
	DT_VCENTER      = 0x4
	DT_SINGLELINE   = 0x20
	DT_WORDBREAK    = 0x10
	DT_NOPREFIX     = 0x800
	DT_END_ELLIPSIS = 0x8000
	DT_LEFT         = 0x0
	DT_RIGHT        = 0x2
	DT_CALCRECT     = 0x400

	MOD_ALT      = 0x1
	MOD_CONTROL  = 0x2
	MOD_SHIFT    = 0x4
	MOD_NOREPEAT = 0x4000

	ODS_SELECTED = 0x0001
	ODS_FOCUS    = 0x0010
	ODS_DISABLED = 0x0004

	NIM_ADD         = 0
	NIM_MODIFY      = 1
	NIM_DELETE      = 2
	NIF_MESSAGE     = 1
	NIF_ICON        = 2
	NIF_TIP         = 4
	NIF_INFO        = 0x10
	MF_STRING       = 0
	MF_SEPARATOR    = 0x800
	MF_CHECKED      = 0x8
	MF_GRAYED       = 0x1
	MF_POPUP        = 0x10
	TPM_RETURNCMD   = 0x100
	TPM_RIGHTBUTTON = 0x2
	TPM_BOTTOMALIGN = 0x20

	IDC_ARROW      = 32512
	IDC_HAND       = 32649
	IMAGE_ICON     = 1
	LR_DEFAULTSIZE = 0x40
	LR_SHARED      = 0x8000
)

type POINT struct{ X, Y int32 }
type RECT struct{ Left, Top, Right, Bottom int32 }
type MSG struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      POINT
	Private uint32
}
type WNDCLASSEX struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}
type PAINTSTRUCT struct {
	Hdc       uintptr
	Erase     int32
	RcPaint   RECT
	Restore   int32
	IncUpdate int32
	Reserved  [32]byte
}
type DRAWITEMSTRUCT struct {
	CtlType, CtlID, ItemID, ItemAction, ItemState uint32
	HwndItem, HDC                                 uintptr
	RcItem                                        RECT
	ItemData                                      uintptr
}
type NOTIFYICONDATA struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         [16]byte
	HBalloonIcon     uintptr
}
type OPENFILENAME struct {
	LStructSize       uint32
	HwndOwner         uintptr
	HInstance         uintptr
	LpstrFilter       *uint16
	LpstrCustomFilter *uint16
	NMaxCustFilter    uint32
	NFilterIndex      uint32
	LpstrFile         *uint16
	NMaxFile          uint32
	LpstrFileTitle    *uint16
	NMaxFileTitle     uint32
	LpstrInitialDir   *uint16
	LpstrTitle        *uint16
	Flags             uint32
	NFileOffset       uint16
	NFileExtension    uint16
	LpstrDefExt       *uint16
	LCustData         uintptr
	LpfnHook          uintptr
	LpTemplateName    *uint16
	PvReserved        uintptr
	DwReserved        uint32
	FlagsEx           uint32
}
type KBDLLHOOKSTRUCT struct {
	VkCode, ScanCode, Flags, Time uint32
	ExtraInfo                     uintptr
}
type KEYBDINPUT struct {
	Vk        uint16
	Scan      uint16
	Flags     uint32
	Time      uint32
	ExtraInfo uintptr
}
type INPUT struct {
	Type uint32
	Ki   KEYBDINPUT
	_    [8]byte
}
type MINMAXINFO struct {
	Reserved, MaxSize, MaxPosition, MinTrackSize, MaxTrackSize POINT
}
type SIZE struct{ CX, CY int32 }

func rgb(r, g, b byte) uintptr { return uintptr(r) | uintptr(g)<<8 | uintptr(b)<<16 }
func hexColor(h string) uintptr {
	var r, g, b byte
	if len(h) == 7 && h[0] == '#' {
		p := func(s string) byte {
			v := 0
			for _, c := range s {
				v *= 16
				switch {
				case c >= '0' && c <= '9':
					v += int(c - '0')
				case c >= 'a' && c <= 'f':
					v += int(c-'a') + 10
				case c >= 'A' && c <= 'F':
					v += int(c-'A') + 10
				}
			}
			return byte(v)
		}
		r, g, b = p(h[1:3]), p(h[3:5]), p(h[5:7])
	}
	return rgb(r, g, b)
}

func loword(v uintptr) uint16    { return uint16(v & 0xffff) }
func hiword(v uintptr) uint16    { return uint16((v >> 16) & 0xffff) }
func getXLParam(l uintptr) int32 { return int32(int16(loword(l))) }
func getYLParam(l uintptr) int32 { return int32(int16(hiword(l))) }

func getText(h uintptr) string {
	n := call(pGetWindowTextLengthW, h)
	buf := make([]uint16, n+2)
	call(pGetWindowTextW, h, uintptr(unsafe.Pointer(&buf[0])), n+1)
	return syscall.UTF16ToString(buf)
}
func setText(h uintptr, s string) { call(pSetWindowTextW, h, wptr(s)) }

func comboText(h uintptr, idx int) string {
	n := call(pSendMessageW, h, CB_GETLBTEXTLEN, uintptr(idx), 0)
	if int(n) < 0 || n > 4096 {
		return ""
	}
	buf := make([]uint16, n+2)
	call(pSendMessageW, h, CB_GETLBTEXT, uintptr(idx), uintptr(unsafe.Pointer(&buf[0])))
	return syscall.UTF16ToString(buf)
}

// Uses the undocumented-but-stable uxtheme ordinals so menus and scrollbars follow dark mode.
func enableDarkMenus() {
	h := call(pLoadLibraryW, wptr("uxtheme.dll"))
	if h == 0 {
		return
	}
	if p := call(pGetProcAddress, h, 135); p != 0 { // SetPreferredAppMode
		syscall.SyscallN(p, 1) // AllowDark
	}
	if p := call(pGetProcAddress, h, 136); p != 0 { // FlushMenuThemes
		syscall.SyscallN(p)
	}
}

func darkTitleBar(h uintptr) { styleTitleBar(h) }

func messageBox(h uintptr, text, title string) {
	call(pMessageBoxW, h, wptr(text), wptr(title), 0x40)
}

// utf16PtrToString reads a NUL-terminated UTF-16 string (at most 256 characters) from a pointer Windows passed us.
func utf16PtrToString(p uintptr) string {
	if p == 0 {
		return ""
	}
	buf := make([]uint16, 0, 64)
	for i := 0; i < 256; i++ {
		c := *(*uint16)(unsafe.Pointer(p + uintptr(i)*2))
		if c == 0 {
			break
		}
		buf = append(buf, c)
	}
	return syscall.UTF16ToString(buf)
}
