package browser

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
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

// ScriptStepEvent records automation workflow state transitions and heartbeats.
type ScriptStepEvent struct {
	Mode      string         `json:"mode,omitempty"`   // "self" | "assist" | "queue"
	Task      string         `json:"task,omitempty"`   // Task name
	Round     int            `json:"round,omitempty"`  // 1-based current round
	Target    int            `json:"target,omitempty"` // Target rounds
	Succeeded int            `json:"succeeded,omitempty"`
	Failed    int            `json:"failed,omitempty"`
	Phase     string         `json:"phase,omitempty"` // "supporter" | "raid" | "result" | "heartbeat" | "assist" | "queue"
	URL       string         `json:"url,omitempty"`
	Message   string         `json:"message"`
	Extra     map[string]any `json:"extra,omitempty"`
}

// ScriptClickEvent records an automated CDP click dispatched by the workflow runner.
type ScriptClickEvent struct {
	Selector  string  `json:"selector"`
	FilterTxt string  `json:"filterText,omitempty"`
	URL       string  `json:"url,omitempty"`
	Tag       string  `json:"tag"`
	ID        string  `json:"id"`
	ClassName string  `json:"className"`
	Text      string  `json:"text"`
	ClickX    float64 `json:"clickX"`
	ClickY    float64 `json:"clickY"`
	RectX     float64 `json:"rectX"`
	RectY     float64 `json:"rectY"`
	RectW     float64 `json:"rectW"`
	RectH     float64 `json:"rectH"`
}

// FailureReport provides workflow-side context when a round fails, stalls, or pauses.
type FailureReport struct {
	Kind             string         `json:"kind"` // "round_fail" | "circuit_breaker" | "safety_pause"
	Mode             string         `json:"mode"` // "self" | "assist"
	Task             string         `json:"task"`
	Round            int            `json:"round"`
	Target           int            `json:"target"`
	Phase            string         `json:"phase"`
	Reason           string         `json:"reason"`
	URL              string         `json:"url"`
	StuckForMs       int64          `json:"stuckForMs"`
	RaidElapsedMs    int64          `json:"raidElapsedMs,omitempty"`
	BattleIdleMs     int64          `json:"battleIdleMs,omitempty"`
	WaitingAfterWipe bool           `json:"waitingAfterWipe,omitempty"`
	NetAcquired      bool           `json:"netAcquired"`
	LastBattleSig    string         `json:"lastBattleSig,omitempty"`
	CDPError         string         `json:"cdpError,omitempty"`
	Extra            map[string]any `json:"extra,omitempty"`
}

type failureDOMProbe struct {
	URL             string `json:"url"`
	Title           string `json:"title"`
	ReadyState      string `json:"readyState"`
	VisibilityState string `json:"visibilityState"`
	HasFocus        bool   `json:"hasFocus"`
	Viewport        string `json:"viewport"`
	ActivePopups    []struct {
		Selector string   `json:"selector"`
		Class    string   `json:"class"`
		Title    string   `json:"title"`
		Body     string   `json:"body"`
		Buttons  []string `json:"buttons"`
	} `json:"activePopups"`
	BattleState map[string]any `json:"battleState,omitempty"`
	KeyElements []struct {
		Selector string `json:"selector"`
		Found    bool   `json:"found"`
		Visible  bool   `json:"visible"`
		InView   bool   `json:"inView"`
		Class    string `json:"class,omitempty"`
		Rect     string `json:"rect,omitempty"`
		Text     string `json:"text,omitempty"`
	} `json:"keyElements"`
	OuterHTML string `json:"outerHTML,omitempty"`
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

type netBodyJob struct {
	cdp *CDPClient
	req *pendingNetReq
}

// DebugRecorder records a chronological session of page snapshots, user clicks,
// and CDP network requests/responses when debug mode is toggled ON.
type DebugRecorder struct {
	baseDir           string
	rotateInterval    time.Duration
	maxSessions       int
	maxFailureKeep    int
	maxTotalBytes     int64
	netBodyCh         chan netBodyJob
	workerOnce        sync.Once

	mu               sync.Mutex
	cdp              *CDPClient
	cdpHooked        bool
	active           bool
	compactMode      bool // When true, skips fetching/writing full HTTP response bodies while keeping timeline + failure snapshots
	segmentStartedAt time.Time
	sessionDir       string
	absSessionDir    string
	jsonlFile        *os.File
	logFile          *os.File
	pageSeq          int
	netSeq           int
	failSeq          int
	eventCount       int
	lastWSLogAt      time.Time
	pendingNet       map[string]*pendingNetReq
}

// NewDebugRecorder creates a recorder writing session folders under baseDir (default "logs"),
// automatically rotating into a new timestamped directory every 5 minutes while active
// and pruning old sessions to keep disk usage bounded.
func NewDebugRecorder(baseDir string) *DebugRecorder {
	if baseDir == "" {
		baseDir = "logs"
	}
	return &DebugRecorder{
		baseDir:        baseDir,
		rotateInterval: 5 * time.Minute,
		maxSessions:    30,
		maxFailureKeep: 50,
		maxTotalBytes:  512 * 1024 * 1024, // 512 MB cap
		netBodyCh:      make(chan netBodyJob, 64),
		pendingNet:     make(map[string]*pendingNetReq),
	}
}

// SetCompactMode toggles compact recording mode (skips full HTTP response body capture
// to reduce I/O and disk usage, while still recording timeline events and forensic failure snapshots).
func (r *DebugRecorder) SetCompactMode(compact bool) {
	r.mu.Lock()
	r.compactMode = compact
	r.mu.Unlock()
}

func (r *DebugRecorder) ensureWorkers() {
	r.workerOnce.Do(func() {
		for i := 0; i < 2; i++ {
			go r.netBodyWorker()
		}
	})
}

func (r *DebugRecorder) netBodyWorker() {
	for job := range r.netBodyCh {
		r.processFinishedNetReq(job.cdp, job.req)
	}
}

func (r *DebugRecorder) processFinishedNetReq(cdp *CDPClient, req *pendingNetReq) {
	if req == nil {
		return
	}
	r.mu.Lock()
	active := r.active
	compact := r.compactMode
	r.mu.Unlock()
	if !active {
		return
	}

	body := ""
	if !compact && cdp != nil && isTextMime(req.MimeType) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		b, isB64, err := cdp.GetResponseBody(ctx, req.RequestID)
		cancel()
		if err == nil && !isB64 {
			body = b
		}
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.active {
		return
	}
	now := time.Now()
	r.maybeRotateLocked(now)
	ts := now.Format("15:04:05.000")
	bodyFile := ""
	if !compact && len(body) > 2048 {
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

// EnsureStarted guarantees debug recording is active (auto-starting a session if currently off)
// and logs an initial SCRIPT event describing why it was started.
func (r *DebugRecorder) EnsureStarted(reason string) (RecorderStatus, error) {
	r.mu.Lock()
	alreadyActive := r.active
	r.mu.Unlock()

	st, err := r.Start()
	if err != nil {
		return st, err
	}
	if reason != "" {
		prefix := "自动开启 Debug 录制: "
		if alreadyActive {
			prefix = "复用已开启的 Debug 录制: "
		}
		r.RecordScriptStep(ScriptStepEvent{
			Phase:   "debug",
			Message: prefix + reason,
		})
	}
	return st, nil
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
		go func(client *CDPClient) {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			_ = client.AcquireNetwork(ctx)
			cancel()
		}(cdp)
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
	if err := os.MkdirAll(filepath.Join(absDir, "failures"), 0o755); err != nil {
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
	r.failSeq = 0

	go r.pruneOldSessions(absDir)
	return nil
}

// pruneOldSessions removes old session_* directories when count or total disk usage exceeds limits.
// Sessions containing forensic failure snapshots are preserved longer than routine sessions.
func (r *DebugRecorder) pruneOldSessions(activeAbsDir string) {
	if r.maxSessions <= 0 && r.maxTotalBytes <= 0 {
		return
	}
	absBase, err := filepath.Abs(r.baseDir)
	if err != nil {
		return
	}
	entries, err := os.ReadDir(absBase)
	if err != nil {
		return
	}

	type sessInfo struct {
		path       string
		name       string
		modTime    time.Time
		size       int64
		hasFailure bool
	}

	var sessions []sessInfo
	var totalBytes int64
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), "session_") {
			continue
		}
		full := filepath.Join(absBase, e.Name())
		info, err := e.Info()
		if err != nil {
			continue
		}
		sz := dirSizeBytes(full)
		hasFail := dirHasFiles(filepath.Join(full, "failures"))
		sessions = append(sessions, sessInfo{
			path:       full,
			name:       e.Name(),
			modTime:    info.ModTime(),
			size:       sz,
			hasFailure: hasFail,
		})
		totalBytes += sz
	}

	// Sort oldest first so we evict the oldest sessions first.
	sort.Slice(sessions, func(i, j int) bool {
		if !sessions[i].modTime.Equal(sessions[j].modTime) {
			return sessions[i].modTime.Before(sessions[j].modTime)
		}
		return sessions[i].name < sessions[j].name
	})

	normalCount := 0
	failCount := 0
	for _, s := range sessions {
		if s.hasFailure {
			failCount++
		} else {
			normalCount++
		}
	}

	// Pass 1: evict oldest non-failure sessions first when exceeding maxSessions or maxTotalBytes.
	removed := make([]bool, len(sessions))
	for i, s := range sessions {
		if s.path == activeAbsDir || s.hasFailure {
			continue
		}
		overCount := r.maxSessions > 0 && normalCount > r.maxSessions
		overBytes := r.maxTotalBytes > 0 && totalBytes > r.maxTotalBytes
		if !overCount && !overBytes {
			break
		}
		if os.RemoveAll(s.path) == nil {
			removed[i] = true
			normalCount--
			totalBytes -= s.size
		}
	}

	// Pass 2: if still over maxFailureKeep or maxTotalBytes, evict oldest failure sessions too.
	for i, s := range sessions {
		if removed[i] || s.path == activeAbsDir || !s.hasFailure {
			continue
		}
		overFail := r.maxFailureKeep > 0 && failCount > r.maxFailureKeep
		overBytes := r.maxTotalBytes > 0 && totalBytes > r.maxTotalBytes
		if !overFail && !overBytes {
			break
		}
		if os.RemoveAll(s.path) == nil {
			removed[i] = true
			failCount--
			totalBytes -= s.size
		}
	}
}

func dirSizeBytes(root string) int64 {
	var total int64
	_ = filepath.WalkDir(root, func(_ string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}

func dirHasFiles(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() {
			return true
		}
	}
	return false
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

// RecordScriptStep appends a workflow state / heartbeat entry to the timeline.
func (r *DebugRecorder) RecordScriptStep(ev ScriptStepEvent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.active {
		return
	}

	now := time.Now()
	r.maybeRotateLocked(now)
	ts := now.Format("15:04:05.000")
	r.writeJSONLLocked(now, "SCRIPT", ev)

	var ctxParts []string
	if ev.Mode != "" {
		ctxParts = append(ctxParts, ev.Mode)
	}
	if ev.Task != "" {
		if ev.Target > 0 {
			ctxParts = append(ctxParts, fmt.Sprintf("%s %d/%d", ev.Task, ev.Round, ev.Target))
		} else {
			ctxParts = append(ctxParts, ev.Task)
		}
	}
	if ev.Phase != "" {
		ctxParts = append(ctxParts, ev.Phase)
	}
	tag := ""
	if len(ctxParts) > 0 {
		tag = "[" + strings.Join(ctxParts, " | ") + "] "
	}
	urlSuffix := ""
	if ev.URL != "" {
		urlSuffix = " | url=" + ev.URL
	}
	extraSuffix := ""
	if len(ev.Extra) > 0 {
		if b, err := json.Marshal(ev.Extra); err == nil {
			extraSuffix = " | extra=" + string(b)
		}
	}
	r.writeLogLocked(fmt.Sprintf("[%s] [SCRIPT] %s%s%s%s\n", ts, tag, ev.Message, urlSuffix, extraSuffix))
}

// RecordScriptClick appends an automated CDP click entry to the timeline.
func (r *DebugRecorder) RecordScriptClick(ev ScriptClickEvent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.active {
		return
	}

	now := time.Now()
	r.maybeRotateLocked(now)
	ts := now.Format("15:04:05.000")
	r.writeJSONLLocked(now, "SCRIPT_CLICK", ev)
	r.writeLogLocked(fmt.Sprintf("[%s] [SCRIPT_CLICK] selector=%q -> <%s id=%q class=%q> click=(%.1f,%.1f) rect=(%.0f,%.0f %.0fx%.0f) text=%q | url=%s\n",
		ts, ev.Selector, ev.Tag, ev.ID, ev.ClassName, ev.ClickX, ev.ClickY, ev.RectX, ev.RectY, ev.RectW, ev.RectH, ev.Text, ev.URL))
}

// CaptureFailureSnapshot collects a synchronous forensic dump (live DOM HTML, popup & gGameStatus probe,
// and viewport PNG screenshot) right at the moment of a failure/stall/pause before recovery navigates away.
func (r *DebugRecorder) CaptureFailureSnapshot(ctx context.Context, rep FailureReport) {
	r.mu.Lock()
	active := r.active
	cdp := r.cdp
	r.mu.Unlock()
	if !active {
		return
	}

	if ctx == nil {
		ctx = context.Background()
	}

	var probe failureDOMProbe
	var pngBytes []byte
	var probeErrStr, shotErrStr string

	if cdp != nil {
		pCtx, pCancel := context.WithTimeout(ctx, 2500*time.Millisecond)
		v, err := cdp.Eval(pCtx, failureProbeJS)
		pCancel()
		if err != nil {
			probeErrStr = err.Error()
		} else if rawStr, ok := v.(string); ok && rawStr != "" {
			_ = json.Unmarshal([]byte(rawStr), &probe)
		}

		sCtx, sCancel := context.WithTimeout(ctx, 2500*time.Millisecond)
		_, shot, err := cdp.Screenshot(sCtx)
		sCancel()
		if err != nil {
			shotErrStr = err.Error()
		} else {
			pngBytes = shot
		}
	}

	if rep.URL == "" && probe.URL != "" {
		rep.URL = probe.URL
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.active {
		return
	}

	now := time.Now()
	r.maybeRotateLocked(now)
	r.failSeq++
	slug := slugFromURL(rep.URL)
	baseName := fmt.Sprintf("fail_%03d_%s", r.failSeq, slug)

	var htmlRel, pngRel, jsonRel string
	if probe.OuterHTML != "" {
		htmlRel = filepath.Join("failures", baseName+".html")
		_ = os.WriteFile(filepath.Join(r.absSessionDir, htmlRel), []byte(probe.OuterHTML), 0o644)
		probe.OuterHTML = "" // omit raw HTML from JSON summary
	}
	if len(pngBytes) > 0 {
		pngRel = filepath.Join("failures", baseName+".png")
		_ = os.WriteFile(filepath.Join(r.absSessionDir, pngRel), pngBytes, 0o644)
	}

	fullDoc := map[string]any{
		"timestamp":       now.Format("2006-01-02T15:04:05.000Z07:00"),
		"report":          rep,
		"domProbe":        probe,
		"probeError":      probeErrStr,
		"screenshotError": shotErrStr,
		"htmlFile":        htmlRel,
		"screenshotFile":  pngRel,
	}
	jsonRel = filepath.Join("failures", baseName+".json")
	if jb, err := json.MarshalIndent(fullDoc, "", "  "); err == nil {
		_ = os.WriteFile(filepath.Join(r.absSessionDir, jsonRel), jb, 0o644)
	}
	fullDoc["jsonFile"] = jsonRel

	r.writeJSONLLocked(now, "SCRIPT_FAIL", fullDoc)

	ts := now.Format("15:04:05.000")
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("[%s] [SCRIPT_FAIL] kind=%s mode=%s task=%q round=%d/%d phase=%s | reason=%s\n",
		ts, rep.Kind, rep.Mode, rep.Task, rep.Round, rep.Target, rep.Phase, rep.Reason))
	sb.WriteString(fmt.Sprintf("    url=%s | stuck=%dms raidElapsed=%dms battleIdle=%dms wipeWait=%v netAcquired=%v\n",
		rep.URL, rep.StuckForMs, rep.RaidElapsedMs, rep.BattleIdleMs, rep.WaitingAfterWipe, rep.NetAcquired))
	if rep.CDPError != "" || probeErrStr != "" {
		sb.WriteString(fmt.Sprintf("    cdpErr=%q probeErr=%q\n", rep.CDPError, probeErrStr))
	}
	if probe.VisibilityState != "" || probe.Viewport != "" {
		sb.WriteString(fmt.Sprintf("    page: visibility=%s focus=%v ready=%s viewport=%s\n",
			probe.VisibilityState, probe.HasFocus, probe.ReadyState, probe.Viewport))
	}
	if len(probe.ActivePopups) > 0 {
		for _, pop := range probe.ActivePopups {
			sb.WriteString(fmt.Sprintf("    popup: %s class=%q title=%q body=%q buttons=%v\n",
				pop.Selector, pop.Class, pop.Title, truncateStr(pop.Body, 140), pop.Buttons))
		}
	} else {
		sb.WriteString("    popup: (none visible)\n")
	}
	if len(probe.BattleState) > 0 {
		if b, err := json.Marshal(probe.BattleState); err == nil {
			sb.WriteString(fmt.Sprintf("    battleState: %s\n", string(b)))
		}
	}
	var visBtns []string
	for _, ke := range probe.KeyElements {
		if ke.Found {
			visBtns = append(visBtns, fmt.Sprintf("%s(vis=%v,inView=%v,rect=%s)", ke.Selector, ke.Visible, ke.InView, ke.Rect))
		}
	}
	if len(visBtns) > 0 {
		sb.WriteString(fmt.Sprintf("    controls: %s\n", strings.Join(visBtns, "; ")))
	}
	sb.WriteString(fmt.Sprintf("    files: json=%s html=%s png=%s\n", jsonRel, htmlRel, pngRel))
	r.writeLogLocked(sb.String())
}

const failureProbeJS = `(() => {
	try {
		const out = {
			url: location.href || '',
			title: document.title || '',
			readyState: document.readyState || '',
			visibilityState: document.visibilityState || '',
			hasFocus: document.hasFocus ? document.hasFocus() : false,
			viewport: window.innerWidth + 'x' + window.innerHeight + '@' + (window.devicePixelRatio || 1),
			activePopups: [],
			battleState: null,
			keyElements: [],
			outerHTML: document.documentElement ? document.documentElement.outerHTML : ''
		};

		const isVis = (el) => {
			if (!el) return false;
			const st = window.getComputedStyle(el);
			if (!st || st.display === 'none' || st.visibility === 'hidden' || parseFloat(st.opacity) === 0) return false;
			const r = el.getBoundingClientRect();
			return r.width > 2 && r.height > 2;
		};

		const popNodes = document.querySelectorAll('div#pop > div, div#pop-force > div, div.cnt-error');
		for (const p of popNodes) {
			if (!isVis(p)) continue;
			const hdr = p.querySelector('.prt-popup-header, .prt-popup-header-sm, .txt-error-title');
			const bdy = p.querySelector('.prt-popup-body, .prt-popup-body-sm, .txt-popup-body, .txt-message');
			const btns = [];
			p.querySelectorAll('[class*="btn-"]').forEach((b) => {
				if (isVis(b)) btns.push((typeof b.className === 'string' ? b.className.trim() : b.tagName));
			});
			out.activePopups.push({
				selector: p.parentElement && p.parentElement.id ? ('#' + p.parentElement.id) : p.tagName.toLowerCase(),
				class: typeof p.className === 'string' ? p.className.trim() : '',
				title: hdr ? (hdr.innerText || hdr.textContent || '').trim().replace(/\s+/g, ' ').slice(0, 80) : '',
				body: bdy ? (bdy.innerText || bdy.textContent || '').trim().replace(/\s+/g, ' ').slice(0, 240) : '',
				buttons: btns
			});
		}

		if (window.stage && window.stage.gGameStatus) {
			const s = window.stage.gGameStatus;
			const bs = {
				turn: s.turn || 0,
				auto_attack: s.auto_attack || 0,
				attacking: s.attacking || 0,
				lock: s.lock || 0,
				finish: s.finish || 0
			};
			if (s.boss && Array.isArray(s.boss.param)) {
				bs.boss = s.boss.param.map((b) => b ? { hp: b.hp, hpmax: b.hpmax, alive: b.alive, recast: b.recast } : null);
			}
			if (s.player && Array.isArray(s.player.param)) {
				bs.party = s.player.param.map((p) => p ? { name: p.name, hp: p.hp, hpmax: p.hpmax, alive: p.alive, recast: p.recast } : null);
			}
			out.battleState = bs;
		}

		const watchSels = [
			'div.cnt-raid > div.btn-auto',
			'.btn-ready-auto',
			'.btn-attack-start',
			'.btn-result',
			'.btn-revival',
			'div.cnt-raid .prt-tips',
			'div#pop .btn-usual-ok',
			'div#pop .btn-usual-close',
			'div#pop .btn-cheer',
			'div#pop-force .btn-usual-ok',
			'.btn-supporter.lis-supporter',
			'.btn-usual-ok.se-quest-start',
			'div#cnt-result'
		];
		for (const sel of watchSels) {
			const el = document.querySelector(sel);
			if (!el) {
				out.keyElements.push({ selector: sel, found: false, visible: false, inView: false });
				continue;
			}
			const r = el.getBoundingClientRect();
			const vis = isVis(el);
			const inView = vis && r.right > 0 && r.bottom > 0 && r.left < window.innerWidth && r.top < window.innerHeight;
			out.keyElements.push({
				selector: sel,
				found: true,
				visible: vis,
				inView: inView,
				class: typeof el.className === 'string' ? el.className.trim() : '',
				rect: Math.round(r.left) + ',' + Math.round(r.top) + ' ' + Math.round(r.width) + 'x' + Math.round(r.height),
				text: (el.innerText || el.textContent || '').trim().replace(/\s+/g, ' ').slice(0, 40)
			});
		}

		return JSON.stringify(out);
	} catch (e) {
		return JSON.stringify({ url: location.href || '', title: 'probe_exception: ' + String(e) });
	}
})()`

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

		// Dispatch response body retrieval asynchronously so CDPClient.dispatchEvents()
		// is never blocked by slow GetResponseBody RPCs or disk writes.
		r.ensureWorkers()
		select {
		case r.netBodyCh <- netBodyJob{cdp: cdp, req: req}:
		default:
			// Drop body fetch if worker queue is saturated to protect event pipeline.
		}

	case "Network.loadingFailed":
		var p struct {
			RequestID     string `json:"requestId"`
			Type          string `json:"type"`
			ErrorText     string `json:"errorText"`
			Canceled      bool   `json:"canceled"`
			BlockedReason string `json:"blockedReason"`
		}
		if err := json.Unmarshal(ev.Params, &p); err != nil {
			return
		}
		r.mu.Lock()
		req, ok := r.pendingNet[p.RequestID]
		if ok {
			delete(r.pendingNet, p.RequestID)
		}
		if !r.active {
			r.mu.Unlock()
			return
		}
		// Only log tracked business requests (skip static images/audio cancellations).
		if !ok && p.Type != "XHR" && p.Type != "Fetch" && p.Type != "Document" {
			r.mu.Unlock()
			return
		}
		method, u := "", ""
		if ok {
			method = req.Method
			u = req.URL
		}
		now := time.Now()
		r.maybeRotateLocked(now)
		ts := now.Format("15:04:05.000")
		r.writeJSONLLocked(now, "NET_FAIL", map[string]any{
			"requestId":     p.RequestID,
			"type":          p.Type,
			"method":        method,
			"url":           u,
			"errorText":     p.ErrorText,
			"canceled":      p.Canceled,
			"blockedReason": p.BlockedReason,
		})
		r.writeLogLocked(fmt.Sprintf("[%s] [NET_FAIL] (%s) %s %s | err=%q canceled=%v blocked=%q\n",
			ts, p.Type, method, u, p.ErrorText, p.Canceled, p.BlockedReason))
		r.mu.Unlock()

	case "Network.webSocketFrameReceived", "Network.webSocketFrameSent":
		var p struct {
			Response struct {
				PayloadData string `json:"payloadData"`
			} `json:"response"`
		}
		if err := json.Unmarshal(ev.Params, &p); err != nil {
			return
		}
		payload := strings.TrimSpace(p.Response.PayloadData)
		// Ignore Engine.IO ping/pong/noop frames ("2", "3", "6").
		if len(payload) <= 2 {
			return
		}
		dir := "WS_RX"
		if ev.Method == "Network.webSocketFrameSent" {
			dir = "WS_TX"
		}
		r.mu.Lock()
		if !r.active {
			r.mu.Unlock()
			return
		}
		now := time.Now()
		// Throttle noisy mvpUpdate broadcasts to at most once every 10s so timeline.log stays crisp.
		if strings.Contains(payload, `"mvpUpdate"`) && !strings.Contains(payload, `"bossUpdate"`) && now.Sub(r.lastWSLogAt) < 10*time.Second {
			r.mu.Unlock()
			return
		}
		r.lastWSLogAt = now
		r.maybeRotateLocked(now)
		ts := now.Format("15:04:05.000")
		short := strings.ReplaceAll(truncateStr(payload, 260), "\n", " ")
		r.writeJSONLLocked(now, dir, map[string]any{"payload": short})
		r.writeLogLocked(fmt.Sprintf("[%s] [%s] %s\n", ts, dir, short))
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
