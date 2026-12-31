package workflow

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gbf-auto-runner/internal/browser"
)

// AssistConfig defines the persisted configuration for【救援规划】.
type AssistConfig struct {
	TargetCount    int    `json:"targetCount"`    // Total completed assists to run
	MinBossHP      int    `json:"minBossHP"`      // Minimum boss HP % (0 = any)
	MaxMembers     int    `json:"maxMembers"`     // Maximum current players in raid (0 = any)
	MaxBP          int    `json:"maxBP"`          // Maximum BP cost (0 = any, 1 = 1 BP only)
	BattleMode     string `json:"battleMode"`     // "finish" | "turn_exit" | "wanpan"
	ExitAfterTurns int    `json:"exitAfterTurns"` // Used when BattleMode == "turn_exit"
}

// DefaultAssistConfig returns sensible defaults for【救援规划】.
func DefaultAssistConfig() AssistConfig {
	return AssistConfig{
		TargetCount:    10,
		MinBossHP:      0,
		MaxMembers:     0,
		MaxBP:          0,
		BattleMode:     "finish",
		ExitAfterTurns: 2,
	}
}

func normalizeAssistConfig(c AssistConfig) AssistConfig {
	if c.TargetCount < 1 {
		c.TargetCount = 1
	}
	if c.TargetCount > 999 {
		c.TargetCount = 999
	}
	if c.MinBossHP < 0 {
		c.MinBossHP = 0
	}
	if c.MinBossHP > 100 {
		c.MinBossHP = 100
	}
	if c.MaxMembers < 0 {
		c.MaxMembers = 0
	}
	if c.MaxMembers > 30 {
		c.MaxMembers = 30
	}
	if c.MaxBP < 0 || c.MaxBP > 5 {
		c.MaxBP = 0
	}
	switch c.BattleMode {
	case "finish", "turn_exit", "wanpan":
	default:
		c.BattleMode = "finish"
	}
	if c.ExitAfterTurns < 1 {
		c.ExitAfterTurns = 1
	}
	if c.ExitAfterTurns > 99 {
		c.ExitAfterTurns = 99
	}
	return c
}

type assistRaidItem struct {
	ChapterName     string `json:"chapter_name"`
	BossHPWidth     int    `json:"boss_hp_width"`
	MemberCount     int    `json:"member_count"`
	AssistUserLimit int    `json:"assist_user_limit"`
	UsedBattlePoint int    `json:"used_battle_point"`
	Raid            struct {
		MultiRaidID string `json:"multi_raid_id"`
		QuestID     string `json:"quest_id"`
	} `json:"raid"`
}

// RunAssistLoop runs the automated rescue/assist state machine using GBF's built-in raid finder (#quest/assist).
func RunAssistLoop(ctx context.Context, r *Runner, cfg AssistConfig, onProgress func(succeeded, failed, target int, step string)) (QuestLoopResult, error) {
	cfg = normalizeAssistConfig(cfg)

	const assistURL = "https://game.granbluefantasy.jp/#quest/assist"
	const unclaimedURL = "https://game.granbluefantasy.jp/#quest/assist/unclaimed"

	succeeded := 0
	failed := 0
	inRaid := false
	clearingUnclaimed := false
	unclaimedEmptyTicks := 0
	raidEnteredAt := time.Time{}
	lastAutoClickAt := time.Time{}
	wanpanAttacked := false
	turnsSent := 0
	currentRaidID := ""

	var listMu sync.Mutex
	var latestRaids []assistRaidItem
	pendingAssistReq := make(map[string]bool)
	blacklist := make(map[string]time.Time)

	var lastBattleNetUnix atomic.Int64
	var lastResultContentOKUnix atomic.Int64
	var attackSentCount atomic.Int64
	lastBattleNetUnix.Store(time.Now().UnixNano())

	currentURL := ""
	lastURL := ""
	lastCountedResultURL := ""
	lastBattleSig := ""
	lastLoggedTurn := ""
	lastHeartbeatLogAt := time.Time{}
	consecutiveReadErrors := 0
	urlEnteredAt := time.Now()

	assistPhaseForURL := func(u string) string {
		switch {
		case strings.Contains(u, "#quest/assist/unclaimed"):
			return "unclaimed"
		case strings.Contains(u, "#quest/assist"):
			return "assist_list"
		case strings.Contains(u, "#quest/supporter_raid/"):
			return "supporter_raid"
		case strings.Contains(u, "#raid"):
			return "raid"
		case strings.Contains(u, "#result"):
			return "result"
		default:
			return "nav"
		}
	}

	totalDone := func() int {
		return succeeded + failed
	}

	currentRound := func() int {
		rnd := totalDone() + 1
		if rnd > cfg.TargetCount {
			rnd = cfg.TargetCount
		}
		return rnd
	}

	report := func(step string) {
		r.Logger.Println(step)
		if onProgress != nil {
			onProgress(succeeded, failed, cfg.TargetCount, step)
		}
		r.LogStep(browser.ScriptStepEvent{
			Mode:      "assist",
			Task:      "自动救援",
			Round:     currentRound(),
			Target:    cfg.TargetCount,
			Succeeded: succeeded,
			Failed:    failed,
			Phase:     assistPhaseForURL(currentURL),
			URL:       currentURL,
			Message:   step,
		})
	}

	// Acquire CDP Network events to read assist_list JSON, track battle turns, and maintain battle heartbeat.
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
		switch ev.Method {
		case "Network.requestWillBeSent":
			var p struct {
				RequestID string `json:"requestId"`
				Request   struct {
					URL string `json:"url"`
				} `json:"request"`
			}
			if json.Unmarshal(ev.Params, &p) != nil {
				return
			}
			u := p.Request.URL
			if strings.Contains(u, "/rest/quest/assist/search/assist_list/") {
				listMu.Lock()
				pendingAssistReq[p.RequestID] = true
				listMu.Unlock()
			}
			if isBattleNetworkURL(u) {
				lastBattleNetUnix.Store(time.Now().UnixNano())
				if strings.Contains(u, "normal_attack_result.json") {
					attackSentCount.Add(1)
				}
			}

		case "Network.responseReceived":
			var p struct {
				Response struct {
					URL    string `json:"url"`
					Status int    `json:"status"`
				} `json:"response"`
			}
			if json.Unmarshal(ev.Params, &p) == nil {
				if p.Response.Status == 200 && (strings.Contains(p.Response.URL, "/result/content/index") || strings.Contains(p.Response.URL, "/resultmulti/content/index")) {
					lastResultContentOKUnix.Store(time.Now().UnixNano())
				}
				if isBattleNetworkURL(p.Response.URL) {
					lastBattleNetUnix.Store(time.Now().UnixNano())
				}
			}

		case "Network.webSocketFrameReceived", "Network.webSocketFrameSent":
			lastBattleNetUnix.Store(time.Now().UnixNano())

		case "Network.loadingFinished":
			var p struct {
				RequestID string `json:"requestId"`
			}
			if json.Unmarshal(ev.Params, &p) != nil {
				return
			}
			listMu.Lock()
			isAssistList := pendingAssistReq[p.RequestID]
			if isAssistList {
				delete(pendingAssistReq, p.RequestID)
			}
			listMu.Unlock()
			if !isAssistList {
				return
			}
			bodyCtx, bodyCancel := context.WithTimeout(context.Background(), 3*time.Second)
			body, isB64, err := r.CDP.GetResponseBody(bodyCtx, p.RequestID)
			bodyCancel()
			if err != nil || isB64 || body == "" {
				return
			}
			var parsed struct {
				AssistRaidsData []assistRaidItem `json:"assist_raids_data"`
			}
			if json.Unmarshal([]byte(body), &parsed) == nil {
				listMu.Lock()
				latestRaids = parsed.AssistRaidsData
				listMu.Unlock()
			}
		}
	})
	defer unsubNet()

	isBlacklisted := func(raidID string) bool {
		if raidID == "" {
			return false
		}
		listMu.Lock()
		defer listMu.Unlock()
		exp, ok := blacklist[raidID]
		if !ok {
			return false
		}
		if time.Now().After(exp) {
			delete(blacklist, raidID)
			return false
		}
		return true
	}

	addBlacklist := func(raidID string) {
		if raidID == "" {
			return
		}
		listMu.Lock()
		blacklist[raidID] = time.Now().Add(3 * time.Minute)
		listMu.Unlock()
	}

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

	isPartyWiped := func() bool {
		v, err := r.CDP.Eval(ctx, `(() => {
			try {
				const sels = [
					'.btn-revival',
					'div#pop .pop-cheer.pop-show',
					'div#pop .pop-limit-over.pop-show',
					'div#pop .pop-result-withdraw.pop-show',
					'div#pop .pop-cheer',
					'div#pop .pop-limit-over',
					'div#pop .pop-result-withdraw'
				];
				for (const s of sels) {
					const el = document.querySelector(s);
					if (!el) continue;
					const st = window.getComputedStyle(el);
					if (!st || st.display === 'none' || st.visibility === 'hidden' || parseFloat(st.opacity) === 0) continue;
					const rect = el.getBoundingClientRect();
					if (rect.width > 10 && rect.height > 10) return true;
				}
			} catch (_) {}
			return false;
		})()`)
		if err != nil {
			return false
		}
		b, _ := v.(bool)
		return b
	}

	pickAndClickAssistRoom := func() (bool, string) {
		listMu.Lock()
		raids := make([]assistRaidItem, len(latestRaids))
		copy(raids, latestRaids)
		listMu.Unlock()

		// Find first matching room in assist_raids_data and click its corresponding DOM card.
		for idx, item := range raids {
			rid := item.Raid.MultiRaidID
			if isBlacklisted(rid) {
				continue
			}
			if cfg.MinBossHP > 0 && item.BossHPWidth < cfg.MinBossHP {
				continue
			}
			if cfg.MaxMembers > 0 && item.MemberCount > cfg.MaxMembers {
				continue
			}
			if cfg.MaxBP > 0 && item.UsedBattlePoint > cfg.MaxBP {
				continue
			}

			// Try exact data-raid-id selector first, then nth-of-type fallback.
			sel := fmt.Sprintf("div#prt-search-list > div.btn-multi-raid.lis-raid.search[data-raid-id='%s']", rid)
			if clicked, _, err := r.ClickSelector(ctx, sel, ""); err == nil && clicked {
				currentRaidID = rid
				return true, fmt.Sprintf("%s (HP:%d%% 人数:%d/%d BP:%d)", item.ChapterName, item.BossHPWidth, item.MemberCount, item.AssistUserLimit, item.UsedBattlePoint)
			}
			nthSel := fmt.Sprintf("div#prt-search-list > div.btn-multi-raid.lis-raid.search:nth-of-type(%d)", idx+1)
			if clicked, _, err := r.ClickSelector(ctx, nthSel, ""); err == nil && clicked {
				currentRaidID = rid
				return true, fmt.Sprintf("%s (HP:%d%% 人数:%d/%d BP:%d)", item.ChapterName, item.BossHPWidth, item.MemberCount, item.AssistUserLimit, item.UsedBattlePoint)
			}
		}

		// If assist_list JSON wasn't captured yet (e.g. user already on #quest/assist before starting)
		// and no filters are active, pick the first non-blacklisted visible DOM card.
		if len(raids) == 0 && cfg.MinBossHP == 0 && cfg.MaxMembers == 0 && cfg.MaxBP == 0 {
			if rawIDs, err := r.CDP.Eval(ctx, `(() => {
				return Array.from(document.querySelectorAll('div#prt-search-list > div.btn-multi-raid.lis-raid.search'))
					.map(el => el.getAttribute('data-raid-id') || '')
					.filter(Boolean);
			})()`); err == nil {
				if arr, ok := rawIDs.([]any); ok {
					for _, v := range arr {
						rid, _ := v.(string)
						if rid == "" || isBlacklisted(rid) {
							continue
						}
						sel := fmt.Sprintf("div#prt-search-list > div.btn-multi-raid.lis-raid.search[data-raid-id='%s']", rid)
						if clicked, _, err := r.ClickSelector(ctx, sel, ""); err == nil && clicked {
							currentRaidID = rid
							return true, "列表救援房 #" + rid
						}
					}
					return false, ""
				}
			}
			if clicked, _, err := r.ClickSelector(ctx, "div#prt-search-list > div.btn-multi-raid.lis-raid.search", ""); err == nil && clicked {
				return true, "列表首个救援房"
			}
		}
		return false, ""
	}

	report(fmt.Sprintf("救援模式启动（目标 %d 次，模式=%s）", cfg.TargetCount, cfg.BattleMode))

	for {
		if ctx.Err() != nil {
			report("救援任务已手动停止")
			return QuestLoopResult{Succeeded: succeeded, Failed: failed, Target: cfg.TargetCount}, ctx.Err()
		}

		if totalDone() >= cfg.TargetCount {
			report(fmt.Sprintf("救援任务完成（成功 %d / 失败 %d）", succeeded, failed))
			return QuestLoopResult{Succeeded: succeeded, Failed: failed, Target: cfg.TargetCount}, nil
		}

		readURL, err := r.CDP.CurrentURL(ctx)
		if err != nil {
			consecutiveReadErrors++
			if consecutiveReadErrors == 1 {
				report(fmt.Sprintf("[诊断] 读取页面状态失败: %v", err))
			}
			if consecutiveReadErrors >= 8 {
				r.RecordFailure(ctx, browser.FailureReport{
					Kind:        "round_fail",
					Mode:        "assist",
					Task:        "自动救援",
					Round:       currentRound(),
					Target:      cfg.TargetCount,
					Phase:       assistPhaseForURL(currentURL),
					Reason:      "连续读取页面状态失败",
					URL:         currentURL,
					StuckForMs:  time.Since(urlEnteredAt).Milliseconds(),
					NetAcquired: netAcquired,
					CDPError:    err.Error(),
				})
				consecutiveReadErrors = 0
				failed++
				report(fmt.Sprintf("[失败] 连续读取页面状态失败: %v", err))
			}
			_ = r.SleepJitter(ctx, 1000*time.Millisecond, 300*time.Millisecond)
			continue
		}
		currentURL = readURL
		consecutiveReadErrors = 0

		if currentURL != lastURL {
			lastURL = currentURL
			urlEnteredAt = time.Now()
		}
		stuckFor := time.Since(urlEnteredAt)

		if err := r.CheckSafety(ctx, currentURL); err != nil {
			r.RecordFailure(ctx, browser.FailureReport{
				Kind:        "safety_pause",
				Mode:        "assist",
				Task:        "自动救援",
				Round:       currentRound(),
				Target:      cfg.TargetCount,
				Phase:       assistPhaseForURL(currentURL),
				Reason:      err.Error(),
				URL:         currentURL,
				StuckForMs:  stuckFor.Milliseconds(),
				NetAcquired: netAcquired,
			})
			report("安全暂停: " + err.Error())
			return QuestLoopResult{Succeeded: succeeded, Failed: failed, Target: cfg.TargetCount}, err
		}

		// Recover from transient "Processing. Please wait." force modals.
		if v, err := r.CDP.Eval(ctx, `(() => {
			try {
				const el = document.querySelector('div#pop-force .pop-show, div#pop-force .common-pop-error');
				if (!el) return false;
				const st = window.getComputedStyle(el);
				if (!st || st.display === 'none' || st.visibility === 'hidden') return false;
				const txt = (el.innerText || el.textContent || '').toLowerCase();
				return txt.includes('processing') || txt.includes('処理中');
			} catch (_) { return false; }
		})()`); err == nil {
			if isProc, _ := v.(bool); isProc {
				_, _, _, _ = r.ClickAnySelector(ctx,
					SelectorTarget{Selector: "div#pop-force .btn-usual-ok"},
					SelectorTarget{Selector: "div#pop-force .btn-usual-close"},
				)
				report("[恢复] 检测到服务器处理中弹窗 (Processing)，点击确认等待重载")
				_ = r.SleepJitter(ctx, 2000*time.Millisecond, 500*time.Millisecond)
				continue
			}
		}

		switch {
		case strings.Contains(currentURL, "#quest/assist/unclaimed"):
			inRaid = false
			clearingUnclaimed = true

			if clicked, _, _, err := r.ClickAnySelector(ctx,
				SelectorTarget{Selector: "div#pop .btn-usual-ok"},
			); err == nil && clicked {
				_ = r.SleepJitter(ctx, 900*time.Millisecond, 300*time.Millisecond)
				continue
			}

			if clicked, _, err := r.ClickSelector(ctx, "div#prt-unclaimed-list > div.btn-multi-raid.lis-raid", ""); err == nil && clicked {
				unclaimedEmptyTicks = 0
				report("[未确认] 领取未确认战斗结算")
				_ = r.SleepJitter(ctx, 1400*time.Millisecond, 400*time.Millisecond)
				continue
			}

			// Wait at least 2 polls (~2s) to ensure unclaimed_reward XHR has finished loading.
			unclaimedEmptyTicks++
			if unclaimedEmptyTicks >= 2 && stuckFor >= 2*time.Second {
				clearingUnclaimed = false
				unclaimedEmptyTicks = 0
				report("[未确认] 全部未确认结算已领取完毕，返回救援列表继续进房")
				_ = r.CDP.Navigate(ctx, assistURL)
				_ = r.SleepJitter(ctx, 1500*time.Millisecond, 400*time.Millisecond)
				continue
			}

		case strings.Contains(currentURL, "#quest/assist"):
			inRaid = false
			wanpanAttacked = false
			turnsSent = 0

			// If we are in unclaimed-clearing mode, do not enter new raids; go finish claiming first.
			if clearingUnclaimed {
				report("[未确认] 尚有未确认结算待领取，跳转未确认列表")
				_ = r.CDP.Navigate(ctx, unclaimedURL)
				_ = r.SleepJitter(ctx, 1400*time.Millisecond, 400*time.Millisecond)
				continue
			}

			// 1) Dismiss "already ended" / "full" / "3 raid limit" / "pending battles" popup first.
			if popEl, err := r.CDP.FindElement(ctx, "div#pop .common-pop-error", ""); err == nil && popEl.Found && popEl.Visible {
				popText := strings.ToLower(popEl.Text)
				isPendingLimit := strings.Contains(popText, "pending battles") ||
					strings.Contains(popText, "未確認")
				isThreeLimit := strings.Contains(popText, "three raid") ||
					strings.Contains(popText, "provide backup in up to") ||
					strings.Contains(popText, "3つまで") ||
					strings.Contains(popText, "同時に参戦")

				_, _, _, _ = r.ClickAnySelector(ctx,
					SelectorTarget{Selector: "div#pop .common-pop-error .btn-usual-ok"},
					SelectorTarget{Selector: "div#pop .btn-usual-ok"},
				)

				if isPendingLimit {
					clearingUnclaimed = true
					unclaimedEmptyTicks = 0
					report("[救援列表] 未确认结算已满，暂停进新房，开始全部领取")
					_ = r.SleepJitter(ctx, 1400*time.Millisecond, 400*time.Millisecond)
					continue
				}

				if isThreeLimit {
					report("[救援列表] 已达 3 场同时参战上限，随机等待 20~30 秒后刷新列表")
					if err := r.SleepJitter(ctx, 20*time.Second, 10*time.Second); err != nil {
						return QuestLoopResult{Succeeded: succeeded, Failed: failed, Target: cfg.TargetCount}, err
					}
					if clicked, _, err := r.ClickSelector(ctx, "div#prt-assist-search .btn-search-refresh:not(.disable)", ""); err == nil && clicked {
						report("[救援列表] 冷却结束，已刷新救援列表")
						_ = r.SleepJitter(ctx, 1500*time.Millisecond, 400*time.Millisecond)
					}
					continue
				}

				blacklistedID := currentRaidID
				addBlacklist(blacklistedID)
				currentRaidID = ""
				if blacklistedID != "" {
					report(fmt.Sprintf("[救援列表] 房间 %s 已结束/满员，已拉黑跳过，继续寻找下一房", blacklistedID))
				} else {
					report("[救援列表] 关闭房间已结束/满员弹窗，继续寻找下一房")
				}
				_ = r.SleepJitter(ctx, 900*time.Millisecond, 300*time.Millisecond)
				continue
			}

			if clicked, _, _, err := r.ClickAnySelector(ctx,
				SelectorTarget{Selector: "div#pop .btn-usual-ok"},
			); err == nil && clicked {
				_ = r.SleepJitter(ctx, 900*time.Millisecond, 300*time.Millisecond)
				continue
			}

			// 2) Pick a room matching filters.
			if picked, desc := pickAndClickAssistRoom(); picked {
				report("[救援列表] 尝试进入: " + desc)
				_ = r.SleepJitter(ctx, 1200*time.Millisecond, 400*time.Millisecond)
				continue
			}

			// 3) No matching room: click refresh once cooldown finishes (.btn-search-refresh without .disable).
			if clicked, _, err := r.ClickSelector(ctx, "div#prt-assist-search .btn-search-refresh:not(.disable)", ""); err == nil && clicked {
				report("[救援列表] 暂无符合条件的房间，刷新列表")
				_ = r.SleepJitter(ctx, 1500*time.Millisecond, 400*time.Millisecond)
				continue
			}

		case strings.Contains(currentURL, "#quest/supporter_raid/"):
			// Extract raid ID from #quest/supporter_raid/<raidID>/...
			parts := strings.Split(currentURL, "#quest/supporter_raid/")
			if len(parts) > 1 {
				segs := strings.Split(parts[1], "/")
				if len(segs) > 0 {
					currentRaidID = segs[0]
				}
			}

			// If full-room popup appears here, dismiss it (will redirect back to #quest/assist).
			if clicked, _, _, err := r.ClickAnySelector(ctx,
				SelectorTarget{Selector: "div#pop .common-pop-error .btn-usual-ok"},
			); err == nil && clicked {
				addBlacklist(currentRaidID)
				currentRaidID = ""
				report("[救援选召] 房间已满员，返回列表重试")
				_ = r.SleepJitter(ctx, 1200*time.Millisecond, 400*time.Millisecond)
				continue
			}

			if stuckFor >= 25*time.Second {
				r.RecordFailure(ctx, browser.FailureReport{
					Kind:        "round_fail",
					Mode:        "assist",
					Task:        "自动救援",
					Round:       currentRound(),
					Target:      cfg.TargetCount,
					Phase:       "supporter_raid",
					Reason:      fmt.Sprintf("救援选召页面停留超时 (%ds, raidID=%s)", int(stuckFor.Seconds()), currentRaidID),
					URL:         currentURL,
					StuckForMs:  stuckFor.Milliseconds(),
					NetAcquired: netAcquired,
				})
				addBlacklist(currentRaidID)
				report("[救援选召] 页面停留超时，返回救援列表重试")
				_ = r.CDP.Navigate(ctx, assistURL)
				_ = r.SleepJitter(ctx, 1500*time.Millisecond, 400*time.Millisecond)
				continue
			}

			if clicked, _, _, err := r.ClickAnySelector(ctx,
				SelectorTarget{Selector: "div.pop-deck.supporter_raid .btn-usual-ok.se-quest-start"},
				SelectorTarget{Selector: ".btn-usual-ok.se-quest-start"},
				SelectorTarget{Selector: ".btn-usual-ok"},
			); err == nil && clicked {
				report("[救援选召] 点击确认进本")
				_ = r.SleepJitter(ctx, 1600*time.Millisecond, 500*time.Millisecond)
				continue
			}

			if clicked, _, _, err := r.ClickAnySelector(ctx,
				SelectorTarget{Selector: ".btn-supporter.lis-supporter"},
				SelectorTarget{Selector: ".lis-supporter"},
			); err == nil && clicked {
				report("[救援选召] 选择召唤石")
				_ = r.SleepJitter(ctx, 900*time.Millisecond, 300*time.Millisecond)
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
				raidEnteredAt = time.Now()
				lastAutoClickAt = time.Time{}
				wanpanAttacked = false
				attackSentCount.Store(0)
				turnsSent = 0
				lastBattleSig = ""
				lastLoggedTurn = ""
				lastHeartbeatLogAt = time.Time{}
				lastBattleNetUnix.Store(time.Now().UnixNano())
				report(fmt.Sprintf("[救援战斗] 第 %d/%d 轮进本 (%s)", totalDone()+1, cfg.TargetCount, cfg.BattleMode))
			}

			if sig := readBattleProgressSignature(ctx, r.CDP); sig != "" && sig != lastBattleSig {
				lastBattleSig = sig
				lastBattleNetUnix.Store(time.Now().UnixNano())
				turnPart := strings.SplitN(sig, "|", 2)[0]
				if turnPart != lastLoggedTurn || time.Since(lastHeartbeatLogAt) >= 15*time.Second {
					lastLoggedTurn = turnPart
					lastHeartbeatLogAt = time.Now()
					r.LogStep(browser.ScriptStepEvent{
						Mode:      "assist",
						Task:      "自动救援",
						Round:     currentRound(),
						Target:    cfg.TargetCount,
						Succeeded: succeeded,
						Failed:    failed,
						Phase:     "heartbeat",
						URL:       currentURL,
						Message:   fmt.Sprintf("救援战斗心跳: turn=%s sig=%s", turnPart, sig),
					})
				}
			}

			// Check party wipe in finish/turn_exit modes.
			if isPartyWiped() {
				inRaid = false
				succeeded++
				report(fmt.Sprintf("[救援战斗] 检测到我方全灭，完成第 %d/%d 轮并返回救援列表", totalDone(), cfg.TargetCount))
				_ = r.CDP.Navigate(ctx, assistURL)
				_ = r.SleepJitter(ctx, 1800*time.Millisecond, 400*time.Millisecond)
				continue
			}

			// Battle network + JS state heartbeat stall check (120s with zero progress).
			lastNet := time.Unix(0, lastBattleNetUnix.Load())
			if lastNet.Before(urlEnteredAt) {
				lastNet = urlEnteredAt
			}
			if time.Since(lastNet) >= 120*time.Second {
				r.RecordFailure(ctx, browser.FailureReport{
					Kind:          "round_fail",
					Mode:          "assist",
					Task:          "自动救援",
					Round:         currentRound(),
					Target:        cfg.TargetCount,
					Phase:         "raid",
					Reason:        fmt.Sprintf("救援战斗超时 (%ds 无进度)", int(time.Since(lastNet).Seconds())),
					URL:           currentURL,
					StuckForMs:    stuckFor.Milliseconds(),
					RaidElapsedMs: time.Since(raidEnteredAt).Milliseconds(),
					BattleIdleMs:  time.Since(lastNet).Milliseconds(),
					NetAcquired:   netAcquired,
					LastBattleSig: lastBattleSig,
				})
				inRaid = false
				failed++
				report(fmt.Sprintf("[失败] 第 %d/%d 轮战斗网络超时，返回救援列表", totalDone(), cfg.TargetCount))
				_ = r.CDP.Navigate(ctx, assistURL)
				_ = r.SleepJitter(ctx, 1800*time.Millisecond, 400*time.Millisecond)
				continue
			}

			switch cfg.BattleMode {
			case "wanpan":
				// 摸一下就退：不按 FA，直接点 Attack，发包后立刻退出到救援列表
				if !wanpanAttacked && isBattleReadyForInput() {
					if clicked, _, err := r.ClickSelector(ctx, ".btn-attack-start", ""); err == nil && clicked {
						wanpanAttacked = true
						report("[救援战斗] 摸一下：已点击 Attack")
						_ = r.SleepJitter(ctx, 1500*time.Millisecond, 400*time.Millisecond)
						continue
					}
				}
				if wanpanAttacked && (attackSentCount.Load() >= 1 || time.Since(raidEnteredAt) >= 5*time.Second) {
					inRaid = false
					succeeded++
					report(fmt.Sprintf("[救援战斗] 摸一下完成 (%d/%d)，退回救援列表", totalDone(), cfg.TargetCount))
					_ = r.CDP.Navigate(ctx, assistURL)
					_ = r.SleepJitter(ctx, 1500*time.Millisecond, 400*time.Millisecond)
					continue
				}

			case "turn_exit":
				turnsSent = int(attackSentCount.Load())
				if turnsSent >= cfg.ExitAfterTurns {
					inRaid = false
					succeeded++
					report(fmt.Sprintf("[救援战斗] 已打满 %d 回合 (%d/%d)，退回救援列表", cfg.ExitAfterTurns, totalDone(), cfg.TargetCount))
					_ = r.CDP.Navigate(ctx, assistURL)
					_ = r.SleepJitter(ctx, 1500*time.Millisecond, 400*time.Millisecond)
					continue
				}
				if time.Since(raidEnteredAt) >= 2500*time.Millisecond &&
					(lastAutoClickAt.IsZero() || time.Since(lastAutoClickAt) >= 3000*time.Millisecond) {
					if isBattleAutoOrAttacking() {
						lastAutoClickAt = time.Now()
					} else if isBattleReadyForInput() {
						if clicked, _, err := r.ClickSelector(ctx, "div.cnt-raid > div.btn-auto", ""); err == nil && clicked {
							lastAutoClickAt = time.Now()
							report(fmt.Sprintf("[救援战斗] 点击 FULL AUTO（目标 %d 回合后退出）", cfg.ExitAfterTurns))
							_ = r.SleepJitter(ctx, 1500*time.Millisecond, 400*time.Millisecond)
							continue
						}
					}
				}

			default: // "finish"
				if time.Since(raidEnteredAt) >= 2500*time.Millisecond &&
					(lastAutoClickAt.IsZero() || time.Since(lastAutoClickAt) >= 3000*time.Millisecond) {
					if isBattleAutoOrAttacking() {
						lastAutoClickAt = time.Now()
					} else if isBattleReadyForInput() {
						if clicked, _, err := r.ClickSelector(ctx, "div.cnt-raid > div.btn-auto", ""); err == nil && clicked {
							lastAutoClickAt = time.Now()
							report("[救援战斗] 点击 FULL AUTO，等待战斗结束")
							_ = r.SleepJitter(ctx, 1500*time.Millisecond, 400*time.Millisecond)
							continue
						}
					}
				}
			}

		case strings.Contains(currentURL, "#result"):
			if inRaid {
				inRaid = false
				if currentURL != lastCountedResultURL {
					lastCountedResultURL = currentURL
					succeeded++
					report(fmt.Sprintf("[救援结算] 第 %d/%d 轮成功完成", totalDone(), cfg.TargetCount))
				}
			}

			resultOKAt := time.Unix(0, lastResultContentOKUnix.Load())
			resultLoaded := !resultOKAt.Before(urlEnteredAt.Add(-2*time.Second)) && time.Since(resultOKAt) >= 450*time.Millisecond
			if !resultLoaded && stuckFor < 2500*time.Millisecond {
				if err := r.SleepJitter(ctx, 400*time.Millisecond, 150*time.Millisecond); err != nil {
					return QuestLoopResult{Succeeded: succeeded, Failed: failed, Target: cfg.TargetCount}, err
				}
				continue
			}

			if clicked, _, _, err := r.ClickAnySelector(ctx,
				SelectorTarget{Selector: "div#pop .btn-usual-ok"},
				SelectorTarget{Selector: "canvas#cjs-lp-rankup"},
				SelectorTarget{Selector: "canvas[id^='cjs-'][id*='rankup']"},
			); err == nil && clicked {
				_ = r.SleepJitter(ctx, 800*time.Millisecond, 300*time.Millisecond)
				continue
			}

			if clearingUnclaimed {
				report("[未确认] 结算领取完毕，返回未确认列表检查剩余条目")
				_ = r.CDP.Navigate(ctx, unclaimedURL)
				_ = r.SleepJitter(ctx, 1400*time.Millisecond, 400*time.Millisecond)
				continue
			}

			if totalDone() >= cfg.TargetCount {
				report(fmt.Sprintf("救援任务完成（成功 %d / 失败 %d）", succeeded, failed))
				return QuestLoopResult{Succeeded: succeeded, Failed: failed, Target: cfg.TargetCount}, nil
			}

			report("[救援结算] 返回救援列表继续下一轮")
			_ = r.CDP.Navigate(ctx, assistURL)
			_ = r.SleepJitter(ctx, 1500*time.Millisecond, 400*time.Millisecond)
			continue

		default:
			if clicked, _, _, err := r.ClickAnySelector(ctx,
				SelectorTarget{Selector: "div#pop .common-pop-error .btn-usual-ok"},
				SelectorTarget{Selector: "div#pop .btn-usual-ok"},
			); err == nil && clicked {
				_ = r.SleepJitter(ctx, 900*time.Millisecond, 300*time.Millisecond)
				continue
			}
			report("[导航] 跳转到救援列表 #quest/assist")
			_ = r.CDP.Navigate(ctx, assistURL)
			_ = r.SleepJitter(ctx, 1800*time.Millisecond, 400*time.Millisecond)
			continue
		}

		if err := r.SleepJitter(ctx, 900*time.Millisecond, 300*time.Millisecond); err != nil {
			return QuestLoopResult{Succeeded: succeeded, Failed: failed, Target: cfg.TargetCount}, err
		}
	}
}
