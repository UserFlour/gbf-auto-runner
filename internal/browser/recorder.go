package browser

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// ClickEvent captures a user click inside the WebView page.
type ClickEvent struct {
	URL       string  `json:"url"`
	Tag       string  `json:"tag"`
	ID        string  `json:"id"`
	ClassName string  `json:"className"`
	Selector  string  `json:"selector"`
	Text      string  `json:"text"`
	X         float64 `json:"x"`
	Y         float64 `json:"y"`
}

// PageEvent captures a full page snapshot (URL, DOM buttons, full HTML).
type PageEvent struct {
	Reason  string        `json:"reason"`
	URL     string        `json:"url"`
	Title   string        `json:"title"`
	HTML    string        `json:"html"`
	Buttons []ElementRect `json:"buttons"`
}

// RecorderStatus is returned to the WebView toolbar UI.
type RecorderStatus struct {
	Active     bool   `json:"active"`
	SessionDir string `json:"sessionDir"`
	EventCount int    `json:"eventCount"`
}

type pendingNetReq struct {
	RequestID    string
	Method       string
	URL          string
	ResourceType string
	PostData     string
	Status       int
	MimeType     string
}

type timelineEntry struct {
	Time string `json:"ts"`
	Type string `json:"type"`
	Data any    `json:"data"`
}

var nonFileSafeRe = regexp.MustCompile(`[^a-zA-Z0-9_-]+`)

// DebugRecorder records a chronological session of page snapshots, user clicks,
// and CDP network requests/responses when debug mode is toggled ON.
type DebugRecorder struct {
	baseDir        string
	rotateInterval time.Duration

	mu               sync.Mutex
	cdp              *CDPClient
	cdpHooked        bool
	active           bool
	segmentStartedAt time.Time
	sessionDir       string
	absSessionDir    string
	jsonlFile        *os.File
	logFile          *os.File
	pageSeq          int
	netSeq           int
	eventCount       int
	pendingNet       map[string]*pendingNetReq
}

// NewDebugRecorder creates a recorder writing session folders under baseDir (default "logs"),
// automatically rotating into a new timestamped directory every 5 minutes while active.
func NewDebugRecorder(baseDir string) *DebugRecorder {
	if baseDir == "" {
		baseDir = "logs"
	}
	return &DebugRecorder{
		baseDir:        baseDir,
		rotateInterval: 5 * time.Minute,
		pendingNet:     make(map[string]*pendingNetReq),
	}
}

// AttachCDP binds a CDPClient so the recorder can enable/disable Network packet capture.
func (r *DebugRecorder) AttachCDP(cdp *CDPClient) {
	r.mu.Lock()
	r.cdp = cdp
	needHook := cdp != nil && !r.cdpHooked
	if needHook {
		r.cdpHooked = true
	}
	r.mu.Unlock()

	if needHook {
		cdp.OnEvent(r.handleCDPEvent)
	}
}

// Status returns the current recording status.
func (r *DebugRecorder) Status() RecorderStatus {
	r.mu.Lock()
	defer r.mu.Unlock()
	return RecorderStatus{
		Active:     r.active,
		SessionDir: r.sessionDir,
		EventCount: r.eventCount,
	}
}

// Toggle starts recording if currently off, or stops recording if currently on.
func (r *DebugRecorder) Toggle() (RecorderStatus, error) {
	r.mu.Lock()
	currentlyActive := r.active
	r.mu.Unlock()

	if currentlyActive {
		return r.Stop(), nil
	}
	return r.Start()
}

// Start begins a new debug recording session and enables CDP network capture.
func (r *DebugRecorder) Start() (RecorderStatus, error) {
	r.mu.Lock()
	if r.active {
		st := RecorderStatus{Active: true, SessionDir: r.sessionDir, EventCount: r.eventCount}
		r.mu.Unlock()
		return st, nil
	}

	r.eventCount = 0
	r.pendingNet = make(map[string]*pendingNetReq)
	if err := r.openSegmentLocked(time.Now()); err != nil {
		r.mu.Unlock()
		return RecorderStatus{}, err
	}
	r.active = true
	relDir := r.sessionDir
	cdp := r.cdp
	r.mu.Unlock()

	if cdp != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		if err := cdp.AcquireNetwork(ctx); err != nil {
			fmt.Printf("\n[debug] 警告: 启用 CDP 抓包失败 (%v)，将继续记录页面与点击\ngbf> ", err)
		}
		cancel()
	}

	fmt.Printf("\n[debug] 已开启录制会话: %s (页面 + 点击 + XHR/Fetch 抓包，每 5 分钟自动分目录)\ngbf> ", relDir)
	return RecorderStatus{Active: true, SessionDir: relDir, EventCount: 0}, nil
}

func (r *DebugRecorder) openSegmentLocked(now time.Time) error {
	if r.jsonlFile != nil {
		_ = r.jsonlFile.Close()
		r.jsonlFile = nil
	}
	if r.logFile != nil {
		_ = r.logFile.Close()
		r.logFile = nil
	}

	stamp := now.Format("20060102_150405")
	relDir := filepath.Join(r.baseDir, "session_"+stamp)
	if relDir == r.sessionDir {
		relDir = filepath.Join(r.baseDir, "session_"+now.Format("20060102_150405_000"))
	}
	absDir, err := filepath.Abs(relDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(absDir, "pages"), 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(absDir, "net"), 0o755); err != nil {
		return err
	}

	jsonlF, err := os.OpenFile(filepath.Join(absDir, "timeline.jsonl"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	logF, err := os.OpenFile(filepath.Join(absDir, "timeline.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		_ = jsonlF.Close()
		return err
	}

	r.segmentStartedAt = now
	r.sessionDir = relDir
	r.absSessionDir = absDir
	r.jsonlFile = jsonlF
	r.logFile = logF
	r.pageSeq = 0
	r.netSeq = 0
	return nil
}

func (r *DebugRecorder) maybeRotateLocked(now time.Time) {
	if !r.active || r.rotateInterval <= 0 {
		return
	}
	if now.Sub(r.segmentStartedAt) < r.rotateInterval {
		return
	}
	if err := r.openSegmentLocked(now); err == nil {
		fmt.Printf("\n[debug] 已按 5 分钟间隔自动切分新日志目录: %s\ngbf> ", r.sessionDir)
	}
}

// Stop ends the current debug recording session and disables CDP network capture.
func (r *DebugRecorder) Stop() RecorderStatus {
	r.mu.Lock()
	if !r.active {
		st := RecorderStatus{Active: false, SessionDir: r.sessionDir, EventCount: r.eventCount}
		r.mu.Unlock()
		return st
	}

	r.active = false
	relDir := r.sessionDir
	count := r.eventCount
	if r.jsonlFile != nil {
		_ = r.jsonlFile.Close()
		r.jsonlFile = nil
	}
	if r.logFile != nil {
		_ = r.logFile.Close()
		r.logFile = nil
	}
	r.pendingNet = make(map[string]*pendingNetReq)
	cdp := r.cdp
	r.mu.Unlock()

	if cdp != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = cdp.ReleaseNetwork(ctx)
		cancel()
	}

	fmt.Printf("\n[debug] 已停止录制会话: %s (共记录 %d 条事件)\ngbf> ", relDir, count)
	return RecorderStatus{Active: false, SessionDir: relDir, EventCount: count}
}

// RecordPage saves a full HTML snapshot and appends a PAGE event to the timeline.
func (r *DebugRecorder) RecordPage(ev PageEvent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.active {
		return
	}

	now := time.Now()
	r.maybeRotateLocked(now)

	r.pageSeq++
	slug := slugFromURL(ev.URL)
	htmlRel := filepath.Join("pages", fmt.Sprintf("%03d_%s.html", r.pageSeq, slug))
	htmlAbs := filepath.Join(r.absSessionDir, htmlRel)
	_ = os.WriteFile(htmlAbs, []byte(ev.HTML), 0o644)

	ts := now.Format("15:04:05.000")

	r.writeJSONLLocked(now, "PAGE", map[string]any{
		"reason":   ev.Reason,
		"url":      ev.URL,
		"title":    ev.Title,
		"htmlFile": htmlRel,
		"buttons":  ev.Buttons,
	})

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("[%s] [PAGE:%s] %s | Title=%q | HTML=%s | Buttons=%d\n",
		ts, ev.Reason, ev.URL, ev.Title, htmlRel, len(ev.Buttons)))
	for i, b := range ev.Buttons {
		if i >= 30 {
			sb.WriteString(fmt.Sprintf("    ... (%d more buttons in timeline.jsonl)\n", len(ev.Buttons)-30))
			break
		}
		sb.WriteString(fmt.Sprintf("    - <%s id=%q class=%q> (%.0f,%.0f %.0fx%.0f) %q\n",
			b.Tag, b.ID, b.ClassName, b.X, b.Y, b.Width, b.Height, b.Text))
	}
	r.writeLogLocked(sb.String())
}

// RecordClick appends a user click event to the timeline.
func (r *DebugRecorder) RecordClick(ev ClickEvent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.active {
		return
	}

	now := time.Now()
	r.maybeRotateLocked(now)
	ts := now.Format("15:04:05.000")
	r.writeJSONLLocked(now, "CLICK", ev)
	r.writeLogLocked(fmt.Sprintf("[%s] [CLICK] %s | <%s id=%q class=%q> selector=%q pos=(%.0f,%.0f) text=%q\n",
		ts, ev.URL, ev.Tag, ev.ID, ev.ClassName, ev.Selector, ev.X, ev.Y, ev.Text))
}

func (r *DebugRecorder) handleCDPEvent(ev CDPEvent) {
	r.mu.Lock()
	active := r.active
	cdp := r.cdp
	r.mu.Unlock()
	if !active {
		return
	}

	switch ev.Method {
	case "Network.requestWillBeSent":
		var p struct {
			RequestID string `json:"requestId"`
			Type      string `json:"type"`
			Request   struct {
				URL      string `json:"url"`
				Method   string `json:"method"`
				PostData string `json:"postData"`
			} `json:"request"`
		}
		if err := json.Unmarshal(ev.Params, &p); err != nil {
			return
		}
		if !shouldCaptureResource(p.Type, p.Request.URL) {
			return
		}

		req := &pendingNetReq{
			RequestID:    p.RequestID,
			Method:       p.Request.Method,
			URL:          p.Request.URL,
			ResourceType: p.Type,
			PostData:     truncateStr(p.Request.PostData, 4096),
		}

		r.mu.Lock()
		if !r.active {
			r.mu.Unlock()
			return
		}
		r.pendingNet[p.RequestID] = req
		now := time.Now()
		r.maybeRotateLocked(now)
		ts := now.Format("15:04:05.000")
		r.writeJSONLLocked(now, "NET_REQ", map[string]any{
			"requestId": req.RequestID,
			"type":      req.ResourceType,
			"method":    req.Method,
			"url":       req.URL,
			"postData":  req.PostData,
		})
		if req.PostData != "" {
			r.writeLogLocked(fmt.Sprintf("[%s] [NET_REQ] (%s) %s %s | body=%s\n",
				ts, req.ResourceType, req.Method, req.URL, truncateStr(req.PostData, 400)))
		} else {
			r.writeLogLocked(fmt.Sprintf("[%s] [NET_REQ] (%s) %s %s\n",
				ts, req.ResourceType, req.Method, req.URL))
		}
		r.mu.Unlock()

	case "Network.responseReceived":
		var p struct {
			RequestID string `json:"requestId"`
			Response  struct {
				Status   int    `json:"status"`
				MimeType string `json:"mimeType"`
			} `json:"response"`
		}
		if err := json.Unmarshal(ev.Params, &p); err != nil {
			return
		}
		r.mu.Lock()
		if req, ok := r.pendingNet[p.RequestID]; ok {
			req.Status = p.Response.Status
			req.MimeType = p.Response.MimeType
		}
		r.mu.Unlock()

	case "Network.loadingFinished":
		var p struct {
			RequestID string `json:"requestId"`
		}
		if err := json.Unmarshal(ev.Params, &p); err != nil {
			return
		}
		r.mu.Lock()
		req, ok := r.pendingNet[p.RequestID]
		if ok {
			delete(r.pendingNet, p.RequestID)
		}
		r.mu.Unlock()
		if !ok || cdp == nil {
			return
		}

		body := ""
		if isTextMime(req.MimeType) {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			b, isB64, err := cdp.GetResponseBody(ctx, req.RequestID)
			cancel()
			if err == nil && !isB64 {
				body = b
			}
		}

		r.mu.Lock()
		if !r.active {
			r.mu.Unlock()
			return
		}
		now := time.Now()
		r.maybeRotateLocked(now)
		ts := now.Format("15:04:05.000")
		bodyFile := ""
		if len(body) > 2048 {
			r.netSeq++
			ext := ".txt"
			if strings.Contains(req.MimeType, "json") {
				ext = ".json"
			} else if strings.Contains(req.MimeType, "html") {
				ext = ".html"
			}
			bodyFile = filepath.Join("net", fmt.Sprintf("%03d_%s%s", r.netSeq, slugFromURL(req.URL), ext))
			_ = os.WriteFile(filepath.Join(r.absSessionDir, bodyFile), []byte(body), 0o644)
		}

		r.writeJSONLLocked(now, "NET_RES", map[string]any{
			"requestId": req.RequestID,
			"status":    req.Status,
			"mimeType":  req.MimeType,
			"method":    req.Method,
			"url":       req.URL,
			"bodyFile":  bodyFile,
			"body":      truncateStr(body, 4096),
		})

		preview := strings.ReplaceAll(truncateStr(body, 300), "\n", " ")
		if bodyFile != "" {
			r.writeLogLocked(fmt.Sprintf("[%s] [NET_RES] %d %s %s | file=%s | preview=%s\n",
				ts, req.Status, req.Method, req.URL, bodyFile, preview))
		} else if preview != "" {
			r.writeLogLocked(fmt.Sprintf("[%s] [NET_RES] %d %s %s | body=%s\n",
				ts, req.Status, req.Method, req.URL, preview))
		} else {
			r.writeLogLocked(fmt.Sprintf("[%s] [NET_RES] %d %s %s\n",
				ts, req.Status, req.Method, req.URL))
		}
		r.mu.Unlock()
	}
}

func (r *DebugRecorder) writeJSONLLocked(now time.Time, typ string, data any) {
	if r.jsonlFile == nil {
		return
	}
	entry := timelineEntry{
		Time: now.Format("2006-01-02T15:04:05.000Z07:00"),
		Type: typ,
		Data: data,
	}
	if b, err := json.Marshal(entry); err == nil {
		_, _ = r.jsonlFile.Write(append(b, '\n'))
		r.eventCount++
	}
}

func (r *DebugRecorder) writeLogLocked(line string) {
	if r.logFile == nil {
		return
	}
	_, _ = r.logFile.WriteString(line)
}

func shouldCaptureResource(resType, url string) bool {
	if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
		return false
	}
	lower := strings.ToLower(url)
	// Filter out static assets and third-party Mobage/CDN noise.
	for _, skip := range []string{
		"/assets/", "/assets_en/", "/assets_jp/",
		"akamaized.net", "connect.mobage.jp", "widget.mobage.jp", "app.mobage.jp",
		"datadoghq", "/rest/sound/",
	} {
		if strings.Contains(lower, skip) {
			return false
		}
	}
	switch resType {
	case "XHR", "Fetch", "Document":
		return true
	default:
		return false
	}
}

func isTextMime(mime string) bool {
	m := strings.ToLower(mime)
	return m == "" || strings.Contains(m, "json") || strings.Contains(m, "text") ||
		strings.Contains(m, "javascript") || strings.Contains(m, "xml")
}

func slugFromURL(rawURL string) string {
	s := rawURL
	if idx := strings.Index(s, "#"); idx >= 0 {
		s = s[idx+1:]
	} else if idx := strings.Index(s, "://"); idx >= 0 {
		s = s[idx+3:]
		if slash := strings.Index(s, "/"); slash >= 0 {
			s = s[slash+1:]
		}
	}
	if q := strings.Index(s, "?"); q >= 0 {
		s = s[:q]
	}
	s = nonFileSafeRe.ReplaceAllString(s, "_")
	s = strings.Trim(s, "_")
	if s == "" {
		s = "page"
	}
	if len(s) > 48 {
		s = s[:48]
	}
	return s
}

func truncateStr(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "...(truncated)"
}
