package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"sync"
	"sync/atomic"

	"gbf-auto-runner/internal/browser"
)

type eventSub struct {
	id int64
	fn func(browser.CDPEvent)
}

// mobileDriver adapts an Android WebViewBridge to workflow.CDPDriver so the exact same
// Go workflow state machines (quest_loop, assist_loop, battle_probe) run unmodified on Android.
type mobileDriver struct {
	bridge WebViewBridge

	evMu      sync.RWMutex
	nextSubID atomic.Int64
	handlers  []eventSub

	reqSeq  atomic.Int64
	bodyMu  sync.Mutex
	bodies  map[string]string
	bodyIDs []string
}

func newMobileDriver(bridge WebViewBridge) *mobileDriver {
	return &mobileDriver{
		bridge: bridge,
		bodies: make(map[string]string),
	}
}

func (d *mobileDriver) AcquireNetwork(context.Context) error { return nil }
func (d *mobileDriver) ReleaseNetwork(context.Context) error { return nil }

func (d *mobileDriver) OnEvent(fn func(browser.CDPEvent)) func() {
	if fn == nil {
		return func() {}
	}
	id := d.nextSubID.Add(1)
	d.evMu.Lock()
	d.handlers = append(d.handlers, eventSub{id: id, fn: fn})
	d.evMu.Unlock()

	return func() {
		d.evMu.Lock()
		for i, h := range d.handlers {
			if h.id == id {
				d.handlers = append(d.handlers[:i], d.handlers[i+1:]...)
				break
			}
		}
		d.evMu.Unlock()
	}
}

func (d *mobileDriver) emit(ev browser.CDPEvent) {
	d.evMu.RLock()
	hs := make([]eventSub, len(d.handlers))
	copy(hs, d.handlers)
	d.evMu.RUnlock()
	for _, h := range hs {
		h.fn(ev)
	}
}

func (d *mobileDriver) cacheBody(reqID, body string) {
	if body == "" {
		return
	}
	d.bodyMu.Lock()
	defer d.bodyMu.Unlock()
	d.bodies[reqID] = body
	d.bodyIDs = append(d.bodyIDs, reqID)
	// Keep at most 40 recent bodies in memory.
	if len(d.bodyIDs) > 40 {
		oldest := d.bodyIDs[0]
		d.bodyIDs = d.bodyIDs[1:]
		delete(d.bodies, oldest)
	}
}

// emitAjax translates an intercepted GBF Ajax response into CDP-compatible Network.* events.
func (d *mobileDriver) emitAjax(url string, status int, resBody string) {
	reqID := fmt.Sprintf("m-%d", d.reqSeq.Add(1))
	d.cacheBody(reqID, resBody)

	if p, err := json.Marshal(map[string]any{
		"requestId": reqID,
		"request":   map[string]any{"url": url},
	}); err == nil {
		d.emit(browser.CDPEvent{Method: "Network.requestWillBeSent", Params: p})
	}
	if p, err := json.Marshal(map[string]any{
		"requestId": reqID,
		"response": map[string]any{
			"url":    url,
			"status": status,
		},
	}); err == nil {
		d.emit(browser.CDPEvent{Method: "Network.responseReceived", Params: p})
	}
	if p, err := json.Marshal(map[string]any{
		"requestId": reqID,
	}); err == nil {
		d.emit(browser.CDPEvent{Method: "Network.loadingFinished", Params: p})
	}
}

// emitWSFrame translates an intercepted Socket.IO frame into a CDP-compatible WebSocket event.
func (d *mobileDriver) emitWSFrame(direction, payloadData string) {
	method := "Network.webSocketFrameReceived"
	if direction == "tx" || direction == "sent" {
		method = "Network.webSocketFrameSent"
	}
	if p, err := json.Marshal(map[string]any{
		"response": map[string]any{"payloadData": payloadData},
	}); err == nil {
		d.emit(browser.CDPEvent{Method: method, Params: p})
	}
}

func (d *mobileDriver) GetResponseBody(_ context.Context, requestID string) (string, bool, error) {
	d.bodyMu.Lock()
	body, ok := d.bodies[requestID]
	d.bodyMu.Unlock()
	if !ok {
		return "", false, errors.New("response body not cached")
	}
	return body, false, nil
}

func (d *mobileDriver) Eval(ctx context.Context, expression string) (any, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if d.bridge == nil {
		return nil, errors.New("android WebViewBridge not attached")
	}
	raw := d.bridge.EvalJSON(expression)
	if raw == "" {
		return nil, errors.New("empty EvalJSON response from WebView")
	}
	var envelope struct {
		OK    bool   `json:"ok"`
		Value any    `json:"value"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal([]byte(raw), &envelope); err != nil {
		return nil, fmt.Errorf("decode EvalJSON: %w", err)
	}
	if !envelope.OK {
		if envelope.Error == "" {
			envelope.Error = "JS evaluation failed"
		}
		return nil, errors.New(envelope.Error)
	}
	return envelope.Value, nil
}

func (d *mobileDriver) CurrentURL(ctx context.Context) (string, error) {
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if d.bridge == nil {
		return "", errors.New("android WebViewBridge not attached")
	}
	if u := d.bridge.CurrentURL(); u != "" {
		return u, nil
	}
	v, err := d.Eval(ctx, "window.location.href")
	if err != nil {
		return "", err
	}
	s, _ := v.(string)
	return s, nil
}

func (d *mobileDriver) BodyText(ctx context.Context) (string, error) {
	v, err := d.Eval(ctx, "(document.body && document.body.innerText) ? document.body.innerText : ''")
	if err != nil {
		return "", err
	}
	s, _ := v.(string)
	return s, nil
}

func (d *mobileDriver) Navigate(ctx context.Context, url string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if d.bridge == nil {
		return errors.New("android WebViewBridge not attached")
	}
	return d.bridge.Navigate(url)
}

func (d *mobileDriver) Screenshot(context.Context) (image.Image, []byte, error) {
	return nil, nil, errors.New("screenshot not supported on mobile bridge")
}

func (d *mobileDriver) Click(ctx context.Context, x, y float64) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if d.bridge == nil {
		return errors.New("android WebViewBridge not attached")
	}
	return d.bridge.Click(x, y)
}

func (d *mobileDriver) ClickImagePixel(ctx context.Context, px, py int) error {
	return d.Click(ctx, float64(px), float64(py))
}

func (d *mobileDriver) FindElement(ctx context.Context, selector string, containsText string) (browser.ElementRect, error) {
	selJSON, _ := json.Marshal(selector)
	txtJSON, _ := json.Marshal(containsText)

	js := fmt.Sprintf(`(() => {
		const selector = %s;
		const needle = %s.toLowerCase();
		const nodes = document.querySelectorAll(selector);
		for (const el of nodes) {
			const style = window.getComputedStyle(el);
			if (!style || style.display === 'none' || style.visibility === 'hidden' || parseFloat(style.opacity) === 0) {
				continue;
			}
			const rect = el.getBoundingClientRect();
			if (rect.width < 2 || rect.height < 2) {
				continue;
			}
			const text = (el.innerText || el.textContent || '').trim().replace(/\s+/g, ' ');
			if (needle && !text.toLowerCase().includes(needle)) {
				continue;
			}
			return JSON.stringify({
				found: true,
				visible: true,
				x: rect.left,
				y: rect.top,
				width: rect.width,
				height: rect.height,
				text: text.slice(0, 60),
				tag: el.tagName.toLowerCase(),
				className: typeof el.className === 'string' ? el.className.trim() : '',
				id: el.id || ''
			});
		}
		return JSON.stringify({ found: false, visible: false });
	})()`, string(selJSON), string(txtJSON))

	v, err := d.Eval(ctx, js)
	if err != nil {
		return browser.ElementRect{}, err
	}
	rawStr, ok := v.(string)
	if !ok || rawStr == "" {
		return browser.ElementRect{Found: false}, nil
	}
	var rect browser.ElementRect
	if err := json.Unmarshal([]byte(rawStr), &rect); err != nil {
		return browser.ElementRect{}, fmt.Errorf("decode FindElement result: %w", err)
	}
	return rect, nil
}
