//go:build windows

package browser

import (
	"sync"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	shell32DLL              = windows.NewLazySystemDLL("shell32.dll")
	procShellNotifyIconW    = shell32DLL.NewProc("Shell_NotifyIconW")
	winmmDLL                = windows.NewLazySystemDLL("winmm.dll")
	procPlaySoundW          = winmmDLL.NewProc("PlaySoundW")
	procMessageBeep         = user32DLL.NewProc("MessageBeep")
	procIsIconic            = user32DLL.NewProc("IsIconic")
	procShowWindow          = user32DLL.NewProc("ShowWindow")
	procSetForegroundWindow = user32DLL.NewProc("SetForegroundWindow")
	procBringWindowToTop    = user32DLL.NewProc("BringWindowToTop")
)

const (
	nimAdd    = 0x00000000
	nimModify = 0x00000001
	nimDelete = 0x00000002

	nifIcon = 0x00000002
	nifTip  = 0x00000004
	nifInfo = 0x00000010

	niifInfo    = 0x00000001
	niifNoSound = 0x00000010

	swRestore = 9

	swpNoSize     = 0x0001
	swpShowWindow = 0x0040

	sndAlias = 0x00010000
	sndAsync = 0x00000001
	mbIconOK = 0x00000040

	trayIconID = 1001
)

// notifyIconDataW matches Win32 NOTIFYICONDATAW (Vista+ layout).
type notifyIconDataW struct {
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
	GuidItem         windows.GUID
	HBalloonIcon     uintptr
}

var (
	trayMu    sync.Mutex
	traySeq   uint64
	trayAdded bool
)

func copyUTF16(dst []uint16, s string) {
	if len(dst) == 0 {
		return
	}
	encoded := utf16.Encode([]rune(s))
	maxLen := len(dst) - 1
	if len(encoded) > maxLen {
		encoded = encoded[:maxLen]
	}
	copy(dst, encoded)
	dst[len(encoded)] = 0
}

func loadAppIconHandle() uintptr {
	hInst, _, _ := procGetModuleH.Call(0)
	if hInst == 0 {
		return 0
	}
	for id := uintptr(1); id <= 10; id++ {
		if h, _, _ := procLoadImageW.Call(hInst, id, imageIcon, 32, 32, lrShared); h != 0 {
			return h
		}
	}
	return 0
}

func playNotificationSound() {
	alias, err := windows.UTF16PtrFromString("SystemNotification")
	if err == nil {
		ret, _, _ := procPlaySoundW.Call(uintptr(unsafe.Pointer(alias)), 0, sndAlias|sndAsync)
		if ret != 0 {
			return
		}
	}
	_, _, _ = procMessageBeep.Call(mbIconOK)
}

func bringWindowToFront(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	if iconic, _, _ := procIsIconic.Call(hwnd); iconic != 0 {
		_, _, _ = procShowWindow.Call(hwnd, swRestore)
	}
	// Briefly toggle HWND_TOPMOST -> HWND_NOTOPMOST so Windows lifts the window above other apps
	// without keeping it permanently pinned on top afterward.
	hwndTopMost := ^uintptr(0)   // (HWND)-1
	hwndNoTopMost := ^uintptr(1) // (HWND)-2
	_, _, _ = procSetWindowPos.Call(hwnd, hwndTopMost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpShowWindow)
	_, _, _ = procSetWindowPos.Call(hwnd, hwndNoTopMost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpShowWindow)
	_, _, _ = procBringWindowToTop.Call(hwnd)
	_, _, _ = procSetForegroundWindow.Call(hwnd)
}

func showWindowsToast(hwnd uintptr, title, message string, withSound bool) {
	if hwnd == 0 {
		return
	}
	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = hwnd
	nid.UID = trayIconID
	nid.UFlags = nifIcon | nifTip | nifInfo
	nid.HIcon = loadAppIconHandle()
	copyUTF16(nid.SzTip[:], "GBF Auto Runner")
	copyUTF16(nid.SzInfoTitle[:], title)
	copyUTF16(nid.SzInfo[:], message)
	nid.DwInfoFlags = niifInfo
	if !withSound {
		nid.DwInfoFlags |= niifNoSound
	}

	trayMu.Lock()
	traySeq++
	mySeq := traySeq
	op := uintptr(nimAdd)
	if trayAdded {
		op = uintptr(nimModify)
	}
	ret, _, _ := procShellNotifyIconW.Call(op, uintptr(unsafe.Pointer(&nid)))
	if ret != 0 {
		trayAdded = true
	} else if op == nimModify {
		// Fallback to NIM_ADD if Explorer restarted and cleared the tray icon.
		if ret2, _, _ := procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid))); ret2 != 0 {
			trayAdded = true
		}
	}
	trayMu.Unlock()

	// Clean up the temporary tray icon after the notification banner has been delivered.
	go func(seq uint64, targetHWND uintptr) {
		time.Sleep(12 * time.Second)
		trayMu.Lock()
		defer trayMu.Unlock()
		if traySeq != seq || !trayAdded {
			return
		}
		var del notifyIconDataW
		del.CbSize = uint32(unsafe.Sizeof(del))
		del.HWnd = targetHWND
		del.UID = trayIconID
		_, _, _ = procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&del)))
		trayAdded = false
	}(mySeq, hwnd)
}

// NotifyScriptDone triggers configured completion alerts (sound, Windows notification, bring-to-front).
func (h *Host) NotifyScriptDone(title, message string) {
	if h == nil || h.uiSettings == nil {
		return
	}
	s := h.uiSettings.Get()
	if !s.NotifyEnabled {
		return
	}
	h.triggerNotification(title, message, s.NotifySound, s.NotifyToast, s.NotifyBringFront)
}

// TestNotification previews the currently saved notification options (even if master switch is off).
func (h *Host) TestNotification() {
	if h == nil || h.uiSettings == nil {
		return
	}
	s := h.uiSettings.Get()
	h.triggerNotification("GBF Auto Runner", "通知测试：脚本完成后将按当前勾选方式提醒你", s.NotifySound, s.NotifyToast, s.NotifyBringFront)
}

func (h *Host) triggerNotification(title, message string, sound, toast, bringFront bool) {
	if sound {
		go playNotificationSound()
	}
	if h.wv == nil || (!toast && !bringFront) {
		return
	}
	h.wv.Dispatch(func() {
		hwnd := uintptr(h.wv.Window())
		if hwnd == 0 {
			return
		}
		if toast {
			// Pass withSound=false when sound was already played explicitly via PlaySoundW so it doesn't double-chime.
			showWindowsToast(hwnd, title, message, false)
		}
		if bringFront {
			bringWindowToFront(hwnd)
		}
	})
}
