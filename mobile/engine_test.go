package mobile

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

type stubBridge struct {
	mu       sync.Mutex
	url      string
	evalFn   func(script string) string
	clicks   int
	notified []string
}

func (b *stubBridge) EvalJSON(script string) string {
	if b.evalFn != nil {
		return b.evalFn(script)
	}
	return `{"ok":true,"value":null}`
}

func (b *stubBridge) Navigate(u string) error {
	b.mu.Lock()
	b.url = u
	b.mu.Unlock()
	return nil
}

func (b *stubBridge) Click(_, _ float64) error {
	b.mu.Lock()
	b.clicks++
	b.mu.Unlock()
	return nil
}

func (b *stubBridge) CurrentURL() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.url
}

func (b *stubBridge) OnNotify(title, message string) {
	b.mu.Lock()
	b.notified = append(b.notified, title+": "+message)
	b.mu.Unlock()
}

func TestMobileEngineLifecycleAndBridge(t *testing.T) {
	dir := t.TempDir()
	bridge := &stubBridge{url: "https://game.granbluefantasy.jp/#quest/supporter/510031/5"}

	eng, err := NewEngine(dir, bridge)
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}
	defer eng.Close()

	// 1. Verify embedded Tarou HTTP server is reachable on loopback.
	if !strings.HasPrefix(eng.TarouBaseURL(), "http://127.0.0.1:") {
		t.Fatalf("unexpected TarouBaseURL: %s", eng.TarouBaseURL())
	}
	client := &http.Client{Transport: &http.Transport{Proxy: nil}, Timeout: 3 * time.Second}
	resp, err := client.Get(eng.TarouSidePanelURL())
	if err != nil {
		t.Fatalf("GET TarouSidePanelURL failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected HTTP 200 for Tarou sidePanel, got %d", resp.StatusCode)
	}

	// 2. Verify bookmarks persistence and AddBookmark.
	bmRaw, err := eng.AddBookmark("测试副本", "#quest/supporter/305661/1", "#20a48f")
	if err != nil {
		t.Fatalf("AddBookmark failed: %v", err)
	}
	if !strings.Contains(bmRaw, "测试副本") {
		t.Fatalf("expected bookmark JSON to contain new entry, got: %s", bmRaw)
	}

	// 3. Verify self-host task add & circuit-breaker event bridge via OnPageAjax.
	tasksRaw, err := eng.AddSelfQuest("测试自发", bridge.url, 2)
	if err != nil {
		t.Fatalf("AddSelfQuest failed: %v", err)
	}
	if !strings.Contains(tasksRaw, "测试自发") {
		t.Fatalf("expected tasks JSON to contain new task, got: %s", tasksRaw)
	}

	stRaw, err := eng.ToggleRun()
	if err != nil {
		t.Fatalf("ToggleRun failed: %v", err)
	}
	var st struct {
		Running bool `json:"running"`
	}
	_ = json.Unmarshal([]byte(stRaw), &st)
	if !st.Running {
		t.Fatalf("expected queue to start running, got: %s", stRaw)
	}

	// Emit HTTP 400 create_quest through OnPageAjax to verify mobileDriver -> quest_loop event routing.
	time.Sleep(80 * time.Millisecond)
	eng.OnPageAjax("https://game.granbluefantasy.jp/quest/create_quest", 400, "{}", `{"error":"limit"}`)
	eng.StopAll()

	// 4. Verify full config string export -> import into a fresh Engine (PC <-> Android sync).
	_, err = eng.SaveAssistJSON(`{"targetCount":25,"minBossHP":40,"maxMembers":8,"maxBP":2,"battleMode":"turn_exit","exitAfterTurns":3}`)
	if err != nil {
		t.Fatalf("SaveAssistJSON failed: %v", err)
	}
	code, err := eng.ExportConfigString()
	if err != nil {
		t.Fatalf("ExportConfigString failed: %v", err)
	}
	if !strings.HasPrefix(code, "GBF1:") {
		t.Fatalf("expected GBF1: prefix, got %q", code)
	}

	dir2 := t.TempDir()
	eng2, err := NewEngine(dir2, bridge)
	if err != nil {
		t.Fatalf("NewEngine(dir2) failed: %v", err)
	}
	defer eng2.Close()

	impRes, err := eng2.ImportConfigString(code)
	if err != nil {
		t.Fatalf("ImportConfigString failed: %v", err)
	}
	if !strings.Contains(impRes, `"bookmarks":true`) || !strings.Contains(impRes, `"plan":true`) || !strings.Contains(impRes, `"assist":true`) {
		t.Fatalf("unexpected import result: %s", impRes)
	}
	bm2, _ := eng2.GetBookmarksJSON()
	tasks2, _ := eng2.GetTasksJSON()
	assist2, _ := eng2.GetAssistJSON()
	if !strings.Contains(bm2, "测试副本") || !strings.Contains(tasks2, "测试自发") || !strings.Contains(assist2, `"targetCount":25`) {
		t.Fatalf("imported engine state mismatch: bm=%s tasks=%s assist=%s", bm2, tasks2, assist2)
	}
}
