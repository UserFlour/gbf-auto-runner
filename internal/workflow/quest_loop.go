package workflow

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"gbf-auto-runner/internal/browser"
)

// QuestLoopSelectors holds the verified GBF DOM selectors used by the single-quest loop.
type QuestLoopSelectors struct {
	SupporterItem []SelectorTarget
	SupporterOK   []SelectorTarget
	FullAuto      []SelectorTarget
	ResultPopupOK []SelectorTarget
	ResultCancel  []SelectorTarget
	ResultCanvas  []SelectorTarget
	PlayAgain     []SelectorTarget
	GenericOK     []SelectorTarget
}

// DefaultQuestLoopSelectors returns verified GBF DOM selectors derived from live session logs.
func DefaultQuestLoopSelectors() QuestLoopSelectors {
	return QuestLoopSelectors{
		SupporterItem: []SelectorTarget{
			{Selector: ".btn-supporter.lis-supporter"},
			{Selector: ".lis-supporter"},
		},
		SupporterOK: []SelectorTarget{
			{Selector: "div.pop-deck.supporter .btn-usual-ok.se-quest-start"},
			{Selector: ".btn-usual-ok.se-quest-start"},
			{Selector: ".prt-popup-footer .btn-usual-ok"},
			{Selector: ".btn-usual-ok"},
		},
		FullAuto: []SelectorTarget{
			{Selector: "div.cnt-raid > div.btn-auto"},
			{Selector: ".btn-auto"},
		},
		ResultPopupOK: []SelectorTarget{
			{Selector: "div#pop .pop-hell-appearance .btn-usual-cancel"},
			{Selector: "div#pop .btn-usual-ok"},
			{Selector: ".pop-usual .btn-usual-ok"},
		},
		ResultCancel: []SelectorTarget{
			{Selector: "div#pop .btn-usual-cancel"},
			{Selector: "div#pop .btn-usual-close"},
		},
		ResultCanvas: []SelectorTarget{
			{Selector: "canvas#cjs-lp-rankup"},
			{Selector: "canvas[id^='cjs-'][id*='rankup']"},
		},
		PlayAgain: []SelectorTarget{
			{Selector: "div#cnt-result .btn-retry.cnt-quest"},
			{Selector: ".btn-retry.cnt-quest"},
			{Selector: ".btn-retry"},
			{Selector: ".btn-usual-text", Text: "もう一度挑戦"},
			{Selector: ".btn-usual-text", Text: "Play Again"},
		},
		GenericOK: []SelectorTarget{
			{Selector: "div#pop .btn-usual-ok"},
			{Selector: "div#pop .btn-usual-cancel"},
			{Selector: ".btn-usual-ok"},
			{Selector: ".btn-usual-text", Text: "OK"},
		},
	}
}

// QuestLoopConfig configures the single-quest loop workflow with per-state stall detection.
type QuestLoopConfig struct {
	TaskName         string
	QuestURL         string
	MaxRuns          int
	PollInterval     time.Duration
	SupporterTimeout time.Duration // Max time stuck on supporter screen before marking run failed
	RaidIdleTimeout  time.Duration // Max time in battle with ZERO raid network activity before marking run failed
	ResultTimeout    time.Duration // Max time stuck on result screen before marking run failed
	NavTimeout       time.Duration // Max time stuck on unknown/loading page before marking run failed
	Selectors        QuestLoopSelectors
	OnProgress       func(succeeded, failed, target int, step string)
}

// DefaultQuestLoopConfig returns safe defaults with per-state timeouts.
func DefaultQuestLoopConfig() QuestLoopConfig {
	return QuestLoopConfig{
		MaxRuns:          3,
		PollInterval:     1000 * time.Millisecond,
		SupporterTimeout: 25 * time.Second,
		RaidIdleTimeout:  120 * time.Second,
		ResultTimeout:    30 * time.Second,
		NavTimeout:       25 * time.Second,
		Selectors:        DefaultQuestLoopSelectors(),
	}
}

// QuestLoopResult summarizes the final counts of a quest loop execution.
type QuestLoopResult struct {
	Succeeded  int
	Failed     int
	Target     int
	StopReason string // Empty if target reached normally; e.g. "已达上限" or "开本熔断"
}

// RunQuestLoop runs a DOM-driven state machine with per-state stall detection.
// If any phase stalls past its timeout (e.g. network lag or unexpected popup),
// the current round is recorded as【失败】and the runner recovers to the next round.
func RunQuestLoop(ctx context.Context, r *Runner, cfg QuestLoopConfig) (QuestLoopResult, error) {
	if cfg.MaxRuns <= 0 {
		cfg.MaxRuns = 1
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 1000 * time.Millisecond
	}
	if cfg.SupporterTimeout <= 0 {
		cfg.SupporterTimeout = 25 * time.Second
	}
	if cfg.RaidIdleTimeout <= 0 {
		cfg.RaidIdleTimeout = 120 * time.Second
	}
	if cfg.ResultTimeout <= 0 {
		cfg.ResultTimeout = 30 * time.Second
	}
	if cfg.NavTimeout <= 0 {
		cfg.NavTimeout = 25 * time.Second
	}
	if len(cfg.Selectors.SupporterOK) == 0 {
		cfg.Selectors = DefaultQuestLoopSelectors()
	}

	// Track battle network packets (start, attack, ability, summon, wave, result),
	// result content settlement (to avoid jumping away before the server finishes settling),
	// and detect create_quest HTTP 4xx/5xx failures (e.g. daily host limit reached).
	var lastBattleNetUnix atomic.Int64
	var lastResultContentOKUnix atomic.Int64
	var createQuestFailed atomic.Bool
	lastBattleNetUnix.Store(time.Now().UnixNano())

	netCtx, netCancel := context.WithTimeout(ctx, 3*time.Second)
	netAcquired := r.CDP.AcquireNetwork(netCtx) == nil
	netCancel()
	defer func() {
		if netAcquired {
			relCtx, relCancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = r.CDP.ReleaseNetwork(relCtx)
			relCancel()
		}
	}()

	unsubNet := r.CDP.OnEvent(func(ev browser.CDPEvent) {
		var u string
		var status int
		switch ev.Method {
		case "Network.requestWillBeSent":
			var p struct {
				Request struct {
					URL string `json:"url"`
				} `json:"request"`
			}
			if json.Unmarshal(ev.Params, &p) == nil {
				u = p.Request.URL
			}
		case "Network.responseReceived":
			var p struct {
				Response struct {
					URL    string `json:"url"`
					Status int    `json:"status"`
				} `json:"response"`
			}
			if json.Unmarshal(ev.Params, &p) == nil {
				u = p.Response.URL
				status = p.Response.Status
			}
		case "Network.webSocketFrameReceived", "Network.webSocketFrameSent":
			lastBattleNetUnix.Store(time.Now().UnixNano())
			return
		default:
			return
		}
		if status >= 400 && strings.Contains(u, "/quest/create_quest") {
			createQuestFailed.Store(true)
		}
		if status == 200 && (strings.Contains(u, "/result/content/index") || strings.Contains(u, "/resultmulti/content/index")) {
			lastResultContentOKUnix.Store(time.Now().UnixNano())
		}
		if isBattleNetworkURL(u) {
			lastBattleNetUnix.Store(time.Now().UnixNano())
		}
	})
	defer unsubNet()

	// Returns "processing" for transient "Processing. Please wait." force modals,
	// "error" for fatal game error modals/pages, or "" otherwise.
	checkForcePopup := func() string {
		v, err := r.CDP.Eval(ctx, `(() => {
			try {
				const forcePop = document.querySelector('div#pop-force .pop-show, div#pop-force .common-pop-error');
				if (forcePop) {
					const st = window.getComputedStyle(forcePop);
					if (st && st.display !== 'none' && st.visibility !== 'hidden') {
						const txt = (forcePop.innerText || forcePop.textContent || '').toLowerCase();
						if (txt.includes('processing') || txt.includes('処理中')) {
							return 'processing';
						}
					}
				}
				const sels = ['div#pop-force .common-pop-error.pop-show', 'div.cnt-error'];
				for (const s of sels) {
					const el = document.querySelector(s);
					if (!el) continue;
					const st = window.getComputedStyle(el);
					if (st && st.display !== 'none' && st.visibility !== 'hidden') return 'error';
				}
			} catch (_) {}
			return '';
		})()`)
		if err != nil {
			return ""
		}
		s, _ := v.(string)
		return s
	}

	succeededRuns := 0
	failedRuns := 0
	inRaid := false
	waitingAfterWipe := false
	raidEnteredAt := time.Time{}
	lastAutoClickAt := time.Time{}
	lastQuestURL := cfg.QuestURL
	lastCountedResultURL := ""
	lastBattleSig := ""
	lastLoggedTurn := ""
	lastHeartbeatLogAt := time.Time{}

	// Per-state stall tracking.
	currentURL := ""
	lastURL := ""
	urlEnteredAt := time.Now()
	consecutiveReadErrors := 0
	lastCDPErr := ""

	taskLabel := strings.TrimSpace(cfg.TaskName)
	if taskLabel == "" {
		taskLabel = "自发副本"
	}

	isSupporterURL := func(u string) bool {
		return strings.Contains(u, "#quest/supporter/") ||
			(strings.Contains(u, "#event/sequenceraid") && strings.Contains(u, "/supporter")) ||
			strings.Contains(u, "#replicard/supporter/")
	}

	phaseForURL := func(u string) string {
		switch {
		case isSupporterURL(u):
			return "supporter"
		case strings.Contains(u, "#raid"):
			return "raid"
		case strings.Contains(u, "#result"):
			return "result"
		default:
			return "nav"
		}
	}

	totalFinished := func() int {
		return succeededRuns + failedRuns
	}

	currentRound := func() int {
		rnd := totalFinished() + 1
		if rnd > cfg.MaxRuns {
			rnd = cfg.MaxRuns
		}
		return rnd
	}

	report := func(step string) {
		r.Logger.Println(step)
		if cfg.OnProgress != nil {
			cfg.OnProgress(succeededRuns, failedRuns, cfg.MaxRuns, step)
		}
		r.LogStep(browser.ScriptStepEvent{
			Mode:      "self",
			Task:      taskLabel,
			Round:     currentRound(),
			Target:    cfg.MaxRuns,
			Succeeded: succeededRuns,
			Failed:    failedRuns,
			Phase:     phaseForURL(currentURL),
			URL:       currentURL,
			Message:   step,
		})
	}

	buildFailureReport := func(kind, reason string) browser.FailureReport {
		var raidElapsedMs, battleIdleMs int64
		if inRaid && !raidEnteredAt.IsZero() {
			raidElapsedMs = time.Since(raidEnteredAt).Milliseconds()
			lastNet := time.Unix(0, lastBattleNetUnix.Load())
			if lastNet.Before(urlEnteredAt) {
				lastNet = urlEnteredAt
			}
			battleIdleMs = time.Since(lastNet).Milliseconds()
		}
		return browser.FailureReport{
			Kind:             kind,
			Mode:             "self",
			Task:             taskLabel,
			Round:            currentRound(),
			Target:           cfg.MaxRuns,
			Phase:            phaseForURL(currentURL),
			Reason:           reason,
			URL:              currentURL,
			StuckForMs:       time.Since(urlEnteredAt).Milliseconds(),
			RaidElapsedMs:    raidElapsedMs,
			BattleIdleMs:     battleIdleMs,
			WaitingAfterWipe: waitingAfterWipe,
			NetAcquired:      netAcquired,
			LastBattleSig:    lastBattleSig,
			CDPError:         lastCDPErr,
		}
	}

	markRoundFailedAndRecover := func(reason string) bool {
		// Capture forensic DOM + battleState + screenshot BEFORE incrementing/navigating away!
		r.RecordFailure(ctx, buildFailureReport("round_fail", reason))

		failedRuns++
		inRaid = false
		waitingAfterWipe = false
		lastAutoClickAt = time.Time{}
		report(fmt.Sprintf("[失败] 第 %d/%d 轮卡住跳过 (%s)", totalFinished(), cfg.MaxRuns, reason))

		if totalFinished() >= cfg.MaxRuns {
			return true
		}

		// Actively navigate back to the target quest URL to start a fresh round.
		recoverURL := lastQuestURL
		if recoverURL == "" {
			recoverURL = cfg.QuestURL
		}
		if recoverURL != "" {
			report("[恢复] 重新跳转副本开始下一轮: " + recoverURL)
			_ = r.CDP.Navigate(ctx, recoverURL)
		} else {
			report("[恢复] 刷新页面尝试恢复下一轮")
			_, _ = r.CDP.Eval(ctx, "location.reload(false)")
		}
		lastURL = ""
		urlEnteredAt = time.Now()
		_ = r.SleepJitter(ctx, 2200*time.Millisecond, 500*time.Millisecond)
		return false
	}

	report("任务启动，准备进入副本")

	isBattleAutoOrAttacking := func() bool {
		v, err := r.CDP.Eval(ctx, `(() => {
			try {
				if (window.stage && window.stage.gGameStatus) {
					const s = window.stage.gGameStatus;
					if (s.auto_attack || s.attacking || s.is_auto_attack) return true;
				}
				const readyAuto = document.querySelector('.btn-ready-auto');
				if (readyAuto) {
					const st = window.getComputedStyle(readyAuto);
					if (st && st.display !== 'none' && st.visibility !== 'hidden') return true;
				}
				const btnAuto = document.querySelector('div.cnt-raid > div.btn-auto, .btn-auto');
				if (btnAuto && (btnAuto.classList.contains('active') || btnAuto.classList.contains('on'))) return true;
			} catch (_) {}
			return false;
		})()`)
		if err != nil {
			return false
		}
		b, _ := v.(bool)
		return b
	}

	isBattleReadyForInput := func() bool {
		v, err := r.CDP.Eval(ctx, `(() => {
			try {
				const atk = document.querySelector('.btn-attack-start');
				if (!atk) return false;
				const st = window.getComputedStyle(atk);
				if (!st || st.display === 'none' || st.visibility === 'hidden' || parseFloat(st.opacity) === 0) return false;
				const rect = atk.getBoundingClientRect();
				return rect.width > 10 && rect.height > 10 && rect.left >= 0 && rect.left < window.innerWidth;
			} catch (_) {}
			return false;
		})()`)
		if err != nil {
			return false
		}
		b, _ := v.(bool)
		return b
	}

	for {
		if ctx.Err() != nil {
			report("任务已手动停止")
			return QuestLoopResult{Succeeded: succeededRuns, Failed: failedRuns, Target: cfg.MaxRuns}, ctx.Err()
		}

		readURL, err := r.CDP.CurrentURL(ctx)
		if err != nil {
			lastCDPErr = err.Error()
			consecutiveReadErrors++
			if consecutiveReadErrors == 1 {
				report(fmt.Sprintf("[诊断] 读取页面状态失败 (port): %v", err))
			}
			if consecutiveReadErrors >= 8 {
				consecutiveReadErrors = 0
				if markRoundFailedAndRecover(fmt.Sprintf("连续读取页面状态失败: %v", err)) {
					return QuestLoopResult{Succeeded: succeededRuns, Failed: failedRuns, Target: cfg.MaxRuns}, nil
				}
				continue
			}
			if err := r.SleepJitter(ctx, cfg.PollInterval, 400*time.Millisecond); err != nil {
				return QuestLoopResult{Succeeded: succeededRuns, Failed: failedRuns, Target: cfg.MaxRuns}, err
			}
			continue
		}
		currentURL = readURL
		lastCDPErr = ""
		consecutiveReadErrors = 0

		// Track time spent on the exact same URL (wave changes in #raid/<id> reset this timer!).
		if currentURL != lastURL {
			lastURL = currentURL
			urlEnteredAt = time.Now()
		}
		stuckFor := time.Since(urlEnteredAt)

		// Always stop immediately if a verification/CAPTCHA screen appears.
		if err := r.CheckSafety(ctx, currentURL); err != nil {
			r.RecordFailure(ctx, buildFailureReport("safety_pause", err.Error()))
			report("安全暂停: " + err.Error())
			return QuestLoopResult{Succeeded: succeededRuns, Failed: failedRuns, Target: cfg.MaxRuns}, err
		}

		// Handle transient "Processing. Please wait." force popup by clicking OK to reload instead of aborting.
		forcePopup := checkForcePopup()
		if forcePopup == "processing" {
			if clicked, _, _, err := r.ClickAnySelector(ctx,
				SelectorTarget{Selector: "div#pop-force .btn-usual-ok"},
				SelectorTarget{Selector: "div#pop-force .btn-usual-close"},
			); err == nil && clicked {
				report("[恢复] 检测到服务器处理中弹窗 (Processing)，点击确认等待重载")
			} else {
				report("[恢复] 检测到服务器处理中弹窗 (Processing)，等待重试")
			}
			_ = r.SleepJitter(ctx, 2000*time.Millisecond, 500*time.Millisecond)
			continue
		}

		// Circuit-breaker: if create_quest returned 4xx/5xx or game error page/modal appeared,
		// stop retrying this quest (e.g. daily host limit reached) and move on to the next queued task.
		if createQuestFailed.Load() || forcePopup == "error" {
			cbReason := fmt.Sprintf("开本失败/错误弹窗熔断 (createQuestFailed=%v, forcePopup=%s)", createQuestFailed.Load(), forcePopup)
			r.RecordFailure(ctx, buildFailureReport("circuit_breaker", cbReason))
			report("[保护熔断] 检测到开本失败/错误弹窗（可能今日自发次数已满或素材不足），跳过本任务剩余轮次")
			return QuestLoopResult{Succeeded: succeededRuns, Failed: failedRuns, Target: cfg.MaxRuns, StopReason: "已达上限"}, nil
		}

		switch {
		case isSupporterURL(currentURL):
			if stuckFor >= cfg.SupporterTimeout {
				if markRoundFailedAndRecover(fmt.Sprintf("选召唤页超时 (%ds)", int(stuckFor.Seconds()))) {
					return QuestLoopResult{Succeeded: succeededRuns, Failed: failedRuns, Target: cfg.MaxRuns}, nil
				}
				continue
			}

			lastQuestURL = currentURL
			waitingAfterWipe = false
			lastAutoClickAt = time.Time{}

			if clicked, t, _, err := r.ClickAnySelector(ctx, cfg.Selectors.SupporterOK...); err == nil && clicked {
				report("[选召唤] 点击确认进本 (" + t.Selector + ")")
				_ = r.SleepJitter(ctx, 1800*time.Millisecond, 500*time.Millisecond)
				continue
			}

			if clicked, t, _, err := r.ClickAnySelector(ctx, cfg.Selectors.SupporterItem...); err == nil && clicked {
				report("[选召唤] 选择召唤石 (" + t.Selector + ")")
				_ = r.SleepJitter(ctx, 900*time.Millisecond, 350*time.Millisecond)
				continue
			}

		case strings.Contains(currentURL, "#raid"):
			if !netAcquired {
				rCtx, rCancel := context.WithTimeout(ctx, 3*time.Second)
				if r.CDP.AcquireNetwork(rCtx) == nil {
					netAcquired = true
				}
				rCancel()
			}
			if !inRaid {
				inRaid = true
				waitingAfterWipe = false
				raidEnteredAt = time.Now()
				lastAutoClickAt = time.Time{}
				lastBattleSig = ""
				lastLoggedTurn = ""
				lastHeartbeatLogAt = time.Time{}
				lastBattleNetUnix.Store(time.Now().UnixNano())
				report(fmt.Sprintf("[战斗中] 第 %d/%d 轮进入战斗", totalFinished()+1, cfg.MaxRuns))
			}

			// Refresh battle heartbeat whenever live JS/DOM battle state (turn, boss HP, ally HP/charge) changes.
			if sig := readBattleProgressSignature(ctx, r.CDP); sig != "" && sig != lastBattleSig {
				lastBattleSig = sig
				lastBattleNetUnix.Store(time.Now().UnixNano())
				turnPart := strings.SplitN(sig, "|", 2)[0]
				if turnPart != lastLoggedTurn || time.Since(lastHeartbeatLogAt) >= 15*time.Second {
					lastLoggedTurn = turnPart
					lastHeartbeatLogAt = time.Now()
					r.LogStep(browser.ScriptStepEvent{
						Mode:      "self",
						Task:      taskLabel,
						Round:     currentRound(),
						Target:    cfg.MaxRuns,
						Succeeded: succeededRuns,
						Failed:    failedRuns,
						Phase:     "heartbeat",
						URL:       currentURL,
						Message:   fmt.Sprintf("战斗状态心跳: turn=%s sig=%s", turnPart, sig),
					})
				}
			}

			// 1) If boss is defeated while wiped (or battle ended), click the Result button immediately.
			if clicked, _, _, err := r.ClickAnySelector(ctx,
				SelectorTarget{Selector: "div.prt-command-end > div.btn-result"},
				SelectorTarget{Selector: ".btn-result"},
			); err == nil && clicked {
				report("[战斗中] Boss 已击破，点击进入结算 (.btn-result)")
				_ = r.SleepJitter(ctx, 1400*time.Millisecond, 400*time.Millisecond)
				continue
			}

			// 2) If party wiped in self-host multi-raid, dismiss wipe popups (including post-Salute OK dialog)
			// and wait patiently for teammates to finish the boss.
			if clicked, t, _, err := r.ClickAnySelector(ctx,
				SelectorTarget{Selector: "div#pop .pop-cheer.pop-show .btn-cheer"},
				SelectorTarget{Selector: "div#pop .pop-cheer.pop-show .btn-usual-ok"},
				SelectorTarget{Selector: "div#pop .pop-limit-over.pop-show .btn-close"},
				SelectorTarget{Selector: "div#pop .pop-result-withdraw.pop-show .btn-usual-close"},
				SelectorTarget{Selector: "div.cnt-raid .prt-tips .txt-body"},
			); err == nil && clicked {
				if !waitingAfterWipe {
					waitingAfterWipe = true
					report("[战斗中] 检测到团灭，关闭提示并等待路人队友收掉 Boss (" + t.Selector + ")")
				}
				_ = r.SleepJitter(ctx, 1000*time.Millisecond, 350*time.Millisecond)
				continue
			}

			// Also detect .btn-revival (wipe without popups) so we enter teammate-wait mode.
			if !waitingAfterWipe {
				if el, err := r.CDP.FindElement(ctx, ".btn-revival", ""); err == nil && el.Found && el.Visible {
					waitingAfterWipe = true
					report("[战斗中] 检测到我方全灭，挂机等待路人队友击破 Boss")
				}
			}

			// 3) Battle stall check: when dead waiting for teammates, exempt from 60s XHR idle timeout (allow up to 15 min).
			if waitingAfterWipe {
				if time.Since(raidEnteredAt) >= 15*time.Minute {
					if markRoundFailedAndRecover("团灭等待队友超过 15 分钟未结束") {
						return QuestLoopResult{Succeeded: succeededRuns, Failed: failedRuns, Target: cfg.MaxRuns}, nil
					}
					continue
				}
				// Stay calm and keep polling for .btn-result or #result_multi.
				if err := r.SleepJitter(ctx, cfg.PollInterval, 400*time.Millisecond); err != nil {
					return QuestLoopResult{Succeeded: succeededRuns, Failed: failedRuns, Target: cfg.MaxRuns}, err
				}
				continue
			}

			lastNet := time.Unix(0, lastBattleNetUnix.Load())
			if lastNet.Before(urlEnteredAt) {
				lastNet = urlEnteredAt
			}
			battleIdle := time.Since(lastNet)
			if battleIdle >= cfg.RaidIdleTimeout {
				if markRoundFailedAndRecover(fmt.Sprintf("战斗网络无响应超时 (%ds 无战斗收发包)", int(battleIdle.Seconds()))) {
					return QuestLoopResult{Succeeded: succeededRuns, Failed: failedRuns, Target: cfg.MaxRuns}, nil
				}
				continue
			}

			// Wait for battle intro to finish (attack button visible in viewport) and retry FA every 3s if still not running.
			if time.Since(raidEnteredAt) >= 2500*time.Millisecond &&
				(lastAutoClickAt.IsZero() || time.Since(lastAutoClickAt) >= 3000*time.Millisecond) {
				if isBattleAutoOrAttacking() {
					lastAutoClickAt = time.Now()
				} else if isBattleReadyForInput() {
					if clicked, t, _, err := r.ClickAnySelector(ctx, cfg.Selectors.FullAuto...); err == nil && clicked {
						lastAutoClickAt = time.Now()
						report("[战斗中] 点击 FULL AUTO (" + t.Selector + ")")
						_ = r.SleepJitter(ctx, 1800*time.Millisecond, 500*time.Millisecond)
						continue
					}
				}
			}

		case strings.Contains(currentURL, "#result"):
			lastAutoClickAt = time.Time{}
			waitingAfterWipe = false
			if inRaid {
				inRaid = false
				if currentURL != lastCountedResultURL {
					lastCountedResultURL = currentURL
					succeededRuns++
					report(fmt.Sprintf("[结算] 第 %d/%d 轮已进入结算页", totalFinished(), cfg.MaxRuns))
				}
			}

			// 等待结算接口 (/result/content/index 或 /resultmulti/content/index) 返回 200 后再跳走，
			// 避免服务器尚未完成结算时提前跳转选召页导致被重定向回来并触发 Processing. Please wait 弹窗。
			resultOKAt := time.Unix(0, lastResultContentOKUnix.Load())
			resultLoaded := !resultOKAt.Before(urlEnteredAt.Add(-2*time.Second)) && time.Since(resultOKAt) >= 450*time.Millisecond
			if !resultLoaded && stuckFor < 2500*time.Millisecond {
				if err := r.SleepJitter(ctx, 400*time.Millisecond, 150*time.Millisecond); err != nil {
					return QuestLoopResult{Succeeded: succeededRuns, Failed: failedRuns, Target: cfg.MaxRuns}, err
				}
				continue
			}

			if totalFinished() >= cfg.MaxRuns {
				report(fmt.Sprintf("本任务完成（成功 %d 次，失败 %d 次）", succeededRuns, failedRuns))
				return QuestLoopResult{Succeeded: succeededRuns, Failed: failedRuns, Target: cfg.MaxRuns}, nil
			}

			// 极速重开：结算接口完成后不处理弹窗，也不点 Play Again，直接跳回选召唤页开始下一轮
			targetURL := lastQuestURL
			if targetURL == "" {
				targetURL = cfg.QuestURL
			}
			if targetURL != "" {
				report("[结算] 结算已完成，直接跳转选召页开启下一轮")
				if strings.Contains(targetURL, "#event/sequenceraid") {
					_, _ = r.CDP.Eval(ctx, "location.reload(false)")
				} else {
					_ = r.CDP.Navigate(ctx, targetURL)
				}
				_ = r.SleepJitter(ctx, 1400*time.Millisecond, 400*time.Millisecond)
				continue
			}

			if stuckFor >= cfg.ResultTimeout {
				if markRoundFailedAndRecover(fmt.Sprintf("结算页超时且无可用重开链接 (%ds)", int(stuckFor.Seconds()))) {
					return QuestLoopResult{Succeeded: succeededRuns, Failed: failedRuns, Target: cfg.MaxRuns}, nil
				}
				continue
			}

		default:
			if stuckFor >= cfg.NavTimeout {
				if markRoundFailedAndRecover(fmt.Sprintf("非预期页面停留超时 (%ds: %s)", int(stuckFor.Seconds()), currentURL)) {
					return QuestLoopResult{Succeeded: succeededRuns, Failed: failedRuns, Target: cfg.MaxRuns}, nil
				}
				continue
			}

			if clicked, _, _, err := r.ClickAnySelector(ctx, cfg.Selectors.GenericOK...); err == nil && clicked {
				report("[通用] 关闭弹窗 OK")
				_ = r.SleepJitter(ctx, 1000*time.Millisecond, 400*time.Millisecond)
				continue
			}

			if cfg.QuestURL != "" {
				report("[导航] 跳转至目标副本 " + cfg.QuestURL)
				if err := r.CDP.Navigate(ctx, cfg.QuestURL); err != nil {
					report("[导航] 跳转失败: " + err.Error())
				}
				_ = r.SleepJitter(ctx, 2000*time.Millisecond, 500*time.Millisecond)
				continue
			}

			report("[等待] 当前页面: " + currentURL)
		}

		if err := r.SleepJitter(ctx, cfg.PollInterval, 350*time.Millisecond); err != nil {
			return QuestLoopResult{Succeeded: succeededRuns, Failed: failedRuns, Target: cfg.MaxRuns}, err
		}
	}
}

func isBattleNetworkURL(u string) bool {
	if u == "" {
		return false
	}
	return strings.Contains(u, "/rest/raid/") ||
		strings.Contains(u, "/rest/multiraid/") ||
		strings.Contains(u, "/raid/content/") ||
		strings.Contains(u, "/multiraid/content/") ||
		strings.Contains(u, "/result/content/") ||
		strings.Contains(u, "/resultmulti/content/") ||
		strings.Contains(u, "/socket/") ||
		strings.Contains(u, "socket.io")
}

// readBattleProgressSignature extracts a compact snapshot of live GBF battle state
// (turn, attacking/lock flags, boss HP, party HP & charge bars) from window.stage.gGameStatus
// and DOM HP gauges so battle progress is detected reliably even without CDP Network packets.
func readBattleProgressSignature(ctx context.Context, cdp *browser.CDPClient) string {
	v, err := cdp.Eval(ctx, `(() => {
		try {
			const parts = [];
			const s = window.stage && window.stage.gGameStatus;
			if (s) {
				parts.push(s.turn || 0, s.attacking || 0, s.auto_attack || 0, s.lock || 0);
				if (s.boss && Array.isArray(s.boss.param)) {
					parts.push(s.boss.param.map(b => b ? (b.hp + ':' + (b.recast || '')) : '').join(','));
				}
				if (s.player && Array.isArray(s.player.param)) {
					parts.push(s.player.param.map(p => p ? (p.hp + ':' + (p.recast || '')) : '').join(','));
				}
			}
			const gauges = document.querySelectorAll('.prt-gauge-hp-inner');
			if (gauges && gauges.length > 0) {
				const gw = [];
				for (let i = 0; i < gauges.length && i < 6; i++) {
					gw.push(gauges[i].style.width || '');
				}
				parts.push(gw.join(','));
			}
			return parts.join('|');
		} catch (_) {
			return '';
		}
	})()`)
	if err != nil {
		return ""
	}
	sig, _ := v.(string)
	return sig
}
