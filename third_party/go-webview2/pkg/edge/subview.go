//go:build windows
// +build windows

package edge

import (
	"log"
	"unsafe"

	"github.com/jchv/go-webview2/internal/w32"
	"golang.org/x/sys/windows"
)

type subControllerCallback struct {
	parent *Chromium
}

func (c *subControllerCallback) QueryInterface(_, _ uintptr) uintptr { return 0 }
func (c *subControllerCallback) AddRef() uintptr                     { return 1 }
func (c *subControllerCallback) Release() uintptr                    { return 1 }

func (c *subControllerCallback) CreateCoreWebView2ControllerCompleted(res uintptr, controller *ICoreWebView2Controller) uintptr {
	e := c.parent
	e.subCreating = false
	if int64(res) < 0 || controller == nil {
		log.Printf("Creating sub WebView2 controller failed with %08x", res)
		return 0
	}

	_, _, _ = controller.vtbl.AddRef.Call(uintptr(unsafe.Pointer(controller)))
	e.subController = controller

	var wv *ICoreWebView2
	_, _, _ = controller.vtbl.GetCoreWebView2.Call(
		uintptr(unsafe.Pointer(controller)),
		uintptr(unsafe.Pointer(&wv)),
	)
	if wv == nil {
		return 0
	}
	_, _, _ = wv.vtbl.AddRef.Call(uintptr(unsafe.Pointer(wv)))
	e.subWebview = wv

	if settings, err := wv.GetSettings(); err == nil && settings != nil {
		_ = settings.PutAreDefaultContextMenusEnabled(false)
		_ = settings.PutAreDevToolsEnabled(e.subDebug)
	}

	if e.subMsgHandler != nil {
		var token _EventRegistrationToken
		_, _, _ = wv.vtbl.AddWebMessageReceived.Call(
			uintptr(unsafe.Pointer(wv)),
			uintptr(unsafe.Pointer(e.subMsgHandler)),
			uintptr(unsafe.Pointer(&token)),
		)
	}

	for _, script := range e.subInitScripts {
		if ptr, err := windows.UTF16PtrFromString(script); err == nil {
			_, _, _ = wv.vtbl.AddScriptToExecuteOnDocumentCreated.Call(
				uintptr(unsafe.Pointer(wv)),
				uintptr(unsafe.Pointer(ptr)),
				0,
			)
		}
	}

	_ = controller.PutIsVisible(e.subVisible)
	e.Resize()

	if e.subPendingURL != "" {
		u := e.subPendingURL
		e.subPendingURL = ""
		if ptr, err := windows.UTF16PtrFromString(u); err == nil {
			_, _, _ = wv.vtbl.Navigate.Call(
				uintptr(unsafe.Pointer(wv)),
				uintptr(unsafe.Pointer(ptr)),
			)
		}
	}

	if len(e.subPendingEvals) > 0 {
		queued := e.subPendingEvals
		e.subPendingEvals = nil
		for _, js := range queued {
			if ptr, err := windows.UTF16PtrFromString(js); err == nil {
				_, _, _ = wv.vtbl.ExecuteScript.Call(
					uintptr(unsafe.Pointer(wv)),
					uintptr(unsafe.Pointer(ptr)),
					0,
				)
			}
		}
	}

	return 0
}

type subMsgCallback struct {
	parent *Chromium
}

func (c *subMsgCallback) QueryInterface(_, _ uintptr) uintptr { return 0 }
func (c *subMsgCallback) AddRef() uintptr                     { return 1 }
func (c *subMsgCallback) Release() uintptr                    { return 1 }

func (c *subMsgCallback) MessageReceived(_ *ICoreWebView2, args *iCoreWebView2WebMessageReceivedEventArgs) uintptr {
	var message *uint16
	_, _, _ = args.vtbl.TryGetWebMessageAsString.Call(
		uintptr(unsafe.Pointer(args)),
		uintptr(unsafe.Pointer(&message)),
	)
	if message != nil {
		msg := w32.Utf16PtrToString(message)
		windows.CoTaskMemFree(unsafe.Pointer(message))
		if c.parent.SubMessageCallback != nil {
			c.parent.SubMessageCallback(msg)
		}
	}
	return 0
}

// SubInit registers an init script to run on every document created in the secondary WebView2 pane.
func (e *Chromium) SubInit(script string) {
	if script == "" {
		return
	}
	e.subInitScripts = append(e.subInitScripts, script)
	if e.subWebview != nil {
		if ptr, err := windows.UTF16PtrFromString(script); err == nil {
			_, _, _ = e.subWebview.vtbl.AddScriptToExecuteOnDocumentCreated.Call(
				uintptr(unsafe.Pointer(e.subWebview)),
				uintptr(unsafe.Pointer(ptr)),
				0,
			)
		}
	}
}

// SubEnsure lazily creates the secondary ICoreWebView2Controller sharing the same WebView2 Environment.
func (e *Chromium) SubEnsure(initialURL string, debug bool) {
	e.subDebug = debug
	if e.subController != nil || e.subCreating || e.environment == nil {
		return
	}
	e.subCreating = true
	if e.subPendingURL == "" && initialURL != "" {
		e.subPendingURL = initialURL
	}
	if e.subCtrlHandler == nil {
		e.subCtrlHandler = newICoreWebView2CreateCoreWebView2ControllerCompletedHandler(&subControllerCallback{parent: e})
	}
	if e.subMsgHandler == nil {
		e.subMsgHandler = newICoreWebView2WebMessageReceivedEventHandler(&subMsgCallback{parent: e})
	}
	_, _, _ = e.environment.vtbl.CreateCoreWebView2Controller.Call(
		uintptr(unsafe.Pointer(e.environment)),
		e.hwnd,
		uintptr(unsafe.Pointer(e.subCtrlHandler)),
	)
}

// SubSetLayout toggles visibility and right-pane pixel width of the secondary WebView2 pane.
func (e *Chromium) SubSetLayout(visible bool, rightPaneWidthPx int, initialURL string, debug bool) {
	e.subVisible = visible
	if visible {
		if rightPaneWidthPx > 0 {
			e.subWidthPx = rightPaneWidthPx
		}
		e.SubEnsure(initialURL, debug)
	} else {
		e.subWidthPx = 0
	}
	if e.subController != nil {
		_ = e.subController.PutIsVisible(visible)
	}
	e.Resize()
}

// SubNavigate navigates the secondary WebView2 pane to url.
func (e *Chromium) SubNavigate(url string) {
	if url == "" {
		return
	}
	if e.subWebview != nil {
		if ptr, err := windows.UTF16PtrFromString(url); err == nil {
			_, _, _ = e.subWebview.vtbl.Navigate.Call(
				uintptr(unsafe.Pointer(e.subWebview)),
				uintptr(unsafe.Pointer(ptr)),
			)
		}
		return
	}
	e.subPendingURL = url
}

// SubEval executes JavaScript asynchronously inside the secondary WebView2 pane.
func (e *Chromium) SubEval(script string) {
	if script == "" {
		return
	}
	if e.subWebview != nil {
		if ptr, err := windows.UTF16PtrFromString(script); err == nil {
			_, _, _ = e.subWebview.vtbl.ExecuteScript.Call(
				uintptr(unsafe.Pointer(e.subWebview)),
				uintptr(unsafe.Pointer(ptr)),
				0,
			)
		}
		return
	}
	e.subPendingEvals = append(e.subPendingEvals, script)
}

// SubSetMessageCallback sets a handler for window.chrome.webview.postMessage calls from the secondary pane.
func (e *Chromium) SubSetMessageCallback(cb func(string)) {
	e.SubMessageCallback = cb
}
