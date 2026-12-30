//go:build windows

package browser

import (
	"math"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32DLL       = windows.NewLazySystemDLL("kernel32.dll")
	procGetModuleH    = kernel32DLL.NewProc("GetModuleHandleW")
	user32DLL         = windows.NewLazySystemDLL("user32.dll")
	procGetWindowRect = user32DLL.NewProc("GetWindowRect")
	procSetWindowPos  = user32DLL.NewProc("SetWindowPos")
	procLoadImageW    = user32DLL.NewProc("LoadImageW")
	procSendMessageW  = user32DLL.NewProc("SendMessageW")
)

const (
	swpNoMove   = 0x0002
	swpNoZOrder = 0x0004
	wmSetIcon   = 0x0080
	iconSmall   = 0
	iconBig     = 1
	imageIcon   = 1
	lrDefaultSz = 0x00000040
	lrShared    = 0x00008000
)

// applyWindowIcon loads embedded Win32 icon resource #1 (from the .syso file)
// and applies it to both the window title bar (ICON_SMALL) and taskbar (ICON_BIG).
func (h *Host) applyWindowIcon() {
	if h.wv == nil {
		return
	}
	hwnd := uintptr(h.wv.Window())
	if hwnd == 0 {
		return
	}
	hInst, _, _ := procGetModuleH.Call(0)
	if hInst == 0 {
		return
	}
	for id := uintptr(1); id <= 10; id++ {
		hBig, _, _ := procLoadImageW.Call(hInst, id, imageIcon, 48, 48, lrShared)
		if hBig == 0 {
			hBig, _, _ = procLoadImageW.Call(hInst, id, imageIcon, 0, 0, lrDefaultSz|lrShared)
		}
		if hBig != 0 {
			_, _, _ = procSendMessageW.Call(hwnd, wmSetIcon, iconBig, hBig)
			if hSmall, _, _ := procLoadImageW.Call(hInst, id, imageIcon, 16, 16, lrShared); hSmall != 0 {
				_, _, _ = procSendMessageW.Call(hwnd, wmSetIcon, iconSmall, hSmall)
			}
			return
		}
	}
}

type winRect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

// SetDrawerOpen expands or collapses the WebView2 window width to the right
// so the tool sidebar sits beside the game without covering it.
func (h *Host) SetDrawerOpen(open bool, panelCSSWidth float64, dpr float64) bool {
	h.drawerMu.Lock()
	if h.drawerOpen == open {
		cur := h.drawerOpen
		h.drawerMu.Unlock()
		return cur
	}
	if dpr <= 0 {
		dpr = 1.0
	}
	if panelCSSWidth <= 0 {
		panelCSSWidth = 340
	}

	var delta int32
	if open {
		delta = int32(math.Round(panelCSSWidth * dpr))
		h.drawerDeltaPx = delta
		h.drawerOpen = true
	} else {
		delta = -h.drawerDeltaPx
		h.drawerDeltaPx = 0
		h.drawerOpen = false
	}
	h.drawerMu.Unlock()

	if delta != 0 && h.wv != nil {
		h.wv.Dispatch(func() {
			hwnd := uintptr(h.wv.Window())
			if hwnd == 0 {
				return
			}
			var r winRect
			ret, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
			if ret == 0 {
				return
			}
			newW := (r.Right - r.Left) + delta
			curH := r.Bottom - r.Top
			if newW < 360 {
				newW = 360
			}
			_, _, _ = procSetWindowPos.Call(
				hwnd,
				0,
				0, 0,
				uintptr(newW), uintptr(curH),
				swpNoMove|swpNoZOrder,
			)
		})
	}
	return open
}

// UpdateDrawerWidth adjusts the expanded window width smoothly when zoom changes while the sidebar is open.
func (h *Host) UpdateDrawerWidth(panelCSSWidth float64, dpr float64) {
	h.drawerMu.Lock()
	if !h.drawerOpen {
		h.drawerMu.Unlock()
		return
	}
	if dpr <= 0 {
		dpr = 1.0
	}
	if panelCSSWidth <= 0 {
		panelCSSWidth = 340
	}
	newDelta := int32(math.Round(panelCSSWidth * dpr))
	diff := newDelta - h.drawerDeltaPx
	h.drawerDeltaPx = newDelta
	h.drawerMu.Unlock()

	if diff != 0 && h.wv != nil {
		h.wv.Dispatch(func() {
			hwnd := uintptr(h.wv.Window())
			if hwnd == 0 {
				return
			}
			var r winRect
			ret, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
			if ret == 0 {
				return
			}
			newW := (r.Right - r.Left) + diff
			curH := r.Bottom - r.Top
			if newW < 360 {
				newW = 360
			}
			_, _, _ = procSetWindowPos.Call(
				hwnd,
				0,
				0, 0,
				uintptr(newW), uintptr(curH),
				swpNoMove|swpNoZOrder,
			)
		})
	}
}

// IsDrawerOpen returns whether the right tool sidebar is currently expanded.
func (h *Host) IsDrawerOpen() bool {
	h.drawerMu.Lock()
	defer h.drawerMu.Unlock()
	return h.drawerOpen
}
