package mobile

// WebViewBridge is implemented on the Android (Kotlin) side and passed into NewEngine.
// All types are gomobile-compatible primitives.
type WebViewBridge interface {
	// EvalJSON evaluates a JavaScript expression in the main GBF WebView on the UI thread
	// and synchronously returns a JSON object:
	//   {"ok":true,"value":<any>}  or  {"ok":false,"error":"<message>"}
	EvalJSON(script string) string

	// Navigate loads url in the main GBF WebView.
	Navigate(url string) error

	// Click dispatches a native MotionEvent tap at CSS viewport coordinates (x, y)
	// inside the main GBF WebView without requiring root or accessibility services.
	Click(x float64, y float64) error

	// CurrentURL returns the current URL of the main GBF WebView.
	CurrentURL() string

	// OnNotify is invoked when a self-host or assist workflow finishes or pauses on CAPTCHA.
	OnNotify(title string, message string)
}
