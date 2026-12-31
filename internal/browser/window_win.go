//go:build windows

package browser

import (
	"fmt"
	"math"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32DLL       = windows.NewLazySystemDLL("kernel32.dll")
	procGetModuleH    = kernel32DLL.NewProc("GetModuleHandleW")
	user32DLL              = windows.NewLazySystemDLL("user32.dll")
	procGetWindowRect      = user32DLL.NewProc("GetWindowRect")
	procSetWindowPos       = user32DLL.NewProc("SetWindowPos")
	procLoadImageW         = user32DLL.NewProc("LoadImageW")
	procSendMessageW       = user32DLL.NewProc("SendMessageW")
	procAdjustWindowRect   = user32DLL.NewProc("AdjustWindowRect")
	procSystemParametersInfo = user32DLL.NewProc("SystemParametersInfoW")
)

const (
	swpNoMove           = 0x0002
	swpNoZOrder         = 0x0004
	wmSetIcon           = 0x0080
	iconSmall           = 0
	iconBig             = 1
	imageIcon           = 1
	lrDefaultSz         = 0x00000040
	lrShared            = 0x00008000
	wsOverlappedWindow  = 0x00CF0000
	spiGetWorkArea      = 0x0030
	minWindowWidthPx    = 240
	minWindowHeightPx   = 360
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

// calcScaledWindowSize scales the base (100% zoom) outer window dimensions proportionally
// to the saved zoom ratio while preserving Win32 non-client border/titlebar overhead
// and clamping cleanly within the primary monitor's usable work area.
func calcScaledWindowSize(baseW, baseH uint, zoom float64) (uint, uint) {
	if baseW == 0 {
		baseW = 496
	}
	if baseH == 0 {
		baseH = 960
	}
	if zoom <= 0 || math.IsNaN(zoom) || math.IsInf(zoom, 0) {
		zoom = 1.0
	}

	frameW, frameH := 16, 39
	probe := winRect{Left: 0, Top: 0, Right: 100, Bottom: 100}
	if ret, _, _ := procAdjustWindowRect.Call(uintptr(unsafe.Pointer(&probe)), wsOverlappedWindow, 0); ret != 0 {
		fw := int(probe.Right-probe.Left) - 100
		fh := int(probe.Bottom-probe.Top) - 100
		if fw >= 0 && fw <= 64 {
			frameW = fw
		}
		if fh >= 0 && fh <= 120 {
			frameH = fh
		}
	}

	baseClientW := int(baseW) - frameW
	if baseClientW < 200 {
		baseClientW = 200
	}
	baseClientH := int(baseH) - frameH
	if baseClientH < 300 {
		baseClientH = 300
	}

	targetW := int(math.Round(float64(baseClientW)*zoom)) + frameW
	targetH := int(math.Round(float64(baseClientH)*zoom)) + frameH

	var work winRect
	if ret, _, _ := procSystemParametersInfo.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&work)), 0); ret != 0 {
		maxW := int(work.Right - work.Left)
		maxH := int(work.Bottom - work.Top)
		if maxW >= minWindowWidthPx && targetW > maxW {
			targetW = maxW
		}
		if maxH >= minWindowHeightPx && targetH > maxH {
			targetH = maxH
		}
	}

	if targetW < minWindowWidthPx {
		targetW = minWindowWidthPx
	}
	if targetH < minWindowHeightPx {
		targetH = minWindowHeightPx
	}
	return uint(targetW), uint(targetH)
}

// SetDrawerOpen expands, collapses, or switches the right-side panel (tool, Tarou, or native GBF sub-view)
// while smoothly resizing the Win32 window to keep the left main GBF game area stationary.
func (h *Host) SetDrawerOpen(open bool, panelCSSWidth float64, dpr float64, isSubView bool) bool {
	h.drawerMu.Lock()
	if dpr <= 0 {
		dpr = 1.0
	}
	if panelCSSWidth <= 0 {
		if isSubView {
			panelCSSWidth = 480
		} else {
			panelCSSWidth = 360
		}
	}

	var newDelta int32
	if open {
		newDelta = int32(math.Round(panelCSSWidth * dpr))
	} else {
		newDelta = 0
		isSubView = false
	}

	diff := newDelta - h.drawerDeltaPx
	prevSub := h.subViewActive
	h.drawerOpen = open
	h.drawerDeltaPx = newDelta
	h.subViewActive = open && isSubView
	subActive := h.subViewActive
	h.drawerMu.Unlock()

	if (diff != 0 || prevSub != subActive) && h.wv != nil {
		subW := 0
		if subActive {
			subW = int(newDelta)
		}
		zoom, brightness := 1.0, 1.0
		if h.uiSettings != nil {
			s := h.uiSettings.Get()
			zoom, brightness = s.Zoom, s.Brightness
		}
		h.wv.Dispatch(func() {
			// Hide native sub-view before shrinking window; widen window before showing native sub-view.
			if !subActive {
				h.wv.SubSetLayout(false, 0, "")
			}
			if diff != 0 {
				hwnd := uintptr(h.wv.Window())
				if hwnd != 0 {
					var r winRect
					if ret, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r))); ret != 0 {
						newW := (r.Right - r.Left) + diff
						curH := r.Bottom - r.Top
						if newW < minWindowWidthPx {
							newW = minWindowWidthPx
						}
						_, _, _ = procSetWindowPos.Call(
							hwnd,
							0,
							0, 0,
							uintptr(newW), uintptr(curH),
							swpNoMove|swpNoZOrder,
						)
					}
				}
			}
			if subActive {
				h.wv.SubSetLayout(true, subW, subViewDefaultURL)
				h.wv.SubEval(fmt.Sprintf("if (typeof window.__gbfSubApplyVisuals === 'function') window.__gbfSubApplyVisuals(%.4f, %.4f);", zoom, brightness))
			}
		})
	}
	return open
}

// UpdateDrawerWidth adjusts the expanded window width smoothly when zoom changes while a right panel is open.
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
		if h.subViewActive {
			panelCSSWidth = 480
		} else {
			panelCSSWidth = 360
		}
	}
	newDelta := int32(math.Round(panelCSSWidth * dpr))
	diff := newDelta - h.drawerDeltaPx
	h.drawerDeltaPx = newDelta
	subActive := h.subViewActive
	h.drawerMu.Unlock()

	if diff != 0 && h.wv != nil {
		subW := int(newDelta)
		h.wv.Dispatch(func() {
			hwnd := uintptr(h.wv.Window())
			if hwnd != 0 {
				var r winRect
				if ret, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r))); ret != 0 {
					newW := (r.Right - r.Left) + diff
					curH := r.Bottom - r.Top
					if newW < minWindowWidthPx {
						newW = minWindowWidthPx
					}
					_, _, _ = procSetWindowPos.Call(
						hwnd,
						0,
						0, 0,
						uintptr(newW), uintptr(curH),
						swpNoMove|swpNoZOrder,
					)
				}
			}
			if subActive {
				h.wv.SubSetLayout(true, subW, subViewDefaultURL)
			}
		})
	}
}

// IsDrawerOpen returns whether any right sidebar/sub-view is currently expanded.
func (h *Host) IsDrawerOpen() bool {
	h.drawerMu.Lock()
	defer h.drawerMu.Unlock()
	return h.drawerOpen
}

// IsSubViewActive returns whether the right-side secondary GBF view is currently visible.
func (h *Host) IsSubViewActive() bool {
	h.drawerMu.Lock()
	defer h.drawerMu.Unlock()
	return h.drawerOpen && h.subViewActive
}
