package workflow

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"strings"
	"sync"
	"testing"
	"time"

	"gbf-auto-runner/internal/browser"
)

func TestIsMeaningfulBattleWSFrame(t *testing.T) {
	cases := []struct {
		payload string
		want    bool
	}{
		{"2", false},
		{"3", false},
		{"6", false},
		{"", false},
		{"40", false},
		{`42["raid",{"bossUpdate":{"hp":100}}]`, true},
		{`42["raid",{"battleFinish":{}}]`, true},
	}
	for _, tc := range cases {
		params, _ := json.Marshal(map[string]any{
			"response": map[string]any{"payloadData": tc.payload},
		})
		if got := isMeaningfulBattleWSFrame(params); got != tc.want {
			t.Fatalf("isMeaningfulBattleWSFrame(%q) = %v, want %v", tc.payload, got, tc.want)
		}
	}
}

func TestRunAssistLoopBattleConcludedPopup(t *testing.T) {
	var clickedOK bool
	var mu sync.Mutex

	mock := &mockCDPDriver{
		url: "https://game.granbluefantasy.jp/#raid_multi/47718019814",
		findFn: func(selector, _ string) (browser.ElementRect, error) {
			mu.Lock()
			done := clickedOK
			mu.Unlock()
			if !done && selector == "div#pop .pop-rematch-fail.pop-show .btn-usual-ok" {
				return browser.ElementRect{Found: true, Visible: true, Width: 100, Height: 28}, nil
			}
			return browser.ElementRect{Found: false}, nil
		},
	}
	mock.clickFn = func(_, _ float64) error {
		mu.Lock()
		clickedOK = true
		mu.Unlock()
		mock.mu.Lock()
		mock.url = "https://game.granbluefantasy.jp/#result_multi/47718019814"
		mock.mu.Unlock()
		params, _ := json.Marshal(map[string]any{
			"response": map[string]any{
				"url":    "https://game.granbluefantasy.jp/resultmulti/content/index/47718019814",
				"status": 200,
			},
		})
		mock.emit(browser.CDPEvent{Method: "Network.responseReceived", Params: params})
		return nil
	}

	r := NewRunner(mock, "", "", log.New(io.Discard, "", 0))
	cfg := DefaultAssistConfig()
	cfg.TargetCount = 1
	cfg.BattleMode = "finish"

	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()

	res, err := RunAssistLoop(ctx, r, cfg, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Succeeded != 1 || res.Failed != 0 {
		t.Fatalf("expected Succeeded=1 Failed=0 after Battle Concluded popup, got %+v", res)
	}
}

func TestRunAssistLoopPartyWipeDetected(t *testing.T) {
	var navTo string
	var mu sync.Mutex

	mock := &mockCDPDriver{
		url: "https://game.granbluefantasy.jp/#raid_multi/47718052938",
		evalFn: func(expr string) (any, error) {
			// Simulate isPartyWiped returning true (e.g. .prt-tips visible or all party dead).
			if strings.Contains(expr, "div.cnt-raid .prt-tips") {
				return true, nil
			}
			return false, nil
		},
		navFn: func(u string) error {
			mu.Lock()
			navTo = u
			mu.Unlock()
			return nil
		},
	}

	r := NewRunner(mock, "", "", log.New(io.Discard, "", 0))
	cfg := DefaultAssistConfig()
	cfg.TargetCount = 1
	cfg.BattleMode = "finish"

	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()

	res, err := RunAssistLoop(ctx, r, cfg, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Succeeded != 1 || res.Failed != 0 {
		t.Fatalf("expected Succeeded=1 Failed=0 on party wipe, got %+v", res)
	}
	mu.Lock()
	gotNav := navTo
	mu.Unlock()
	if gotNav != "https://game.granbluefantasy.jp/#quest/assist" {
		t.Fatalf("expected navigation back to assist list, got %q", gotNav)
	}
}
