package mobile

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gbf-auto-runner/internal/bookmark"
	"gbf-auto-runner/internal/browser"
	"gbf-auto-runner/internal/configsync"
	"gbf-auto-runner/internal/tarou"
	"gbf-auto-runner/internal/workflow"
)

// Engine owns the shared Go core (Tarou local HTTP server, bookmarks, UI settings,
// and self-host/assist workflow PlanManager) for the Android application.
type Engine struct {
	dataDir    string
	bridge     WebViewBridge
	driver     *mobileDriver
	tarou      *tarou.Server
	bookmarks  *bookmark.Store
	uiSettings *browser.UISettingsStore
	planMgr    *workflow.PlanManager
}

// NewEngine initializes all local Go stores, the embedded Tarou HTTP server, and the workflow engine.
// dataDir should be Android's context.filesDir.absolutePath (e.g. /data/user/0/.../files).
func NewEngine(dataDir string, bridge WebViewBridge) (*Engine, error) {
	if strings.TrimSpace(dataDir) == "" {
		return nil, fmt.Errorf("dataDir must not be empty")
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("create dataDir: %w", err)
	}

	tarouSrv, err := tarou.NewServer(filepath.Join(dataDir, "tarou"))
	if err != nil {
		return nil, fmt.Errorf("init tarou server: %w", err)
	}

	bmStore, err := bookmark.NewStore(filepath.Join(dataDir, "bookmarks.json"))
	if err != nil {
		_ = tarouSrv.Close()
		return nil, fmt.Errorf("init bookmark store: %w", err)
	}

	uiStore, err := browser.NewUISettingsStore(filepath.Join(dataDir, "ui_settings.json"))
	if err != nil {
		_ = tarouSrv.Close()
		return nil, fmt.Errorf("init ui settings store: %w", err)
	}

	driver := newMobileDriver(bridge)
	runner := workflow.NewRunner(
		driver,
		filepath.Join(dataDir, "templates"),
		filepath.Join(dataDir, "captures"),
		log.New(io.Discard, "", 0),
	)

	planMgr, err := workflow.NewPlanManager(runner, filepath.Join(dataDir, "plan.json"))
	if err != nil {
		_ = tarouSrv.Close()
		return nil, fmt.Errorf("init plan manager: %w", err)
	}

	planMgr.SetOnComplete(func(title, msg string) {
		if bridge != nil {
			bridge.OnNotify(title, msg)
		}
	})

	return &Engine{
		dataDir:    dataDir,
		bridge:     bridge,
		driver:     driver,
		tarou:      tarouSrv,
		bookmarks:  bmStore,
		uiSettings: uiStore,
		planMgr:    planMgr,
	}, nil
}

// Close stops any active workflow and shuts down the embedded Tarou HTTP server.
func (e *Engine) Close() error {
	if e == nil {
		return nil
	}
	if e.planMgr != nil {
		e.planMgr.Stop()
	}
	if e.tarou != nil {
		return e.tarou.Close()
	}
	return nil
}

// --- Tarou Local Server Endpoints ---

func (e *Engine) TarouBaseURL() string {
	if e == nil || e.tarou == nil {
		return ""
	}
	return e.tarou.BaseURL()
}

func (e *Engine) TarouSidePanelURL() string {
	if e == nil || e.tarou == nil {
		return ""
	}
	return e.tarou.SidePanelURL()
}

func (e *Engine) TarouBackgroundURL() string {
	if e == nil || e.tarou == nil {
		return ""
	}
	return e.tarou.BackgroundURL()
}

// --- Network & WebSocket Ingestion (from Android WebView JS Interceptor) ---

// OnPageAjax feeds an intercepted GBF Ajax response into both the local Tarou stats parser
// and the active workflow state machine (create_quest 4xx, assist_list, result settlement, heartbeat).
func (e *Engine) OnPageAjax(url string, status int, requestData string, responseBody string) {
	if e == nil || strings.TrimSpace(url) == "" {
		return
	}
	if e.driver != nil {
		e.driver.emitAjax(url, status, responseBody)
	}
	if e.tarou != nil && status >= 200 && status < 300 && strings.TrimSpace(responseBody) != "" {
		var parsedRes any
		if json.Unmarshal([]byte(responseBody), &parsedRes) == nil {
			payload := map[string]any{
				"url":          url,
				"requestData":  requestData,
				"responseData": parsedRes,
			}
			if raw, err := json.Marshal(payload); err == nil {
				e.tarou.PushAjax(string(raw))
			}
		}
	}
}

// OnPageWSFrame feeds an intercepted GBF raid Socket.IO frame into Tarou and the workflow heartbeat.
func (e *Engine) OnPageWSFrame(direction string, payloadData string) {
	if e == nil || payloadData == "" {
		return
	}
	if e.driver != nil {
		e.driver.emitWSFrame(direction, payloadData)
	}
	if e.tarou != nil && (direction == "" || direction == "rx" || direction == "received") && strings.HasPrefix(payloadData, "42") {
		e.tarou.PushWebSocketFrame(payloadData)
	}
}

// --- Self-Host & Assist Workflows ---

func (e *Engine) GetTasksJSON() (string, error) {
	return e.planMgr.GetTasksJSON()
}

func (e *Engine) SaveTasksJSON(raw string) (string, error) {
	return e.planMgr.SaveTasksJSON(raw)
}

// AddSelfQuest appends a new self-host task (typically captured from the current supporter URL).
func (e *Engine) AddSelfQuest(name string, questURL string, count int) (string, error) {
	raw, err := e.planMgr.GetTasksJSON()
	if err != nil {
		return "", err
	}
	var doc workflow.PlanDocument
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return "", err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = "自发任务"
	}
	if count < 1 {
		count = 1
	}
	doc.Tasks = append(doc.Tasks, workflow.TaskConfig{
		ID:       fmt.Sprintf("task_%d", time.Now().UnixMilli()),
		Name:     name,
		QuestURL: strings.TrimSpace(questURL),
		Enabled:  true,
		Count:    count,
	})
	updated, err := json.Marshal(doc)
	if err != nil {
		return "", err
	}
	return e.planMgr.SaveTasksJSON(string(updated))
}

func (e *Engine) GetAssistJSON() (string, error) {
	return e.planMgr.GetAssistJSON()
}

func (e *Engine) SaveAssistJSON(raw string) (string, error) {
	return e.planMgr.SaveAssistJSON(raw)
}

func (e *Engine) ToggleRun() (string, error) {
	return e.planMgr.ToggleRun()
}

func (e *Engine) ToggleAssist() (string, error) {
	return e.planMgr.ToggleAssist()
}

func (e *Engine) StopAll() {
	if e != nil && e.planMgr != nil {
		e.planMgr.Stop()
	}
}

func (e *Engine) StatusJSON() (string, error) {
	return e.planMgr.StatusJSON()
}

// --- Bookmarks ---

func (e *Engine) GetBookmarksJSON() (string, error) {
	snap := e.bookmarks.Snapshot()
	raw, err := json.Marshal(snap)
	return string(raw), err
}

func (e *Engine) SaveBookmarksJSON(raw string) (string, error) {
	if err := e.bookmarks.SaveJSON(raw); err != nil {
		return "", err
	}
	return e.GetBookmarksJSON()
}

func (e *Engine) AddBookmark(name string, targetURL string, bgColor string) (string, error) {
	snap := e.bookmarks.Snapshot()
	maxIdx := 1
	for _, it := range snap.Data {
		if it.Parent == 0 && it.Index >= maxIdx {
			maxIdx = it.Index + 1
		}
	}
	if strings.TrimSpace(bgColor) == "" {
		bgColor = "#297fc8"
	}
	snap.Data = append(snap.Data, bookmark.Item{
		Name:       strings.TrimSpace(name),
		URL:        strings.TrimSpace(targetURL),
		Background: bgColor,
		Index:      maxIdx,
		Parent:     0,
	})
	if err := e.bookmarks.Save(snap); err != nil {
		return "", err
	}
	return e.GetBookmarksJSON()
}

// --- UI Settings ---

func (e *Engine) GetUISettingsJSON() (string, error) {
	raw, err := json.Marshal(e.uiSettings.Get())
	return string(raw), err
}

func (e *Engine) SaveUISettingsJSON(raw string) (string, error) {
	saved, err := e.uiSettings.SaveJSON(raw)
	if err != nil {
		return "", err
	}
	out, err := json.Marshal(saved)
	return string(out), err
}

// --- Cross-Device Config Export / Import (PC <-> Android) ---

// ExportConfigString exports bookmarks, self-host plan, assist config, and UI settings
// into a compact single-line "GBF1:..." string compatible with the Windows desktop client.
func (e *Engine) ExportConfigString() (string, error) {
	var b configsync.Bundle
	if e.bookmarks != nil {
		if raw, err := json.Marshal(e.bookmarks.Snapshot()); err == nil {
			b.Bookmarks = raw
		}
	}
	if e.planMgr != nil {
		if raw, err := e.planMgr.GetTasksJSON(); err == nil && len(bytes.TrimSpace([]byte(raw))) > 0 {
			b.Plan = json.RawMessage(raw)
		}
		if raw, err := e.planMgr.GetAssistJSON(); err == nil && len(bytes.TrimSpace([]byte(raw))) > 0 {
			b.Assist = json.RawMessage(raw)
		}
	}
	if e.uiSettings != nil {
		if raw, err := json.Marshal(e.uiSettings.Get()); err == nil {
			b.UISettings = raw
		}
	}
	return configsync.Encode(b)
}

// ImportConfigString imports a "GBF1:..." (or JSON) config bundle produced by PC or Android
// and returns a JSON summary of which sections were updated.
func (e *Engine) ImportConfigString(code string) (string, error) {
	b, err := configsync.Decode(code)
	if err != nil {
		return "", err
	}
	var res configsync.ImportResult
	if e.bookmarks != nil && len(bytes.TrimSpace(b.Bookmarks)) > 0 {
		if err := e.bookmarks.SaveJSON(string(b.Bookmarks)); err != nil {
			return "", fmt.Errorf("导入书签失败: %w", err)
		}
		res.Bookmarks = true
	}
	if e.planMgr != nil && len(bytes.TrimSpace(b.Plan)) > 0 {
		if _, err := e.planMgr.SaveTasksJSON(string(b.Plan)); err != nil {
			return "", fmt.Errorf("导入自发规划失败: %w", err)
		}
		res.Plan = true
	}
	if e.planMgr != nil && len(bytes.TrimSpace(b.Assist)) > 0 {
		if _, err := e.planMgr.SaveAssistJSON(string(b.Assist)); err != nil {
			return "", fmt.Errorf("导入救援配置失败: %w", err)
		}
		res.Assist = true
	}
	if e.uiSettings != nil && len(bytes.TrimSpace(b.UISettings)) > 0 {
		if _, err := e.uiSettings.SaveJSON(string(b.UISettings)); err != nil {
			return "", fmt.Errorf("导入界面设置失败: %w", err)
		}
		res.UISettings = true
	}
	out, err := json.Marshal(res)
	return string(out), err
}
