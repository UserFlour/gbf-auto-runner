package workflow

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gbf-auto-runner/internal/browser"
	"gbf-auto-runner/internal/fileutil"
)

// FolderConfig defines a collapsible directory group in the【脚本规划】page.
type FolderConfig struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Collapsed bool   `json:"collapsed"`
}

// TaskConfig defines a configurable automation script shown in the【脚本规划】page.
type TaskConfig struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	QuestURL    string `json:"questUrl"`
	Enabled     bool   `json:"enabled"`
	Count       int    `json:"count"`
	FolderID    string `json:"folderId,omitempty"`
}

// PlanDocument is the persisted JSON structure for folders and tasks.
type PlanDocument struct {
	Folders []FolderConfig `json:"folders"`
	Tasks   []TaskConfig   `json:"tasks"`
}

// TaskSummary records the success/failure tally for a single task in a run.
type TaskSummary struct {
	Name      string `json:"name"`
	Target    int    `json:"target"`
	Succeeded int    `json:"succeeded"`
	Failed    int    `json:"failed"`
	Status    string `json:"status"` // 等待中 / 运行中 / 全部成功 / 已达上限 / 失败 N 次 / 全部失败 / 已停止 / 已暂停
}

// LiveStatus represents the real-time execution progress and final summary shown in【当前进程】.
type LiveStatus struct {
	Running       bool          `json:"running"`
	Mode          string        `json:"mode"` // "" | "self" | "assist"
	State         string        `json:"state"`
	OverallResult string        `json:"overallResult"`
	CurrentTask   string        `json:"currentTask"`
	CurrentStep   string        `json:"currentStep"`
	Completed     int           `json:"completed"`
	Succeeded     int           `json:"succeeded"`
	Failed        int           `json:"failed"`
	Target        int           `json:"target"`
	QueueIndex    int           `json:"queueIndex"`
	QueueTotal    int           `json:"queueTotal"`
	Summaries     []TaskSummary `json:"summaries"`
	Logs          []string      `json:"logs"`
}

// DefaultTasks returns the built-in script catalog.
func DefaultTasks() []TaskConfig {
	return []TaskConfig{
		{
			ID:          "angel_halo",
			Name:        "星本疾走",
			Description: "自动周回 Angel Halo (#quest/supporter/510031/5)",
			QuestURL:    "https://game.granbluefantasy.jp/#quest/supporter/510031/5",
			Enabled:     true,
			Count:       3,
		},
	}
}

// PlanManager manages persisted folders/tasks, assist config, and executes checked tasks sequentially.
type PlanManager struct {
	runner     *Runner
	planPath   string
	assistPath string

	mu     sync.Mutex
	doc    PlanDocument
	assist AssistConfig
	status     LiveStatus
	cancel     context.CancelFunc
	onComplete func(title, message string)
}

// SetOnComplete registers a callback invoked when a self-host or assist run completes or pauses on safety alert.
func (m *PlanManager) SetOnComplete(fn func(title, message string)) {
	m.mu.Lock()
	m.onComplete = fn
	m.mu.Unlock()
}

func (m *PlanManager) fireOnComplete(title, message string) {
	m.mu.Lock()
	fn := m.onComplete
	m.mu.Unlock()
	if fn != nil {
		go fn(title, message)
	}
}

// NewPlanManager initializes a PlanManager backed by planPath (e.g. data/plan.json).
// Backward-compatible with legacy []TaskConfig JSON files.
func NewPlanManager(runner *Runner, planPath string) (*PlanManager, error) {
	absPath, err := filepath.Abs(planPath)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(absPath), 0o755); err != nil {
		return nil, err
	}
	assistPath := filepath.Join(filepath.Dir(absPath), "assist_plan.json")

	m := &PlanManager{
		runner:     runner,
		planPath:   absPath,
		assistPath: assistPath,
		doc: PlanDocument{
			Folders: []FolderConfig{},
			Tasks:   DefaultTasks(),
		},
		assist: DefaultAssistConfig(),
		status: LiveStatus{
			State:       "空闲",
			CurrentStep: "等待启动脚本",
			Summaries:   []TaskSummary{},
			Logs:        []string{},
		},
	}

	if raw, err := os.ReadFile(absPath); err == nil {
		if parsed, err := parsePlanJSON(raw); err == nil {
			m.doc = normalizePlanDoc(parsed)
		}
	} else if errors.Is(err, os.ErrNotExist) {
		_ = m.persistLocked()
	}

	if raw, err := os.ReadFile(assistPath); err == nil {
		var loaded AssistConfig
		if err := json.Unmarshal(raw, &loaded); err == nil {
			m.assist = normalizeAssistConfig(loaded)
		}
	} else if errors.Is(err, os.ErrNotExist) {
		_ = m.persistAssistLocked()
	}

	return m, nil
}

// GetAssistJSON implements browser.PlanController.
func (m *PlanManager) GetAssistJSON() (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	raw, err := json.Marshal(m.assist)
	return string(raw), err
}

// SaveAssistJSON implements browser.PlanController.
func (m *PlanManager) SaveAssistJSON(raw string) (string, error) {
	var in AssistConfig
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.assist = normalizeAssistConfig(in)
	if err := m.persistAssistLocked(); err != nil {
		return "", err
	}
	out, err := json.Marshal(m.assist)
	return string(out), err
}

func (m *PlanManager) persistAssistLocked() error {
	raw, err := json.MarshalIndent(m.assist, "", "  ")
	if err != nil {
		return err
	}
	return fileutil.WriteFileAtomic(m.assistPath, raw, 0o644)
}

// GetTasksJSON implements browser.PlanController (returns PlanDocument JSON).
func (m *PlanManager) GetTasksJSON() (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	raw, err := json.Marshal(m.doc)
	return string(raw), err
}

// SaveTasksJSON implements browser.PlanController (accepts PlanDocument or legacy []TaskConfig JSON).
func (m *PlanManager) SaveTasksJSON(raw string) (string, error) {
	parsed, err := parsePlanJSON([]byte(raw))
	if err != nil {
		return "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.doc = normalizePlanDoc(parsed)
	if err := m.persistLocked(); err != nil {
		return "", err
	}
	out, err := json.Marshal(m.doc)
	return string(out), err
}

// StatusJSON implements browser.PlanController.
func (m *PlanManager) StatusJSON() (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	raw, err := json.Marshal(m.status)
	return string(raw), err
}

// ToggleRun starts the self-host script queue if idle, or stops it if currently running.
func (m *PlanManager) ToggleRun() (string, error) {
	m.mu.Lock()
	if m.status.Running {
		if m.cancel != nil {
			m.cancel()
			m.cancel = nil
		}
		m.status.Running = false
		m.status.Mode = ""
		m.status.State = "已停止"
		m.status.CurrentStep = "用户手动停止"
		m.status.OverallResult = buildOverallResult("已停止", m.status.Summaries)
		m.appendLogLocked("用户手动停止脚本")
		raw, err := json.Marshal(m.status)
		m.mu.Unlock()
		if m.runner != nil {
			m.runner.LogStep(browser.ScriptStepEvent{
				Mode:    "self",
				Phase:   "queue",
				Message: "用户手动停止自发脚本",
			})
		}
		return string(raw), err
	}

	queue := buildVisualQueue(m.doc)
	if len(queue) == 0 {
		m.status.State = "空闲"
		m.status.CurrentStep = "请先在【自发规划】中勾选至少一个任务"
		m.appendLogLocked("启动失败：未勾选任何任务或次数为 0")
		raw, err := json.Marshal(m.status)
		m.mu.Unlock()
		return string(raw), err
	}

	summaries := make([]TaskSummary, len(queue))
	for i, t := range queue {
		summaries[i] = TaskSummary{
			Name:   t.Name,
			Target: t.Count,
			Status: "等待中",
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.status = LiveStatus{
		Running:       true,
		Mode:          "self",
		State:         "运行中",
		OverallResult: "",
		CurrentTask:   queue[0].Name,
		CurrentStep:   "正在启动自发队列...",
		Completed:     0,
		Succeeded:     0,
		Failed:        0,
		Target:        queue[0].Count,
		QueueIndex:    1,
		QueueTotal:    len(queue),
		Summaries:     summaries,
		Logs:          []string{},
	}
	m.appendLogLocked(fmt.Sprintf("开始执行自发队列（共 %d 个任务）", len(queue)))
	raw, err := json.Marshal(m.status)
	m.mu.Unlock()

	if m.runner != nil {
		m.runner.EnsureDebugStarted(fmt.Sprintf("启动自发队列（共 %d 个任务）", len(queue)))
	}
	go m.executeQueue(ctx, queue)
	return string(raw), err
}

// ToggleAssist starts the rescue/assist loop if idle, or stops it if currently running.
func (m *PlanManager) ToggleAssist() (string, error) {
	m.mu.Lock()
	if m.status.Running {
		if m.cancel != nil {
			m.cancel()
			m.cancel = nil
		}
		m.status.Running = false
		m.status.Mode = ""
		m.status.State = "已停止"
		m.status.CurrentStep = "用户手动停止"
		m.status.OverallResult = buildOverallResult("已停止", m.status.Summaries)
		m.appendLogLocked("用户手动停止救援")
		raw, err := json.Marshal(m.status)
		m.mu.Unlock()
		if m.runner != nil {
			m.runner.LogStep(browser.ScriptStepEvent{
				Mode:    "assist",
				Phase:   "queue",
				Message: "用户手动停止救援脚本",
			})
		}
		return string(raw), err
	}

	cfg := m.assist
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.status = LiveStatus{
		Running:       true,
		Mode:          "assist",
		State:         "运行中",
		OverallResult: "",
		CurrentTask:   "自动救援",
		CurrentStep:   "正在启动救援模式...",
		Completed:     0,
		Succeeded:     0,
		Failed:        0,
		Target:        cfg.TargetCount,
		QueueIndex:    1,
		QueueTotal:    1,
		Summaries: []TaskSummary{
			{Name: "自动救援", Target: cfg.TargetCount, Status: "运行中"},
		},
		Logs: []string{},
	}
	m.appendLogLocked(fmt.Sprintf("开始自动救援（目标 %d 次，战斗模式=%s）", cfg.TargetCount, cfg.BattleMode))
	raw, err := json.Marshal(m.status)
	m.mu.Unlock()

	if m.runner != nil {
		m.runner.EnsureDebugStarted(fmt.Sprintf("启动自动救援（目标 %d 次，战斗模式=%s）", cfg.TargetCount, cfg.BattleMode))
	}
	go m.executeAssist(ctx, cfg)
	return string(raw), err
}

func (m *PlanManager) executeAssist(ctx context.Context, cfg AssistConfig) {
	res, err := RunAssistLoop(ctx, m.runner, cfg, func(succeeded, failed, target int, step string) {
		m.mu.Lock()
		m.status.Succeeded = succeeded
		m.status.Failed = failed
		m.status.Completed = succeeded + failed
		m.status.Target = target
		m.status.CurrentStep = step
		if len(m.status.Summaries) > 0 {
			m.status.Summaries[0].Succeeded = succeeded
			m.status.Summaries[0].Failed = failed
		}
		m.appendLogLocked(fmt.Sprintf("[救援 成功%d/失败%d/共%d] %s", succeeded, failed, target, step))
		m.mu.Unlock()
	})

	m.mu.Lock()
	m.status.Running = false
	m.status.Mode = ""
	m.cancel = nil
	if len(m.status.Summaries) > 0 {
		m.status.Summaries[0].Succeeded = res.Succeeded
		m.status.Summaries[0].Failed = res.Failed
	}
	if err != nil {
		if errors.Is(err, context.Canceled) {
			m.status.State = "已停止"
			m.status.CurrentStep = "救援已停止"
			if len(m.status.Summaries) > 0 {
				m.status.Summaries[0].Status = "已停止"
			}
			m.status.OverallResult = buildOverallResult(m.status.State, m.status.Summaries)
			m.mu.Unlock()
			return
		}
		m.status.State = "已暂停"
		m.status.CurrentStep = err.Error()
		if len(m.status.Summaries) > 0 {
			m.status.Summaries[0].Status = "已暂停"
		}
		m.appendLogLocked("救援中断: " + err.Error())
		m.status.OverallResult = buildOverallResult(m.status.State, m.status.Summaries)
		pauseMsg := err.Error()
		m.mu.Unlock()
		m.fireOnComplete("GBF 救援脚本已暂停", pauseMsg)
		return
	}

	if res.Failed == 0 {
		m.status.State = "全部成功"
		if len(m.status.Summaries) > 0 {
			m.status.Summaries[0].Status = "全部成功"
		}
	} else {
		m.status.State = "部分失败"
		if len(m.status.Summaries) > 0 {
			m.status.Summaries[0].Status = fmt.Sprintf("失败 %d 次", res.Failed)
		}
	}
	m.status.OverallResult = buildOverallResult(m.status.State, m.status.Summaries)
	m.status.CurrentStep = m.status.OverallResult
	m.appendLogLocked("救援结束：" + m.status.OverallResult)
	overall := m.status.OverallResult
	doneMsg := buildNotifySummary(m.status.Summaries)
	m.mu.Unlock()
	if m.runner != nil {
		m.runner.LogStep(browser.ScriptStepEvent{
			Mode:    "assist",
			Phase:   "queue",
			Message: "救援结束：" + overall,
		})
	}
	m.fireOnComplete("GBF 救援脚本已完成", doneMsg)
}

// Stop stops any active script queue safely.
func (m *PlanManager) Stop() {
	m.mu.Lock()
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	if m.status.Running {
		m.status.Running = false
		m.status.State = "已停止"
	}
	m.mu.Unlock()
}

func (m *PlanManager) executeQueue(ctx context.Context, queue []TaskConfig) {
	for i, task := range queue {
		if ctx.Err() != nil {
			return
		}

		m.mu.Lock()
		m.status.CurrentTask = task.Name
		m.status.Completed = 0
		m.status.Succeeded = 0
		m.status.Failed = 0
		m.status.Target = task.Count
		m.status.QueueIndex = i + 1
		m.status.QueueTotal = len(queue)
		m.status.Summaries[i].Status = "运行中"
		m.status.CurrentStep = fmt.Sprintf("开始任务【%s】(目标 %d 次)", task.Name, task.Count)
		m.appendLogLocked(m.status.CurrentStep)
		m.mu.Unlock()

		loopCfg := DefaultQuestLoopConfig()
		loopCfg.TaskName = task.Name
		loopCfg.QuestURL = task.QuestURL
		loopCfg.MaxRuns = task.Count
		loopCfg.RequireFreshNav = i > 0
		loopCfg.OnProgress = func(succeeded, failed, target int, step string) {
			m.mu.Lock()
			m.status.Succeeded = succeeded
			m.status.Failed = failed
			m.status.Completed = succeeded + failed
			m.status.Target = target
			m.status.CurrentStep = step
			if i < len(m.status.Summaries) {
				m.status.Summaries[i].Succeeded = succeeded
				m.status.Summaries[i].Failed = failed
			}
			m.appendLogLocked(fmt.Sprintf("[%s 成功%d/失败%d/共%d] %s", task.Name, succeeded, failed, target, step))
			m.mu.Unlock()
		}

		res, err := RunQuestLoop(ctx, m.runner, loopCfg)
		m.mu.Lock()
		if i < len(m.status.Summaries) {
			m.status.Summaries[i].Succeeded = res.Succeeded
			m.status.Summaries[i].Failed = res.Failed
		}
		if err != nil {
			m.status.Running = false
			m.status.Mode = ""
			m.cancel = nil
			if errors.Is(err, context.Canceled) {
				m.status.State = "已停止"
				m.status.CurrentStep = "任务已停止"
				if i < len(m.status.Summaries) {
					m.status.Summaries[i].Status = "已停止"
				}
				m.status.OverallResult = buildOverallResult(m.status.State, m.status.Summaries)
				m.mu.Unlock()
				return
			}
			m.status.State = "已暂停"
			m.status.CurrentStep = err.Error()
			if i < len(m.status.Summaries) {
				m.status.Summaries[i].Status = "已暂停"
			}
			m.appendLogLocked("任务中断: " + err.Error())
			m.status.OverallResult = buildOverallResult(m.status.State, m.status.Summaries)
			pauseMsg := err.Error()
			m.mu.Unlock()
			m.fireOnComplete("GBF 自发脚本已暂停", pauseMsg)
			return
		}

		if i < len(m.status.Summaries) {
			switch {
			case res.StopReason != "" && res.Failed == 0:
				m.status.Summaries[i].Status = res.StopReason
			case res.Failed == 0:
				m.status.Summaries[i].Status = "全部成功"
			case res.Succeeded == 0:
				m.status.Summaries[i].Status = "全部失败"
			default:
				m.status.Summaries[i].Status = fmt.Sprintf("失败 %d 次", res.Failed)
			}
		}
		m.mu.Unlock()
	}

	m.mu.Lock()
	m.status.Running = false
	m.status.Mode = ""
	m.cancel = nil
	totalFailed := 0
	for _, s := range m.status.Summaries {
		totalFailed += s.Failed
	}
	if totalFailed == 0 {
		m.status.State = "全部成功"
	} else {
		m.status.State = "部分失败"
	}
	m.status.OverallResult = buildOverallResult(m.status.State, m.status.Summaries)
	m.status.CurrentStep = m.status.OverallResult
	m.appendLogLocked("队列结束：" + m.status.OverallResult)
	overall := m.status.OverallResult
	doneMsg := buildNotifySummary(m.status.Summaries)
	m.mu.Unlock()
	if m.runner != nil {
		m.runner.LogStep(browser.ScriptStepEvent{
			Mode:    "self",
			Phase:   "queue",
			Message: "自发队列结束：" + overall,
		})
	}
	m.fireOnComplete("GBF 自发脚本已完成", doneMsg)
}

func buildVisualQueue(doc PlanDocument) []TaskConfig {
	var queue []TaskConfig
	// 1) Ungrouped tasks first (top section).
	for _, t := range doc.Tasks {
		if t.FolderID == "" && t.Enabled && t.Count > 0 {
			queue = append(queue, t)
		}
	}
	// 2) Folder tasks in folder display order.
	for _, f := range doc.Folders {
		for _, t := range doc.Tasks {
			if t.FolderID == f.ID && t.Enabled && t.Count > 0 {
				queue = append(queue, t)
			}
		}
	}
	return queue
}

func buildOverallResult(state string, summaries []TaskSummary) string {
	totalOK, totalFail := 0, 0
	for _, s := range summaries {
		totalOK += s.Succeeded
		totalFail += s.Failed
	}
	if state == "全部成功" {
		return fmt.Sprintf("全部成功（共 %d 轮）", totalOK)
	}
	return fmt.Sprintf("%s（成功 %d 轮，失败 %d 轮）", state, totalOK, totalFail)
}

func buildNotifySummary(summaries []TaskSummary) string {
	totalOK, totalFail := 0, 0
	for _, s := range summaries {
		totalOK += s.Succeeded
		totalFail += s.Failed
	}
	var lines []string
	lines = append(lines, fmt.Sprintf("总计：成功 %d 轮，失败 %d 轮", totalOK, totalFail))
	for i, s := range summaries {
		if i >= 4 {
			lines = append(lines, fmt.Sprintf("…等共 %d 项任务", len(summaries)))
			break
		}
		lines = append(lines, fmt.Sprintf("• %s：成功 %d / 失败 %d（%s）", s.Name, s.Succeeded, s.Failed, s.Status))
	}
	return strings.Join(lines, "\n")
}

func (m *PlanManager) appendLogLocked(msg string) {
	line := fmt.Sprintf("[%s] %s", time.Now().Format("15:04:05"), msg)
	m.status.Logs = append(m.status.Logs, line)
	if len(m.status.Logs) > 50 {
		m.status.Logs = m.status.Logs[len(m.status.Logs)-50:]
	}
}

func (m *PlanManager) persistLocked() error {
	raw, err := json.MarshalIndent(m.doc, "", "  ")
	if err != nil {
		return err
	}
	return fileutil.WriteFileAtomic(m.planPath, raw, 0o644)
}

func parsePlanJSON(raw []byte) (PlanDocument, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return PlanDocument{}, errors.New("empty plan JSON")
	}
	if trimmed[0] == '[' {
		var legacy []TaskConfig
		if err := json.Unmarshal(trimmed, &legacy); err != nil {
			return PlanDocument{}, err
		}
		return PlanDocument{Folders: []FolderConfig{}, Tasks: legacy}, nil
	}
	var doc PlanDocument
	if err := json.Unmarshal(trimmed, &doc); err != nil {
		return PlanDocument{}, err
	}
	return doc, nil
}

func normalizePlanDoc(in PlanDocument) PlanDocument {
	folders := make([]FolderConfig, 0, len(in.Folders))
	validFolders := make(map[string]bool, len(in.Folders))
	for i, f := range in.Folders {
		f.ID = strings.TrimSpace(f.ID)
		if f.ID == "" {
			f.ID = fmt.Sprintf("folder_%d_%d", time.Now().UnixMilli(), i)
		}
		f.Name = strings.TrimSpace(f.Name)
		if f.Name == "" {
			f.Name = fmt.Sprintf("新目录%d", i+1)
		}
		if validFolders[f.ID] {
			continue
		}
		validFolders[f.ID] = true
		folders = append(folders, f)
	}

	tasks := make([]TaskConfig, 0, len(in.Tasks))
	for i, t := range in.Tasks {
		if t.ID == "" {
			t.ID = fmt.Sprintf("task_%d_%d", time.Now().UnixMilli(), i)
		}
		t.Name = strings.TrimSpace(t.Name)
		if t.Name == "" {
			t.Name = fmt.Sprintf("新任务%d", i+1)
		}
		if t.Count < 1 {
			t.Count = 1
		}
		if t.Count > 999 {
			t.Count = 999
		}
		if t.FolderID != "" && !validFolders[t.FolderID] {
			// If a folder was deleted, return its tasks to the top ungrouped zone.
			t.FolderID = ""
		}
		tasks = append(tasks, t)
	}

	return PlanDocument{
		Folders: folders,
		Tasks:   tasks,
	}
}
