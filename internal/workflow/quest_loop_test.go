package workflow

import (
	"context"
	"encoding/json"
	"image"
	"io"
	"log"
	"strings"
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

func TestRunQuestLoopWipeTimeoutMeasuredFromWipeTime(t *testing.T) {
	var mu sync.Mutex
	wiped := false

	mock := &mockCDPDriver{
		url: "https://game.granbluefantasy.jp/#raid_multi/99999",
		findFn: func(selector, _ string) (browser.ElementRect, error) {
			mu.Lock()
			isWiped := wiped
			mu.Unlock()
			if isWiped && selector == ".btn-revival" {
				return browser.ElementRect{Found: true, Visible: true, Width: 80, Height: 30}, nil
			}
			return browser.ElementRect{Found: false}, nil
		},
	}
	r := NewRunner(mock, "", "", log.New(io.Discard, "", 0))

	cfg := DefaultQuestLoopConfig()
	cfg.TaskName = "武极"
	cfg.MaxRuns = 1
	cfg.PollInterval = 15 * time.Millisecond
	cfg.WipeWaitTimeout = 180 * time.Millisecond
	cfg.RaidIdleTimeout = 5 * time.Second

	go func() {
		// Fight longer than WipeWaitTimeout BEFORE wiping (simulates 22m fight before wipe).
		time.Sleep(240 * time.Millisecond)
		mu.Lock()
		wiped = true
		mu.Unlock()

		// Boss dies 60ms after wipe (well within WipeWaitTimeout from wipe time).
		time.Sleep(60 * time.Millisecond)
		mock.mu.Lock()
		mock.url = "https://game.granbluefantasy.jp/#result_multi/99999"
		mock.mu.Unlock()
		params, _ := json.Marshal(map[string]any{
			"response": map[string]any{
				"url":    "https://game.granbluefantasy.jp/resultmulti/content/index/99999",
				"status": 200,
			},
		})
		mock.emit(browser.CDPEvent{Method: "Network.responseReceived", Params: params})
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	res, err := RunQuestLoop(ctx, r, cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Succeeded != 1 || res.Failed != 0 {
		t.Fatalf("expected 1 success / 0 failure when boss dies shortly after late wipe, got %+v", res)
	}
}

func TestRunQuestLoopRequireFreshNavLeavesStaleRaid(t *testing.T) {
	targetURL := "https://game.granbluefantasy.jp/#quest/supporter/305671/1"
	var navCalls []string
	var navMu sync.Mutex

	mock := &mockCDPDriver{
		url: "https://game.granbluefantasy.jp/#raid_multi/old_wuji",
		navFn: func(u string) error {
			navMu.Lock()
			navCalls = append(navCalls, u)
			navMu.Unlock()
			return nil
		},
	}
	r := NewRunner(mock, "", "", log.New(io.Discard, "", 0))

	cfg := DefaultQuestLoopConfig()
	cfg.TaskName = "魔星"
	cfg.QuestURL = targetURL
	cfg.MaxRuns = 1
	cfg.RequireFreshNav = true
	cfg.PollInterval = 15 * time.Millisecond

	ctx, cancel := context.WithTimeout(context.Background(), 2600*time.Millisecond)
	defer cancel()

	go func() {
		time.Sleep(2400 * time.Millisecond)
		cancel()
	}()

	_, _ = RunQuestLoop(ctx, r, cfg)

	navMu.Lock()
	defer navMu.Unlock()
	if len(navCalls) == 0 || navCalls[0] != targetURL {
		t.Fatalf("expected first navigation to %s to leave stale raid, got %v", targetURL, navCalls)
	}
}

func TestRunQuestLoopCircuitBreakerDismissesForcePopupForNextTask(t *testing.T) {
	var mu sync.Mutex
	forcePopupVisible := true
	dismissClicks := 0

	mock := &mockCDPDriver{
		url: "https://game.granbluefantasy.jp/#quest/supporter/305711/1/0/41",
		evalFn: func(expr string) (any, error) {
			if strings.Contains(expr, "common-pop-error.pop-show") {
				mu.Lock()
				vis := forcePopupVisible
				mu.Unlock()
				if vis {
					return "error", nil
				}
				return "", nil
			}
			return nil, nil
		},
		findFn: func(selector, _ string) (browser.ElementRect, error) {
			mu.Lock()
			vis := forcePopupVisible
			mu.Unlock()
			if vis && selector == "div#pop-force .btn-usual-ok" {
				return browser.ElementRect{Found: true, Visible: true, Width: 106, Height: 27}, nil
			}
			return browser.ElementRect{Found: false}, nil
		},
		clickFn: func(_, _ float64) error {
			mu.Lock()
			dismissClicks++
			forcePopupVisible = false
			mu.Unlock()
			return nil
		},
	}
	r := NewRunner(mock, "", "", log.New(io.Discard, "", 0))

	cfg := DefaultQuestLoopConfig()
	cfg.TaskName = "火禁祸"
	cfg.QuestURL = mock.url
	cfg.MaxRuns = 4
	cfg.PollInterval = 15 * time.Millisecond

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	res, err := RunQuestLoop(ctx, r, cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.StopReason != "已达上限" {
		t.Fatalf("expected StopReason=已达上限, got %q", res.StopReason)
	}
	mu.Lock()
	defer mu.Unlock()
	if dismissClicks == 0 || forcePopupVisible {
		t.Fatalf("expected circuit breaker to dismiss #pop-force before returning, dismissClicks=%d visible=%v", dismissClicks, forcePopupVisible)
	}
}

func TestRunQuestLoopNetworkErrorInRaidRecoversWithoutCircuitBreaker(t *testing.T) {
	var mu sync.Mutex
	netErrPopupVisible := false
	okClicks := 0

	mock := &mockCDPDriver{
		url: "https://game.granbluefantasy.jp/#raid_multi/47723346843",
		evalFn: func(expr string) (any, error) {
			if strings.Contains(expr, "common-pop-error.pop-show") {
				mu.Lock()
				vis := netErrPopupVisible
				mu.Unlock()
				if vis {
					return "network", nil
				}
				return "", nil
			}
			return nil, nil
		},
		findFn: func(selector, _ string) (browser.ElementRect, error) {
			mu.Lock()
			vis := netErrPopupVisible
			mu.Unlock()
			if vis && selector == "div#pop-force .btn-usual-ok" {
				return browser.ElementRect{Found: true, Visible: true, Width: 106, Height: 27}, nil
			}
			return browser.ElementRect{Found: false}, nil
		},
	}
	mock.clickFn = func(_, _ float64) error {
		mu.Lock()
		okClicks++
		netErrPopupVisible = false
		mu.Unlock()
		// After reloading from network error, battle finishes normally.
		go func() {
			time.Sleep(150 * time.Millisecond)
			mock.mu.Lock()
			mock.url = "https://game.granbluefantasy.jp/#result_multi/47723346843"
			mock.mu.Unlock()
			params, _ := json.Marshal(map[string]any{
				"response": map[string]any{
					"url":    "https://game.granbluefantasy.jp/resultmulti/content/index/47723346843",
					"status": 200,
				},
			})
			mock.emit(browser.CDPEvent{Method: "Network.responseReceived", Params: params})
		}()
		return nil
	}

	// Simulate entering raid cleanly first, then popping up F-001 network disconnect mid-battle.
	go func() {
		time.Sleep(60 * time.Millisecond)
		mu.Lock()
		netErrPopupVisible = true
		mu.Unlock()
	}()

	r := NewRunner(mock, "", "", log.New(io.Discard, "", 0))
	cfg := DefaultQuestLoopConfig()
	cfg.TaskName = "极巴"
	cfg.MaxRuns = 1
	cfg.PollInterval = 15 * time.Millisecond

	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()

	res, err := RunQuestLoop(ctx, r, cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.StopReason != "" || res.Succeeded != 1 || res.Failed != 0 {
		t.Fatalf("expected clean recovery without circuit breaker, got %+v", res)
	}
	mu.Lock()
	defer mu.Unlock()
	if okClicks == 0 {
		t.Fatalf("expected network error OK button to be clicked")
	}
}
