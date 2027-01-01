package workflow

import (
	"context"
	"fmt"
	"image"
	"log"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gbf-auto-runner/internal/browser"
	"gbf-auto-runner/internal/vision"
)

// CDPDriver abstracts the CDP client methods used by workflows so state machines
// can be tested offline with mock drivers.
type CDPDriver interface {
	AcquireNetwork(ctx context.Context) error
	ReleaseNetwork(ctx context.Context) error
	OnEvent(fn func(browser.CDPEvent)) func()
	GetResponseBody(ctx context.Context, requestID string) (string, bool, error)
	Eval(ctx context.Context, expression string) (any, error)
	CurrentURL(ctx context.Context) (string, error)
	BodyText(ctx context.Context) (string, error)
	Navigate(ctx context.Context, url string) error
	Screenshot(ctx context.Context) (image.Image, []byte, error)
	Click(ctx context.Context, x, y float64) error
	ClickImagePixel(ctx context.Context, px, py int) error
	FindElement(ctx context.Context, selector string, containsText string) (browser.ElementRect, error)
}

// Runner provides high-level automation primitives on top of CDP and template matching.
type Runner struct {
	CDP          CDPDriver
	Recorder     *browser.DebugRecorder
	TemplatesDir string
	CapturesDir  string
	Logger       *log.Logger
	rng          *rand.Rand
}

// NewRunner creates a workflow runner using the given CDP driver and asset directories.
func NewRunner(cdp CDPDriver, templatesDir, capturesDir string, logger *log.Logger) *Runner {
	if logger == nil {
		logger = log.New(os.Stdout, "[runner] ", log.Ltime)
	}
	return &Runner{
		CDP:          cdp,
		TemplatesDir: templatesDir,
		CapturesDir:  capturesDir,
		Logger:       logger,
		rng:          rand.New(rand.NewSource(time.Now().UnixNano())),
	}
}

// SetRecorder attaches a DebugRecorder so workflows can auto-start debug sessions
// and record state transitions, automated clicks, and forensic failure snapshots.
func (r *Runner) SetRecorder(rec *browser.DebugRecorder) {
	r.Recorder = rec
}

// EnsureDebugStarted auto-starts debug recording if not already active.
func (r *Runner) EnsureDebugStarted(reason string) {
	if r != nil && r.Recorder != nil {
		_, _ = r.Recorder.EnsureStarted(reason)
	}
}

// LogStep records a structured workflow step/heartbeat into the active debug session.
func (r *Runner) LogStep(ev browser.ScriptStepEvent) {
	if r != nil && r.Recorder != nil {
		r.Recorder.RecordScriptStep(ev)
	}
}

// RecordFailure captures a full forensic failure snapshot (DOM, popups, battle state, screenshot)
// into the active debug session before recovery navigates away.
func (r *Runner) RecordFailure(ctx context.Context, rep browser.FailureReport) {
	if r != nil && r.Recorder != nil {
		r.Recorder.CaptureFailureSnapshot(ctx, rep)
	}
}

// SaveScreenshot captures the current WebView viewport and saves it to CapturesDir.
func (r *Runner) SaveScreenshot(ctx context.Context, name string) (string, image.Rectangle, error) {
	if err := os.MkdirAll(r.CapturesDir, 0o755); err != nil {
		return "", image.Rectangle{}, err
	}
	if name == "" {
		name = time.Now().Format("20060102_150405")
	}
	if !strings.HasSuffix(strings.ToLower(name), ".png") {
		name += ".png"
	}

	img, pngBytes, err := r.CDP.Screenshot(ctx)
	if err != nil {
		return "", image.Rectangle{}, err
	}
	outPath := filepath.Join(r.CapturesDir, name)
	if err := os.WriteFile(outPath, pngBytes, 0o644); err != nil {
		return "", image.Rectangle{}, err
	}
	return outPath, img.Bounds(), nil
}

// FindTemplate captures a screenshot and searches for a template image from TemplatesDir.
func (r *Runner) FindTemplate(ctx context.Context, templateName string, threshold float64) (vision.MatchResult, error) {
	screen, _, err := r.CDP.Screenshot(ctx)
	if err != nil {
		return vision.MatchResult{}, err
	}
	return r.FindTemplateInImage(screen, templateName, threshold)
}

// FindTemplateInImage searches for a template file inside an already-captured screenshot.
func (r *Runner) FindTemplateInImage(screen image.Image, templateName string, threshold float64) (vision.MatchResult, error) {
	path := templateName
	if !filepath.IsAbs(path) {
		path = filepath.Join(r.TemplatesDir, templateName)
	}
	tmpl, err := vision.LoadImage(path)
	if err != nil {
		return vision.MatchResult{}, err
	}
	return vision.MatchTemplate(screen, tmpl, threshold, image.Rectangle{})
}

// HasTemplate returns true if the template file exists in TemplatesDir.
func (r *Runner) HasTemplate(templateName string) bool {
	path := templateName
	if !filepath.IsAbs(path) {
		path = filepath.Join(r.TemplatesDir, templateName)
	}
	_, err := os.Stat(path)
	return err == nil
}

// SelectorTarget defines a DOM CSS selector with optional substring text filter.
type SelectorTarget struct {
	Selector string
	Text     string
}

// ClickElement clicks inside a DOM ElementRect with a small human-like random offset.
// It temporarily enables overlay passthrough so open UI popups (such as【当前进程】)
// never intercept automated clicks on underlying game elements.
func (r *Runner) ClickElement(ctx context.Context, el browser.ElementRect) error {
	return r.clickElementWithMeta(ctx, "", "", el)
}

func (r *Runner) clickElementWithMeta(ctx context.Context, selector, filterTxt string, el browser.ElementRect) error {
	cx := el.X + el.Width/2
	cy := el.Y + el.Height/2
	// Center-weighted triangular jitter (sum of two uniforms centered at 0) for more natural clicks.
	if el.Width > 8 {
		cx += (r.rng.Float64() + r.rng.Float64() - 1.0) * el.Width * 0.35
	}
	if el.Height > 8 {
		cy += (r.rng.Float64() + r.rng.Float64() - 1.0) * el.Height * 0.35
	}
	if r.Recorder != nil {
		r.Recorder.RecordScriptClick(browser.ScriptClickEvent{
			Selector:  selector,
			FilterTxt: filterTxt,
			Tag:       el.Tag,
			ID:        el.ID,
			ClassName: el.ClassName,
			Text:      el.Text,
			ClickX:    cx,
			ClickY:    cy,
			RectX:     el.X,
			RectY:     el.Y,
			RectW:     el.Width,
			RectH:     el.Height,
		})
	}
	toggled, _ := r.CDP.Eval(ctx, "Boolean(window.__gbfSetOverlayPassthrough && window.__gbfSetOverlayPassthrough(true))")
	if b, _ := toggled.(bool); b {
		defer func() {
			_, _ = r.CDP.Eval(context.Background(), "window.__gbfSetOverlayPassthrough && window.__gbfSetOverlayPassthrough(false)")
		}()
	}
	return r.CDP.Click(ctx, cx, cy)
}

// ClickSelector finds the first visible DOM element matching selector (and optional containsText)
// and dispatches a CDP mouse click on it.
func (r *Runner) ClickSelector(ctx context.Context, selector string, containsText string) (bool, browser.ElementRect, error) {
	el, err := r.CDP.FindElement(ctx, selector, containsText)
	if err != nil {
		return false, browser.ElementRect{}, err
	}
	if !el.Found || !el.Visible {
		return false, el, nil
	}
	if err := r.clickElementWithMeta(ctx, selector, containsText, el); err != nil {
		return false, el, err
	}
	return true, el, nil
}

// ClickAnySelector tries a list of DOM selector targets in order and clicks the first visible match.
func (r *Runner) ClickAnySelector(ctx context.Context, targets ...SelectorTarget) (bool, SelectorTarget, browser.ElementRect, error) {
	for _, t := range targets {
		clicked, el, err := r.ClickSelector(ctx, t.Selector, t.Text)
		if err != nil {
			return false, t, el, err
		}
		if clicked {
			return true, t, el, nil
		}
	}
	return false, SelectorTarget{}, browser.ElementRect{}, nil
}

// ClickMatch clicks inside a matched rectangle with a small human-like random offset.
func (r *Runner) ClickMatch(ctx context.Context, m vision.MatchResult) error {
	w := m.Rect.Dx()
	h := m.Rect.Dy()
	dx := 0
	dy := 0
	if w > 8 {
		dx = r.rng.Intn(w/2) - w/4
	}
	if h > 8 {
		dy = r.rng.Intn(h/2) - h/4
	}
	px := m.CenterX + dx
	py := m.CenterY + dy
	return r.CDP.ClickImagePixel(ctx, px, py)
}

// ClickTemplateIfFound looks for templateName on the current screen and clicks it if found.
func (r *Runner) ClickTemplateIfFound(ctx context.Context, screen image.Image, templateName string, threshold float64) (bool, vision.MatchResult, error) {
	if !r.HasTemplate(templateName) {
		return false, vision.MatchResult{}, nil
	}
	m, err := r.FindTemplateInImage(screen, templateName, threshold)
	if err != nil {
		return false, vision.MatchResult{}, err
	}
	if !m.Found {
		return false, m, nil
	}
	if err := r.ClickMatch(ctx, m); err != nil {
		return false, m, err
	}
	return true, m, nil
}

// SleepJitter sleeps for base + random(0, jitter) while respecting context cancellation.
func (r *Runner) SleepJitter(ctx context.Context, base, jitter time.Duration) error {
	d := base
	if jitter > 0 {
		d += time.Duration(r.rng.Int63n(int64(jitter)))
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// CheckSafety inspects URL and page text for human verification / CAPTCHA prompts.
// If detected, the automation MUST pause/stop and let the user handle it manually.
func (r *Runner) CheckSafety(ctx context.Context, currentURL string) error {
	lowerURL := strings.ToLower(currentURL)
	if strings.Contains(lowerURL, "captcha") || strings.Contains(lowerURL, "verify") {
		return fmt.Errorf("检测到验证页面 (%s)，已自动暂停，请手动处理", currentURL)
	}
	text, err := r.CDP.BodyText(ctx)
	if err != nil {
		return nil
	}
	lowerText := strings.ToLower(text)
	for _, kw := range []string{"captcha", "画像認証", "認証コード", "私はロボットではありません"} {
		if strings.Contains(lowerText, kw) {
			return fmt.Errorf("检测到人机验证提示 (%s)，已自动暂停，请手动处理", kw)
		}
	}
	return nil
}
