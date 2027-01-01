package browser

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDebugRecorderAutoRotation(t *testing.T) {
	tmp := t.TempDir()
	rec := NewDebugRecorder(tmp)
	rec.rotateInterval = 25 * time.Millisecond

	st1, err := rec.Start()
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	rec.RecordClick(ClickEvent{URL: "https://game.granbluefantasy.jp/#mypage", Selector: ".btn-1"})

	time.Sleep(40 * time.Millisecond)

	rec.RecordClick(ClickEvent{URL: "https://game.granbluefantasy.jp/#quest", Selector: ".btn-2"})
	st2 := rec.Stop()

	if st1.SessionDir == st2.SessionDir {
		t.Fatalf("expected session directory to rotate, both were %s", st1.SessionDir)
	}

	entries, err := os.ReadDir(tmp)
	if err != nil {
		t.Fatalf("ReadDir failed: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 rotated session directories, got %d", len(entries))
	}
}

func TestDebugRecorderScriptAndForensicCapture(t *testing.T) {
	tmp := t.TempDir()
	rec := NewDebugRecorder(tmp)

	st, err := rec.EnsureStarted("启动自发队列（共 1 个任务）")
	if err != nil {
		t.Fatalf("EnsureStarted failed: %v", err)
	}
	if !st.Active {
		t.Fatalf("expected recorder to be active")
	}

	rec.RecordScriptStep(ScriptStepEvent{
		Mode:    "self",
		Task:    "武极",
		Round:   1,
		Target:  3,
		Phase:   "raid",
		URL:     "https://game.granbluefantasy.jp/#raid_multi/12345",
		Message: "[战斗中] 点击 FULL AUTO (.btn-auto)",
	})
	rec.RecordScriptClick(ScriptClickEvent{
		Selector:  "div.cnt-raid > div.btn-auto",
		Tag:       "div",
		ClassName: "btn-auto",
		ClickX:    32.5,
		ClickY:    210.0,
		RectX:     10,
		RectY:     198,
		RectW:     45,
		RectH:     24,
	})

	// Simulate CDP Network.loadingFailed and WebSocket frame events.
	reqParams, _ := json.Marshal(map[string]any{
		"requestId": "req-1",
		"type":      "XHR",
		"request": map[string]any{
			"url":    "https://game.granbluefantasy.jp/rest/multiraid/normal_attack_result.json",
			"method": "POST",
		},
	})
	rec.handleCDPEvent(CDPEvent{Method: "Network.requestWillBeSent", Params: reqParams})

	failParams, _ := json.Marshal(map[string]any{
		"requestId": "req-1",
		"type":      "XHR",
		"errorText": "net::ERR_CONNECTION_RESET",
		"canceled":  false,
	})
	rec.handleCDPEvent(CDPEvent{Method: "Network.loadingFailed", Params: failParams})

	wsParams, _ := json.Marshal(map[string]any{
		"response": map[string]any{
			"payloadData": `42["raid",{"bossUpdate":{"hp":123456}}]`,
		},
	})
	rec.handleCDPEvent(CDPEvent{Method: "Network.webSocketFrameReceived", Params: wsParams})

	rec.CaptureFailureSnapshot(context.Background(), FailureReport{
		Kind:          "round_fail",
		Mode:          "self",
		Task:          "武极",
		Round:         1,
		Target:        3,
		Phase:         "raid",
		Reason:        "战斗网络无响应超时 (120s 无战斗收发包)",
		URL:           "https://game.granbluefantasy.jp/#raid_multi/12345",
		StuckForMs:    120500,
		RaidElapsedMs: 185000,
		BattleIdleMs:  120500,
		NetAcquired:   true,
	})

	finalSt := rec.Stop()
	logBytes, err := os.ReadFile(filepath.Join(finalSt.SessionDir, "timeline.log"))
	if err != nil {
		t.Fatalf("read timeline.log: %v", err)
	}
	logStr := string(logBytes)
	for _, want := range []string{
		"[SCRIPT]",
		"自动开启 Debug 录制",
		"[SCRIPT_CLICK]",
		"[NET_FAIL]",
		"net::ERR_CONNECTION_RESET",
		"[WS_RX]",
		"[SCRIPT_FAIL]",
		"fail_001_raid_multi_12345.json",
	} {
		if !strings.Contains(logStr, want) {
			t.Fatalf("expected timeline.log to contain %q, got:\n%s", want, logStr)
		}
	}

	failJSON := filepath.Join(finalSt.SessionDir, "failures", "fail_001_raid_multi_12345.json")
	if _, err := os.Stat(failJSON); err != nil {
		t.Fatalf("expected failure JSON snapshot at %s: %v", failJSON, err)
	}
}

func TestDebugRecorderPruneOldSessions(t *testing.T) {
	tmp := t.TempDir()
	rec := NewDebugRecorder(tmp)
	rec.maxSessions = 2
	rec.maxFailureKeep = 2
	rec.maxTotalBytes = 0 // test count-based pruning

	// Create 4 normal sessions and 1 failure session with deterministic mod times.
	base := time.Now().Add(-10 * time.Minute)
	names := []string{
		"session_20260101_000001",
		"session_20260101_000002_fail",
		"session_20260101_000003",
		"session_20260101_000004",
		"session_20260101_000005",
	}
	for i, name := range names {
		dir := filepath.Join(tmp, name)
		_ = os.MkdirAll(filepath.Join(dir, "failures"), 0o755)
		_ = os.WriteFile(filepath.Join(dir, "timeline.log"), []byte("log"), 0o644)
		if strings.HasSuffix(name, "_fail") {
			_ = os.WriteFile(filepath.Join(dir, "failures", "fail_001.json"), []byte("{}"), 0o644)
		}
		mt := base.Add(time.Duration(i) * time.Minute)
		_ = os.Chtimes(dir, mt, mt)
	}

	activeDir := filepath.Join(tmp, "session_20260101_000005")
	rec.pruneOldSessions(activeDir)

	// Oldest 2 normal sessions (000001, 000003) should be pruned;
	// failure session (000002_fail), newest normal (000004), and active (000005) should remain.
	for _, gone := range []string{"session_20260101_000001", "session_20260101_000003"} {
		if _, err := os.Stat(filepath.Join(tmp, gone)); !os.IsNotExist(err) {
			t.Fatalf("expected old session %s to be pruned", gone)
		}
	}
	for _, kept := range []string{"session_20260101_000002_fail", "session_20260101_000004", "session_20260101_000005"} {
		if _, err := os.Stat(filepath.Join(tmp, kept)); err != nil {
			t.Fatalf("expected session %s to be kept: %v", kept, err)
		}
	}
}
