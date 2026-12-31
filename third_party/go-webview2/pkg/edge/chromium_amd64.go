//go:build windows
// +build windows

package edge

import (
	"unsafe"

	"github.com/jchv/go-webview2/internal/w32"
)

func (e *Chromium) Resize() {
	if e.controller == nil {
		return
	}
	var client w32.Rect
	_, _, _ = w32.User32GetClientRect.Call(e.hwnd, uintptr(unsafe.Pointer(&client)))

	if e.subVisible && e.subWidthPx > 0 {
		totalW := int(client.Right - client.Left)
		subW := e.subWidthPx
		if totalW > 400 {
			if subW > totalW-200 {
				subW = totalW - 200
			}
			if subW < 200 {
				subW = 200
			}
		} else if subW > totalW/2 {
			subW = totalW / 2
		}
		splitX := client.Right - int32(subW)
		mainBounds := w32.Rect{Left: client.Left, Top: client.Top, Right: splitX, Bottom: client.Bottom}
		subBounds := w32.Rect{Left: splitX, Top: client.Top, Right: client.Right, Bottom: client.Bottom}
		_, _, _ = e.controller.vtbl.PutBounds.Call(
			uintptr(unsafe.Pointer(e.controller)),
			uintptr(unsafe.Pointer(&mainBounds)),
		)
		if e.subController != nil {
			_, _, _ = e.subController.vtbl.PutBounds.Call(
				uintptr(unsafe.Pointer(e.subController)),
				uintptr(unsafe.Pointer(&subBounds)),
			)
		}
		return
	}

	_, _, _ = e.controller.vtbl.PutBounds.Call(
		uintptr(unsafe.Pointer(e.controller)),
		uintptr(unsafe.Pointer(&client)),
	)
}
