package workflow

import (
	"context"
	"encoding/json"
	"image"
	"io"
	"log"
	"sync"
	"testing"
	"time"

	"gbf-auto-runner/internal/browser"
)

type mockCDPDriver struct {
	mu       sync.Mutex
	url      string
	handlers []func(browser.CDPEvent)
	evalFn   func(expr string) (any, error)
	findFn   func(selector, containsText string) (browser.ElementRect, error)
	clickFn  func(x, y float64) error
	navFn    func(url string) error
}

func (m *mockCDPDriver) AcquireNetwork(context.Context) error { return nil }
func (m *mockCDPDriver) ReleaseNetwork(context.Context) error { return nil }
func (m *mockCDPDriver) OnEvent(fn func(browser.CDPEvent)) func() {
	m.mu.Lock()
	m.handlers = append(m.handlers, fn)
	m.mu.Unlock()
	return func() {}
}
func (m *mockCDPDriver) emit(ev browser.CDPEvent) {
	m.mu.Lock()
	hs := append([]func(browser.CDPEvent){}, m.handlers...)
	m.mu.Unlock()
	for _, h := range hs {
		h(ev)
	}
}
func (m *mockCDPDriver) GetResponseBody(context.Context, string) (string, bool, error) {
	return "", false, nil
}
func (m *mockCDPDriver) Eval(_ context.Context, expr string) (any, error) {
	if m.evalFn != nil {
		return m.evalFn(expr)
	}
	return nil, nil
}
func (m *mockCDPDriver) CurrentURL(context.Context) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.url, nil
}
func (m *mockCDPDriver) BodyText(context.Context) (string, error) { return "", nil }
func (m *mockCDPDriver) Navigate(_ context.Context, url string) error {
	m.mu.Lock()
	m.url = url
	m.mu.Unlock()
	if m.navFn != nil {
		return m.navFn(url)
	}
	return nil
}
func (m *mockCDPDriver) Screenshot(context.Context) (image.Image, []byte, error) {
	return image.NewRGBA(image.Rect(0, 0, 1, 1)), nil, nil
}
func (m *mockCDPDriver) Click(_ context.Context, x, y float64) error {
	if m.clickFn != nil {
		return m.clickFn(x, y)
	}
	return nil
}
func (m *mockCDPDriver) ClickImagePixel(context.Context, int, int) error { return nil }
func (m *mockCDPDriver) FindElement(_ context.Context, selector, containsText string) (browser.ElementRect, error) {
	if m.findFn != nil {
		return m.findFn(selector, containsText)
	}
	return browser.ElementRect{Found: false}, nil
}

func TestRunQuestLoopCreateQuestCircuitBreaker(t *testing.T) {
	mock := &mockCDPDriver{
		url: "https://game.granbluefantasy.jp/#quest/supporter/510031/5",
	}
	r := NewRunner(mock, "", "", log.New(io.Discard, "", 0))

	cfg := DefaultQuestLoopConfig()
	cfg.MaxRuns = 3
	cfg.PollInterval = 15 * time.Millisecond
	cfg.QuestURL = mock.url

	go func() {
		time.Sleep(30 * time.Millisecond)
		params, _ := json.Marshal(map[string]any{
			"response": map[string]any{
				"url":    "https://game.granbluefantasy.jp/quest/create_quest",
				"status": 400,
			},
		})
		mock.emit(browser.CDPEvent{Method: "Network.responseReceived", Params: params})
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	res, err := RunQuestLoop(ctx, r, cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.StopReason != "已达上限" {
		t.Fatalf("expected StopReason=已达上限, got %q", res.StopReason)
	}
}
