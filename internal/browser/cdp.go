package browser

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"math/rand"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

// CDPEvent represents an asynchronous event pushed by Chrome DevTools Protocol.
type CDPEvent struct {
	Method string
	Params json.RawMessage
}

type eventSub struct {
	id int64
	fn func(CDPEvent)
}

// CDPClient communicates with the embedded WebView2 instance via Chrome DevTools Protocol.
type CDPClient struct {
	port int

	mu           sync.Mutex
	mainTargetID string
	conn         *websocket.Conn
	pending      map[int64]chan cdpMessage
	nextID       atomic.Int64
	closed       chan struct{}
	eventCh      chan CDPEvent
	evMu         sync.RWMutex
	nextSubID    atomic.Int64
	handlers     []eventSub
	netMu        sync.Mutex
	netRefCount  int
}

type cdpTarget struct {
	ID                   string `json:"id"`
	Type                 string `json:"type"`
	Title                string `json:"title"`
	URL                  string `json:"url"`
	WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
}

type cdpRequest struct {
	ID     int64          `json:"id"`
	Method string         `json:"method"`
	Params map[string]any `json:"params,omitempty"`
}

type cdpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type cdpMessage struct {
	ID     int64           `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *cdpError       `json:"error,omitempty"`
}

// NewCDPClient creates a CDP client targeting localhost:<port>.
func NewCDPClient(port int) *CDPClient {
	c := &CDPClient{
		port:    port,
		pending: make(map[int64]chan cdpMessage),
		eventCh: make(chan CDPEvent, 512),
	}
	go c.dispatchEvents()
	return c
}

// OnEvent registers a listener for asynchronous CDP events (e.g. Network.*)
// and returns an unsubscribe function.
func (c *CDPClient) OnEvent(fn func(CDPEvent)) func() {
	if fn == nil {
		return func() {}
	}
	id := c.nextSubID.Add(1)
	c.evMu.Lock()
	c.handlers = append(c.handlers, eventSub{id: id, fn: fn})
	c.evMu.Unlock()

	return func() {
		c.evMu.Lock()
		for i, h := range c.handlers {
			if h.id == id {
				c.handlers = append(c.handlers[:i], c.handlers[i+1:]...)
				break
			}
		}
		c.evMu.Unlock()
	}
}

func (c *CDPClient) dispatchEvents() {
	for ev := range c.eventCh {
		c.evMu.RLock()
		hs := make([]eventSub, len(c.handlers))
		copy(hs, c.handlers)
		c.evMu.RUnlock()
		for _, h := range hs {
			h.fn(ev)
		}
	}
}

// WaitAndConnect polls the WebView2 CDP endpoint until a page target is available.
func (c *CDPClient) WaitAndConnect(ctx context.Context, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var lastErr error
	for time.Now().Before(deadline) {
		if err := c.Connect(ctx); err == nil {
			return nil
		} else {
			lastErr = err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
	return fmt.Errorf("connect CDP on port %d timed out: %w", c.port, lastErr)
}

// Connect discovers the active WebView2 page target and opens a WebSocket session.
func (c *CDPClient) Connect(ctx context.Context) error {
	wsURL, err := c.discoverTargetWS(ctx)
	if err != nil {
		return err
	}

	dialer := websocket.Dialer{
		Proxy:            nil,
		HandshakeTimeout: 5 * time.Second,
	}
	conn, _, err := dialer.DialContext(ctx, wsURL, nil)
	if err != nil {
		return fmt.Errorf("dial CDP websocket %s: %w", wsURL, err)
	}

	c.mu.Lock()
	if c.conn != nil {
		_ = c.conn.Close()
	}
	c.conn = conn
	c.pending = make(map[int64]chan cdpMessage)
	c.closed = make(chan struct{})
	closedCh := c.closed
	c.mu.Unlock()

	go c.readLoop(conn, closedCh)

	// Re-enable CDP Network domain on the new WebSocket session if any consumer holds a reference.
	c.netMu.Lock()
	needNet := c.netRefCount > 0
	c.netMu.Unlock()
	if needNet {
		enCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		_, _ = c.sendRaw(enCtx, "Network.enable", map[string]any{})
		cancel()
	}
	return nil
}

// Close shuts down the CDP connection.
func (c *CDPClient) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn != nil {
		err := c.conn.Close()
		c.conn = nil
		return err
	}
	return nil
}

func (c *CDPClient) discoverTargetWS(ctx context.Context) (string, error) {
	// Never route localhost CDP discovery through HTTP_PROXY / HTTPS_PROXY env vars.
	localHTTP := &http.Client{
		Transport: &http.Transport{Proxy: nil},
		Timeout:   4 * time.Second,
	}

	// Try IPv4 loopback first, then IPv6 loopback ([::1]) in case WebView2 bound to IPv6 localhost.
	endpoints := []string{
		fmt.Sprintf("http://127.0.0.1:%d/json/list", c.port),
		fmt.Sprintf("http://[::1]:%d/json/list", c.port),
	}

	var resp *http.Response
	var lastErr error
	for _, endpoint := range endpoints {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			lastErr = err
			continue
		}
		r, err := localHTTP.Do(req)
		if err == nil {
			resp = r
			lastErr = nil
			break
		}
		lastErr = err
	}
	if resp == nil {
		return "", lastErr
	}
	defer resp.Body.Close()

	var targets []cdpTarget
	if err := json.NewDecoder(resp.Body).Decode(&targets); err != nil {
		return "", fmt.Errorf("decode CDP target list: %w", err)
	}

	// Always prefer the pinned main WebView2 target ID so opening the secondary GBF sub-pane
	// can never hijack CDP automation or network monitoring on reconnect.
	c.mu.Lock()
	pinnedID := c.mainTargetID
	c.mu.Unlock()
	if pinnedID != "" {
		for _, t := range targets {
			if t.Type == "page" && t.ID == pinnedID && t.WebSocketDebuggerURL != "" {
				return t.WebSocketDebuggerURL, nil
			}
		}
	}

	// Initial discovery (before any sub-pane exists): prefer the GBF page target.
	var fallback *cdpTarget
	for i := range targets {
		t := &targets[i]
		if t.Type != "page" || t.WebSocketDebuggerURL == "" {
			continue
		}
		if strings.Contains(t.URL, "granbluefantasy.jp") {
			c.mu.Lock()
			if c.mainTargetID == "" {
				c.mainTargetID = t.ID
			}
			c.mu.Unlock()
			return t.WebSocketDebuggerURL, nil
		}
		if fallback == nil {
			fallback = t
		}
	}
	if fallback != nil {
		c.mu.Lock()
		if c.mainTargetID == "" {
			c.mainTargetID = fallback.ID
		}
		c.mu.Unlock()
		return fallback.WebSocketDebuggerURL, nil
	}
	return "", errors.New("no debuggable page target found yet")
}

func (c *CDPClient) readLoop(conn *websocket.Conn, closedCh chan struct{}) {
	defer close(closedCh)
	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			c.mu.Lock()
			if c.conn == conn {
				c.conn = nil
			}
			for id, ch := range c.pending {
				close(ch)
				delete(c.pending, id)
			}
			c.mu.Unlock()
			return
		}

		var msg cdpMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}
		if msg.ID == 0 {
			if msg.Method != "" {
				select {
				case c.eventCh <- CDPEvent{Method: msg.Method, Params: msg.Params}:
				default:
					// Drop if subscriber buffer is saturated.
				}
			}
			continue
		}

		c.mu.Lock()
		ch, ok := c.pending[msg.ID]
		if ok {
			delete(c.pending, msg.ID)
		}
		c.mu.Unlock()
		if ok {
			ch <- msg
			close(ch)
		}
	}
}

// Call invokes a raw CDP method and returns the JSON result.
// Applies a default 15s per-call timeout if ctx has no deadline so a stalled renderer can never hang callers forever.
func (c *CDPClient) Call(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
	}
	if err := c.ensureConnected(ctx); err != nil {
		return nil, err
	}
	return c.sendRaw(ctx, method, params)
}

func (c *CDPClient) sendRaw(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	id := c.nextID.Add(1)
	respCh := make(chan cdpMessage, 1)

	c.mu.Lock()
	conn := c.conn
	closedCh := c.closed
	if conn == nil {
		c.mu.Unlock()
		return nil, errors.New("CDP not connected")
	}
	c.pending[id] = respCh
	err := conn.WriteJSON(cdpRequest{
		ID:     id,
		Method: method,
		Params: params,
	})
	if err != nil {
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, fmt.Errorf("write CDP %s: %w", method, err)
	}
	c.mu.Unlock()

	select {
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, ctx.Err()
	case <-closedCh:
		return nil, fmt.Errorf("CDP connection closed while waiting for %s", method)
	case msg, ok := <-respCh:
		if !ok {
			return nil, fmt.Errorf("CDP response channel closed for %s", method)
		}
		if msg.Error != nil {
			return nil, fmt.Errorf("CDP %s error (%d): %s", method, msg.Error.Code, msg.Error.Message)
		}
		return msg.Result, nil
	}
}

func (c *CDPClient) ensureConnected(ctx context.Context) error {
	c.mu.Lock()
	conn := c.conn
	closedCh := c.closed
	c.mu.Unlock()

	if conn != nil {
		select {
		case <-closedCh:
		default:
			return nil
		}
	}
	return c.Connect(ctx)
}

// Eval evaluates a JavaScript expression and returns its primitive value.
func (c *CDPClient) Eval(ctx context.Context, expression string) (any, error) {
	raw, err := c.Call(ctx, "Runtime.evaluate", map[string]any{
		"expression":    expression,
		"returnByValue": true,
		"awaitPromise":  true,
	})
	if err != nil {
		return nil, err
	}

	var resp struct {
		Result struct {
			Type  string `json:"type"`
			Value any    `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	if resp.ExceptionDetails != nil {
		return nil, fmt.Errorf("JS exception: %s", resp.ExceptionDetails.Text)
	}
	return resp.Result.Value, nil
}

// CurrentURL returns window.location.href.
func (c *CDPClient) CurrentURL(ctx context.Context) (string, error) {
	v, err := c.Eval(ctx, "window.location.href")
	if err != nil {
		return "", err
	}
	s, _ := v.(string)
	return s, nil
}

// Title returns document.title.
func (c *CDPClient) Title(ctx context.Context) (string, error) {
	v, err := c.Eval(ctx, "document.title")
	if err != nil {
		return "", err
	}
	s, _ := v.(string)
	return s, nil
}

// BodyText returns a snippet of visible body text for quick state/safety checks.
func (c *CDPClient) BodyText(ctx context.Context) (string, error) {
	v, err := c.Eval(ctx, "(document.body && document.body.innerText) ? document.body.innerText : ''")
	if err != nil {
		return "", err
	}
	s, _ := v.(string)
	return s, nil
}

// DevicePixelRatio returns window.devicePixelRatio (defaults to 1.0).
func (c *CDPClient) DevicePixelRatio(ctx context.Context) float64 {
	v, err := c.Eval(ctx, "window.devicePixelRatio || 1")
	if err != nil {
		return 1.0
	}
	if f, ok := v.(float64); ok && f > 0 {
		return f
	}
	return 1.0
}

// Navigate navigates the page to the given URL via CDP.
func (c *CDPClient) Navigate(ctx context.Context, url string) error {
	_, err := c.Call(ctx, "Page.navigate", map[string]any{
		"url": url,
	})
	return err
}

// Screenshot captures the current WebView viewport as a PNG image.
func (c *CDPClient) Screenshot(ctx context.Context) (image.Image, []byte, error) {
	raw, err := c.Call(ctx, "Page.captureScreenshot", map[string]any{
		"format": "png",
	})
	if err != nil {
		return nil, nil, err
	}

	var resp struct {
		Data string `json:"data"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, nil, err
	}
	pngBytes, err := base64.StdEncoding.DecodeString(resp.Data)
	if err != nil {
		return nil, nil, fmt.Errorf("decode screenshot base64: %w", err)
	}
	img, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		return nil, nil, fmt.Errorf("decode screenshot png: %w", err)
	}
	return img, pngBytes, nil
}

// Click dispatches a left mouse click at CSS viewport coordinates (x, y) without moving the physical cursor.
func (c *CDPClient) Click(ctx context.Context, x, y float64) error {
	if _, err := c.Call(ctx, "Input.dispatchMouseEvent", map[string]any{
		"type": "mouseMoved",
		"x":    x,
		"y":    y,
	}); err != nil {
		return err
	}
	if err := sleepCtx(ctx, time.Duration(25+rand.Intn(30))*time.Millisecond); err != nil {
		return err
	}

	if _, err := c.Call(ctx, "Input.dispatchMouseEvent", map[string]any{
		"type":       "mousePressed",
		"x":          x,
		"y":          y,
		"button":     "left",
		"clickCount": 1,
	}); err != nil {
		return err
	}
	if err := sleepCtx(ctx, time.Duration(30+rand.Intn(45))*time.Millisecond); err != nil {
		return err
	}

	_, err := c.Call(ctx, "Input.dispatchMouseEvent", map[string]any{
		"type":       "mouseReleased",
		"x":          x,
		"y":          y,
		"button":     "left",
		"clickCount": 1,
	})
	return err
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// AcquireNetwork enables CDP Network domain with reference counting so multiple
// consumers (e.g. DebugRecorder and battle heartbeat) can share it safely.
// Network.enable is idempotent in CDP, so we always ensure it is active on the current session.
func (c *CDPClient) AcquireNetwork(ctx context.Context) error {
	c.netMu.Lock()
	defer c.netMu.Unlock()
	if err := c.EnableNetwork(ctx); err != nil {
		return err
	}
	c.netRefCount++
	return nil
}

// ReleaseNetwork decrements the Network domain reference count and disables it when zero.
func (c *CDPClient) ReleaseNetwork(ctx context.Context) error {
	c.netMu.Lock()
	defer c.netMu.Unlock()
	if c.netRefCount <= 0 {
		return nil
	}
	c.netRefCount--
	if c.netRefCount == 0 {
		return c.DisableNetwork(ctx)
	}
	return nil
}

// EnableNetwork enables CDP Network domain events for request/response capture.
func (c *CDPClient) EnableNetwork(ctx context.Context) error {
	_, err := c.Call(ctx, "Network.enable", map[string]any{})
	return err
}

// DisableNetwork disables CDP Network domain events.
func (c *CDPClient) DisableNetwork(ctx context.Context) error {
	_, err := c.Call(ctx, "Network.disable", map[string]any{})
	return err
}

// GetResponseBody retrieves the response body for a finished network request.
func (c *CDPClient) GetResponseBody(ctx context.Context, requestID string) (string, bool, error) {
	raw, err := c.Call(ctx, "Network.getResponseBody", map[string]any{
		"requestId": requestID,
	})
	if err != nil {
		return "", false, err
	}
	var resp struct {
		Body          string `json:"body"`
		Base64Encoded bool   `json:"base64Encoded"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return "", false, err
	}
	return resp.Body, resp.Base64Encoded, nil
}

// ClickImagePixel converts screenshot pixel coordinates into CSS coordinates using DevicePixelRatio and clicks.
func (c *CDPClient) ClickImagePixel(ctx context.Context, px, py int) error {
	dpr := c.DevicePixelRatio(ctx)
	return c.Click(ctx, float64(px)/dpr, float64(py)/dpr)
}

// ElementRect describes a DOM element's CSS viewport bounding box and metadata.
type ElementRect struct {
	Found     bool    `json:"found"`
	Visible   bool    `json:"visible"`
	X         float64 `json:"x"`
	Y         float64 `json:"y"`
	Width     float64 `json:"width"`
	Height    float64 `json:"height"`
	Text      string  `json:"text"`
	Tag       string  `json:"tag"`
	ClassName string  `json:"className"`
	ID        string  `json:"id"`
}

// FindElement locates the first visible DOM element matching selector (and optional containsText).
// Coordinates are returned in CSS viewport pixels, ready for CDP Click().
func (c *CDPClient) FindElement(ctx context.Context, selector string, containsText string) (ElementRect, error) {
	list, err := c.QueryVisibleElements(ctx, selector, containsText, 1)
	if err != nil {
		return ElementRect{}, err
	}
	if len(list) == 0 {
		return ElementRect{Found: false}, nil
	}
	return list[0], nil
}

// QueryVisibleElements returns up to limit visible DOM elements matching selector (and optional containsText).
func (c *CDPClient) QueryVisibleElements(ctx context.Context, selector string, containsText string, limit int) ([]ElementRect, error) {
	if limit <= 0 {
		limit = 20
	}
	selJSON, _ := json.Marshal(selector)
	txtJSON, _ := json.Marshal(containsText)

	js := fmt.Sprintf(`(() => {
		const selector = %s;
		const needle = %s.toLowerCase();
		const limit = %d;
		const nodes = document.querySelectorAll(selector);
		const results = [];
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
			results.push({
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
			if (results.length >= limit) break;
		}
		return JSON.stringify(results);
	})()`, string(selJSON), string(txtJSON), limit)

	v, err := c.Eval(ctx, js)
	if err != nil {
		return nil, err
	}
	rawStr, ok := v.(string)
	if !ok || rawStr == "" {
		return nil, nil
	}
	var rects []ElementRect
	if err := json.Unmarshal([]byte(rawStr), &rects); err != nil {
		return nil, fmt.Errorf("decode DOM query result: %w", err)
	}
	return rects, nil
}

