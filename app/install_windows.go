//go:build windows

package main

// Per-user install (like VS Code's user installer): the exe lives in %LOCALAPPDATA%\Programs\Voltage Deck,
// with "Voltage Deck" shortcuts on the desktop and in the Start menu, an entry in Settings → Apps, and a
// taskbar jump list for switching pages. No admin rights needed.

import (
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const AppUserModelID = "BrokenV0lt.VoltageDeck"
const uninstallKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\VoltageDeck`

var (
	pSetDefaultDllDirectories = kernel32.NewProc("SetDefaultDllDirectories")
	pCoCreateInstance         = ole32.NewProc("CoCreateInstance")
	pCoTaskMemFree            = ole32.NewProc("CoTaskMemFree")
	pSHGetKnownFolderPath     = shell32.NewProc("SHGetKnownFolderPath")
	pSetAppUserModelID        = shell32.NewProc("SetCurrentProcessExplicitAppUserModelID")
	pRegCreateKeyExW          = advapi32.NewProc("RegCreateKeyExW")
	pRegDeleteTreeW           = advapi32.NewProc("RegDeleteTreeW")
	crypt32                   = syscall.NewLazyDLL("crypt32.dll")
	pCryptProtectData         = crypt32.NewProc("CryptProtectData")
	pCryptUnprotectData       = crypt32.NewProc("CryptUnprotectData")
	pLocalFree                = kernel32.NewProc("LocalFree")
)

// Only load DLLs from System32, never from the folder the exe sits in (blocks DLL planting in Downloads).
func init() {
	if pSetDefaultDllDirectories.Find() == nil {
		pSetDefaultDllDirectories.Call(0x00000800) // LOAD_LIBRARY_SEARCH_SYSTEM32
	}
}

// ---------- COM plumbing ----------

type GUID struct {
	Data1        uint32
	Data2, Data3 uint16
	Data4        [8]byte
}

func guid(s string) *GUID {
	s = strings.Trim(s, "{}")
	var g GUID
	var d4 [8]uint32
	fmt.Sscanf(s, "%08x-%04x-%04x-%02x%02x-%02x%02x%02x%02x%02x%02x", &g.Data1, &g.Data2, &g.Data3,
		&d4[0], &d4[1], &d4[2], &d4[3], &d4[4], &d4[5], &d4[6], &d4[7])
	for i := range d4 {
		g.Data4[i] = byte(d4[i])
	}
	return &g
}

func comCall(obj uintptr, idx int, args ...uintptr) uintptr {
	vtbl := *(*uintptr)(unsafe.Pointer(obj))
	fn := *(*uintptr)(unsafe.Pointer(vtbl + uintptr(idx)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{obj}, args...)...)
	return r
}
func comRelease(obj uintptr) {
	if obj != 0 {
		comCall(obj, 2)
	}
}
func coCreate(clsid, iid string) (uintptr, error) {
	var obj uintptr
	if hr := call(pCoCreateInstance, uintptr(unsafe.Pointer(guid(clsid))), 0, 1 /*CLSCTX_INPROC_SERVER*/, uintptr(unsafe.Pointer(guid(iid))), uintptr(unsafe.Pointer(&obj))); hr != 0 {
		return 0, fmt.Errorf("COM error 0x%08x", uint32(hr))
	}
	return obj, nil
}

const (
	clsidShellLink   = "{00021401-0000-0000-C000-000000000046}"
	iidShellLinkW    = "{000214F9-0000-0000-C000-000000000046}"
	iidPersistFile   = "{0000010b-0000-0000-C000-000000000046}"
	iidPropertyStore = "{886d8eeb-8cf2-4446-8d02-cdba1dbdcf99}"
	clsidDestList    = "{77f10cf0-3db5-4966-b520-b7c54fd35ed6}"
	iidDestList      = "{6332debf-87b5-4670-90c0-5e57b408a49e}"
	clsidObjColl     = "{2d3468c1-36a7-43b6-ac24-d3f02fd9607a}"
	iidObjColl       = "{5632b1a4-e38a-400a-928a-d4cd63230295}"
	iidObjArray      = "{92CA9DCD-5622-4bba-A805-5E9F541BD8C9}"
)

type propKey struct {
	Fmtid GUID
	Pid   uint32
}
type propVariant struct {
	Vt         uint16
	r1, r2, r3 uint16
	Ptr        uintptr
	pad        uintptr
}

func setStringProp(store uintptr, key *propKey, v string) {
	pv := propVariant{Vt: 31 /*VT_LPWSTR*/, Ptr: uintptr(unsafe.Pointer(wstr(v)))}
	comCall(store, 6, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(&pv)))
}

var (
	pkeyTitle = &propKey{*guid("{F29F85E0-4FF9-1068-AB91-08002B27B3D9}"), 2}
	pkeyAppID = &propKey{*guid("{9F4C2855-9F79-4B39-A8D0-E1D42DE1D5F3}"), 5}
)

// newShellLink makes an IShellLinkW pointing at the exe. Caller releases it.
func newShellLink(target, args, desc, title string) (uintptr, error) {
	sl, err := coCreate(clsidShellLink, iidShellLinkW)
	if err != nil {
		return 0, err
	}
	comCall(sl, 20, wptr(target))              // SetPath
	comCall(sl, 9, wptr(filepath.Dir(target))) // SetWorkingDirectory
	comCall(sl, 17, wptr(appIconPath()), 0)    // SetIconLocation (the custom icon, if the user picked one)
	if args != "" {
		comCall(sl, 11, wptr(args)) // SetArguments
	}
	if desc != "" {
		comCall(sl, 7, wptr(desc)) // SetDescription
	}
	var store uintptr
	if comCall(sl, 0, uintptr(unsafe.Pointer(guid(iidPropertyStore))), uintptr(unsafe.Pointer(&store))) == 0 {
		setStringProp(store, pkeyAppID, AppUserModelID)
		if title != "" {
			setStringProp(store, pkeyTitle, title)
		}
		comCall(store, 7) // Commit
		comRelease(store)
	}
	return sl, nil
}

func createShortcut(lnkPath, target, desc string) error {
	sl, err := newShellLink(target, "", desc, "")
	if err != nil {
		return err
	}
	defer comRelease(sl)
	var pf uintptr
	if hr := comCall(sl, 0, uintptr(unsafe.Pointer(guid(iidPersistFile))), uintptr(unsafe.Pointer(&pf))); hr != 0 {
		return fmt.Errorf("COM error 0x%08x", uint32(hr))
	}
	defer comRelease(pf)
	if hr := comCall(pf, 6, wptr(lnkPath), 1); hr != 0 { // IPersistFile::Save
		return fmt.Errorf("couldn't save shortcut (0x%08x)", uint32(hr))
	}
	return nil
}

// ---------- known folders ----------

const (
	folderDesktop   = "{B4BFCC3A-DB2C-424C-B029-7FE99A87C641}"
	folderPrograms  = "{A77F5D77-2E2B-44C3-A6A2-ABA601054A51}"
	folderLocalApp  = "{F1B32785-6FBA-4FCF-9D55-7B8E7F157091}"
	folderDocuments = "{FDD39AD0-238F-46AF-ADB4-6C85480369C7}"
)

func knownFolder(id string) string {
	var p *uint16
	if call(pSHGetKnownFolderPath, uintptr(unsafe.Pointer(guid(id))), 0, 0, uintptr(unsafe.Pointer(&p))) != 0 || p == nil {
		return ""
	}
	defer call(pCoTaskMemFree, uintptr(unsafe.Pointer(p)))
	return syscall.UTF16ToString((*[1 << 15]uint16)(unsafe.Pointer(p))[:])
}

func installDir() string {
	return filepath.Join(knownFolder(folderLocalApp), "Programs", "Voltage Deck")
}
func installedExe() string    { return filepath.Join(installDir(), "Voltage Deck.exe") }
func desktopShortcut() string { return filepath.Join(knownFolder(folderDesktop), "Voltage Deck.lnk") }
func startShortcut() string   { return filepath.Join(knownFolder(folderPrograms), "Voltage Deck.lnk") }

func samePath(a, b string) bool {
	ca, _ := filepath.Abs(a)
	cb, _ := filepath.Abs(b)
	return strings.EqualFold(filepath.Clean(ca), filepath.Clean(cb))
}

// ---------- install / uninstall ----------

// maybeInstall runs when the exe is started from anywhere other than its install folder (e.g. Downloads or
// the desktop). It installs (or upgrades) the per-user copy, then hands over to it. Returns true if this
// process should exit.
func maybeInstall() bool {
	self := exePath()
	dst := installedExe()
	if installDir() == "" || samePath(self, dst) || hasArg("--portable") {
		return false
	}
	// close a running installed copy so its exe can be replaced
	closeRunningCopy()
	if err := installFiles(self, dst); err != nil {
		messageBox(0, "Voltage Deck couldn't install itself:\n\n"+err.Error()+"\n\nIt will run from where it is instead.", AppName)
		return false
	}
	args := "--installed"
	// an exe left on the desktop is replaced by the "Voltage Deck" shortcut, so tidy it away
	if samePath(filepath.Dir(self), knownFolder(folderDesktop)) {
		args += ` --cleanup "` + self + `"`
	}
	for _, a := range os.Args[1:] {
		if a == "--tray" {
			args += " --tray"
		}
	}
	call(pShellExecuteW, 0, wptr("open"), wptr(dst), wptr(args), wptr(installDir()), SW_SHOWNORMAL)
	return true
}

func installFiles(self, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	src, err := os.Open(self)
	if err != nil {
		return err
	}
	defer src.Close()
	tmp := dst + ".new"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, src); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	out.Close()
	os.Remove(dst + ".old")
	if _, err := os.Stat(dst); err == nil {
		if err := os.Rename(dst, dst+".old"); err != nil {
			os.Remove(tmp)
			return fmt.Errorf("the installed copy is still running — quit it from the tray and try again")
		}
	}
	if err := os.Rename(tmp, dst); err != nil {
		return err
	}
	return nil
}

// finishInstall runs inside the installed copy: shortcuts, Apps entry, and moving "start with Windows" over.
func finishInstall() {
	exe := exePath()
	call(pCoInitializeEx, 0, 2)
	createShortcut(desktopShortcut(), exe, "Customize and run your Voltage Deck")
	createShortcut(startShortcut(), exe, "Customize and run your Voltage Deck")
	registerUninstall(exe)
	if cfgStartsWithWindows() {
		setStartWithWindows(true)
	}
}

func cfgStartsWithWindows() bool {
	c, err := LoadConfig(filepath.Join(ConfigDir(), "config.json"))
	return err == nil && c.Settings.StartWithWindows
}

func regSetString(hk uintptr, name, v string) {
	u, _ := syscall.UTF16FromString(v)
	call(pRegSetValueExW, hk, wptr(name), 0, 1, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)*2))
}
func regSetDword(hk uintptr, name string, v uint32) {
	call(pRegSetValueExW, hk, wptr(name), 0, 4, uintptr(unsafe.Pointer(&v)), 4)
}

func registerUninstall(exe string) {
	var hk uintptr
	if call(pRegCreateKeyExW, HKEY_CURRENT_USER, wptr(uninstallKey), 0, 0, 0, 0x20006 /*KEY_WRITE*/, 0, uintptr(unsafe.Pointer(&hk)), 0) != 0 {
		return
	}
	defer call(pRegCloseKey, hk)
	registerShareType(exe)
	regSetString(hk, "DisplayName", AppName)
	regSetString(hk, "DisplayVersion", AppVersion)
	regSetString(hk, "Publisher", "BrokenV0lt")
	regSetString(hk, "DisplayIcon", appIconPath())
	regSetString(hk, "InstallLocation", filepath.Dir(exe))
	regSetString(hk, "UninstallString", `"`+exe+`" --uninstall`)
	regSetDword(hk, "NoModify", 1)
	regSetDword(hk, "NoRepair", 1)
	if st, err := os.Stat(exe); err == nil {
		regSetDword(hk, "EstimatedSize", uint32(st.Size()/1024))
	}
}

// cleanupOriginal deletes the exe the user double-clicked once that process has exited.
// It also tidies older copies off the desktop, which the "Voltage Deck" shortcut replaces.
func cleanupOriginal(path string) {
	desk := knownFolder(folderDesktop)
	targets := []string{}
	if path != "" && !samePath(path, exePath()) && strings.EqualFold(filepath.Ext(path), ".exe") && samePath(filepath.Dir(path), desk) {
		targets = append(targets, path)
	}
	if desk != "" {
		names := []string{"Voltage Deck.exe"}
		if m, _ := filepath.Glob(filepath.Join(desk, "Voltage Deck Setup*.exe")); len(m) > 0 {
			for _, p := range m {
				names = append(names, filepath.Base(p))
			}
		}
		for _, n := range names {
			if p := filepath.Join(desk, n); !samePath(p, exePath()) {
				targets = append(targets, p)
			}
		}
	}
	go func() {
		for _, t := range targets {
			for i := 0; i < 40; i++ { // the old process may take a moment to exit
				if err := os.Remove(t); err == nil || os.IsNotExist(err) {
					break
				}
				time.Sleep(250 * time.Millisecond)
			}
		}
	}()
}

func runUninstall() {
	if !yesNo(0, "Uninstall Voltage Deck?\n\nYour deck keeps its firmware, so reinstalling later picks up where you left off.", "Uninstall "+AppName) {
		return
	}
	closeRunningCopy()
	keepSettings := !yesNo(0, "Also delete your profiles, keys and settings?\n\nChoose No to keep them in case you reinstall.", "Uninstall "+AppName)
	os.Remove(desktopShortcut())
	os.Remove(startShortcut())
	setStartWithWindows(false)
	call(pRegDeleteTreeW, HKEY_CURRENT_USER, wptr(uninstallKey))
	unregisterShareType()
	if !keepSettings {
		os.RemoveAll(ConfigDir())
	}
	dir := installDir()
	if samePath(filepath.Dir(exePath()), dir) {
		// a running exe can't delete itself: ask cmd to remove the folder a moment after we exit
		cmd := `/c ping 127.0.0.1 -n 3 > nul & rmdir /s /q "` + dir + `"`
		call(pShellExecuteW, 0, wptr("open"), wptr(filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")), wptr(cmd), 0, 0 /*SW_HIDE*/)
	}
	messageBox(0, "Voltage Deck was uninstalled.", AppName)
}

// closeRunningCopy asks a running Voltage Deck to save and exit. If it doesn't within 2 seconds
// it gets WM_DESTROY, which also saves and quits.
func closeRunningCopy() {
	w := call(pFindWindowW, wptr("VoltageDeckMain"), 0)
	if w == 0 {
		return
	}
	call(pPostMessageW, w, WM_QUITFORUPGRADE, 0, 0)
	for i := 0; i < 60 && call(pFindWindowW, wptr("VoltageDeckMain"), 0) != 0; i++ {
		if i == 20 {
			call(pPostMessageW, w, WM_DESTROY, 0, 0)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func hasArg(a string) bool {
	for _, v := range os.Args[1:] {
		if strings.EqualFold(v, a) {
			return true
		}
	}
	return false
}

func argValue(a string) string {
	for i, v := range os.Args[1:] {
		if strings.EqualFold(v, a) && i+2 < len(os.Args) {
			return os.Args[i+2]
		}
	}
	return ""
}

// ---------- taskbar jump list: right-click the taskbar icon to switch pages ----------

func updateJumpList() {
	if app.cfg == nil {
		return
	}
	exe := exePath()
	dl, err := coCreate(clsidDestList, iidDestList)
	if err != nil {
		return
	}
	defer comRelease(dl)
	comCall(dl, 3, wptr(AppUserModelID)) // SetAppID
	var minSlots uint32
	var removed uintptr
	if comCall(dl, 4, uintptr(unsafe.Pointer(&minSlots)), uintptr(unsafe.Pointer(guid(iidObjArray))), uintptr(unsafe.Pointer(&removed))) != 0 {
		return
	}
	comRelease(removed)
	coll, err := coCreate(clsidObjColl, iidObjColl)
	if err != nil {
		comCall(dl, 11) // AbortList
		return
	}
	defer comRelease(coll)
	add := func(title, args string) {
		if sl, err := newShellLink(exe, args, title, title); err == nil {
			comCall(coll, 5, sl) // AddObject
			comRelease(sl)
		}
	}
	p := app.prof()
	for i, pg := range p.Pages {
		t := "Page: " + pg.Name
		if i == app.page {
			t += "  ✓"
		}
		add(t, fmt.Sprintf("--page %d", i+1))
	}
	if len(p.Pages) > 1 {
		add("Next page", "--next-page")
	}
	for i, pr := range app.cfg.Profiles {
		if i != app.cfg.ActiveProfile {
			add("Profile: "+pr.Name, fmt.Sprintf("--profile %d", i+1))
		}
	}
	var arr uintptr
	if comCall(coll, 0, uintptr(unsafe.Pointer(guid(iidObjArray))), uintptr(unsafe.Pointer(&arr))) == 0 {
		comCall(dl, 7, arr) // AddUserTasks
		comRelease(arr)
	}
	comCall(dl, 8) // CommitList
}

// ---------- DPAPI: keep the OBS password encrypted for this Windows account ----------

type dataBlob struct {
	Size uint32
	Data *byte
}

func protectString(s string) string {
	if s == "" {
		return ""
	}
	b := []byte(s)
	in := dataBlob{uint32(len(b)), &b[0]}
	var out dataBlob
	if call(pCryptProtectData, uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0, 0x1 /*UI_FORBIDDEN*/, uintptr(unsafe.Pointer(&out))) == 0 {
		return ""
	}
	defer call(pLocalFree, uintptr(unsafe.Pointer(out.Data)))
	return base64.StdEncoding.EncodeToString(unsafe.Slice(out.Data, out.Size))
}

func unprotectString(s string) string {
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(raw) == 0 {
		return ""
	}
	in := dataBlob{uint32(len(raw)), &raw[0]}
	var out dataBlob
	if call(pCryptUnprotectData, uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0, 0x1, uintptr(unsafe.Pointer(&out))) == 0 {
		return ""
	}
	defer call(pLocalFree, uintptr(unsafe.Pointer(out.Data)))
	return string(unsafe.Slice(out.Data, out.Size))
}
