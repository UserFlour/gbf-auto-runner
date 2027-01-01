package browser

import (
	_ "embed"
	"encoding/json"
	"fmt"
)

//go:embed assets/toolbar.js
var gbfInitJS string
// installDebugToolbar binds Go handlers for the right tool sidebar, UI settings,
// plan controller, and debug recorder, and injects the native-style【工具】button.
func (h *Host) installDebugToolbar() error {
	if h.recorder == nil {
		h.recorder = NewDebugRecorder(h.cfg.LogDir)
	}

	if err := h.wv.Bind("__gbfDrawerState", func() (bool, error) {
		return h.IsDrawerOpen(), nil
	}); err != nil {
		return fmt.Errorf("bind __gbfDrawerState: %w", err)
	}

	if err := h.wv.Bind("__gbfSubViewState", func() (bool, error) {
		return h.IsSubViewActive(), nil
	}); err != nil {
		return fmt.Errorf("bind __gbfSubViewState: %w", err)
	}

	if err := h.wv.Bind("__gbfDrawerSet", func(open bool, panelCSSWidth float64, dpr float64, isSubView bool) (bool, error) {
		return h.SetDrawerOpen(open, panelCSSWidth, dpr, isSubView), nil
	}); err != nil {
		return fmt.Errorf("bind __gbfDrawerSet: %w", err)
	}

	if err := h.wv.Bind("__gbfDrawerResize", func(panelCSSWidth float64, dpr float64) error {
		h.UpdateDrawerWidth(panelCSSWidth, dpr)
		return nil
	}); err != nil {
		return fmt.Errorf("bind __gbfDrawerResize: %w", err)
	}

	if err := h.wv.Bind("__gbfSubViewAction", func(action string, targetURL string) error {
		h.SubViewAction(action, targetURL)
		return nil
	}); err != nil {
		return fmt.Errorf("bind __gbfSubViewAction: %w", err)
	}

	if err := h.wv.Bind("__gbfSubViewVisuals", func(zoom float64, brightness float64) error {
		h.SyncSubViewVisuals(zoom, brightness)
		return nil
	}); err != nil {
		return fmt.Errorf("bind __gbfSubViewVisuals: %w", err)
	}

	if err := h.wv.Bind("__gbfUISettingsLoad", func() (string, error) {
		if h.uiSettings == nil {
			raw, _ := json.Marshal(DefaultUISettings())
			return string(raw), nil
		}
		raw, err := json.Marshal(h.uiSettings.Get())
		return string(raw), err
	}); err != nil {
		return fmt.Errorf("bind __gbfUISettingsLoad: %w", err)
	}

	if err := h.wv.Bind("__gbfUISettingsSave", func(payloadJSON string) (string, error) {
		if h.uiSettings == nil {
			return payloadJSON, nil
		}
		saved, err := h.uiSettings.SaveJSON(payloadJSON)
		if err != nil {
			return "", err
		}
		h.SyncSubViewVisuals(saved.Zoom, saved.Brightness)
		raw, err := json.Marshal(saved)
		return string(raw), err
	}); err != nil {
		return fmt.Errorf("bind __gbfUISettingsSave: %w", err)
	}

	if err := h.wv.Bind("__gbfNotifyTest", func() error {
		h.TestNotification()
		return nil
	}); err != nil {
		return fmt.Errorf("bind __gbfNotifyTest: %w", err)
	}

	if err := h.wv.Bind("__gbfPlanGet", func() (string, error) {
		if h.planCtrl == nil {
			return "[]", nil
		}
		return h.planCtrl.GetTasksJSON()
	}); err != nil {
		return fmt.Errorf("bind __gbfPlanGet: %w", err)
	}

	if err := h.wv.Bind("__gbfPlanSave", func(raw string) (string, error) {
		if h.planCtrl == nil {
			return "[]", nil
		}
		return h.planCtrl.SaveTasksJSON(raw)
	}); err != nil {
		return fmt.Errorf("bind __gbfPlanSave: %w", err)
	}

	if err := h.wv.Bind("__gbfPlanToggle", func() (string, error) {
		if h.planCtrl == nil {
			return `{"running":false,"state":"未初始化"}`, nil
		}
		return h.planCtrl.ToggleRun()
	}); err != nil {
		return fmt.Errorf("bind __gbfPlanToggle: %w", err)
	}

	if err := h.wv.Bind("__gbfAssistGet", func() (string, error) {
		if h.planCtrl == nil {
			return "{}", nil
		}
		return h.planCtrl.GetAssistJSON()
	}); err != nil {
		return fmt.Errorf("bind __gbfAssistGet: %w", err)
	}

	if err := h.wv.Bind("__gbfAssistSave", func(raw string) (string, error) {
		if h.planCtrl == nil {
			return "{}", nil
		}
		return h.planCtrl.SaveAssistJSON(raw)
	}); err != nil {
		return fmt.Errorf("bind __gbfAssistSave: %w", err)
	}

	if err := h.wv.Bind("__gbfAssistToggle", func() (string, error) {
		if h.planCtrl == nil {
			return `{"running":false,"state":"未初始化"}`, nil
		}
		return h.planCtrl.ToggleAssist()
	}); err != nil {
		return fmt.Errorf("bind __gbfAssistToggle: %w", err)
	}

	if err := h.wv.Bind("__gbfPlanStatus", func() (string, error) {
		if h.planCtrl == nil {
			return `{"running":false,"state":"空闲"}`, nil
		}
		return h.planCtrl.StatusJSON()
	}); err != nil {
		return fmt.Errorf("bind __gbfPlanStatus: %w", err)
	}

	if err := h.wv.Bind("__gbfDebugStatus", func() (string, error) {
		raw, err := json.Marshal(h.recorder.Status())
		return string(raw), err
	}); err != nil {
		return fmt.Errorf("bind __gbfDebugStatus: %w", err)
	}

	if err := h.wv.Bind("__gbfDebugToggle", func() (string, error) {
		st, err := h.recorder.Toggle()
		if err != nil {
			return "", err
		}
		raw, err := json.Marshal(st)
		return string(raw), err
	}); err != nil {
		return fmt.Errorf("bind __gbfDebugToggle: %w", err)
	}

	if err := h.wv.Bind("__gbfDebugPage", func(payloadJSON string) error {
		var ev PageEvent
		if err := json.Unmarshal([]byte(payloadJSON), &ev); err != nil {
			return err
		}
		h.recorder.RecordPage(ev)
		return nil
	}); err != nil {
		return fmt.Errorf("bind __gbfDebugPage: %w", err)
	}

	if err := h.wv.Bind("__gbfDebugClick", func(payloadJSON string) error {
		var ev ClickEvent
		if err := json.Unmarshal([]byte(payloadJSON), &ev); err != nil {
			return err
		}
		h.recorder.RecordClick(ev)
		return nil
	}); err != nil {
		return fmt.Errorf("bind __gbfDebugClick: %w", err)
	}

	if err := h.wv.Bind("__gbfTarouInfo", func() (string, error) {
		if h.tarou == nil {
			return "{}", nil
		}
		raw, err := json.Marshal(map[string]string{
			"baseUrl":      h.tarou.BaseURL(),
			"sidePanelUrl": h.tarou.SidePanelURL(),
			"bgUrl":        h.tarou.BackgroundURL(),
		})
		return string(raw), err
	}); err != nil {
		return fmt.Errorf("bind __gbfTarouInfo: %w", err)
	}

	if err := h.wv.Bind("__gbfTarouAjax", func(payloadJSON string) error {
		if h.tarou != nil {
			h.tarou.PushAjax(payloadJSON)
		}
		return nil
	}); err != nil {
		return fmt.Errorf("bind __gbfTarouAjax: %w", err)
	}

	h.wv.Init(gbfInitJS)
	return nil
}
