package workflow

import (
	"context"
	"encoding/json"
	"strings"
)

// isBattleNetworkURL reports whether u is a GBF battle or result network endpoint.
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

// isResultContentOKURL reports whether u is a GBF battle result settlement endpoint.
func isResultContentOKURL(u string) bool {
	return strings.Contains(u, "/result/content/index") || strings.Contains(u, "/resultmulti/content/index")
}

// isMeaningfulBattleWSFrame reports whether a CDP Network.webSocketFrame* event carries
// real Socket.IO raid traffic (e.g. "42[...]") rather than Engine.IO keep-alive pings ("2"/"3"/"6").
// Ignoring keep-alive frames prevents an idle dead-raid WebSocket from resetting battle stall timers forever.
func isMeaningfulBattleWSFrame(params json.RawMessage) bool {
	var p struct {
		Response struct {
			PayloadData string `json:"payloadData"`
		} `json:"response"`
	}
	if json.Unmarshal(params, &p) != nil {
		return false
	}
	payload := strings.TrimSpace(p.Response.PayloadData)
	if len(payload) <= 2 {
		return false
	}
	return strings.HasPrefix(payload, "42")
}

// checkForcePopup inspects force-modal / error-page containers and returns:
//   - "processing" for transient "Processing. Please wait." modals,
//   - "network" for client-side / transient network disconnect modals (e.g. Error Code F-001-*),
//   - "error" for fatal backend error modals (e.g. B-001-*) or error pages,
//   - "" otherwise.
func checkForcePopup(ctx context.Context, cdp CDPDriver) string {
	v, err := cdp.Eval(ctx, `(() => {
		try {
			const forcePop = document.querySelector('div#pop-force .pop-show, div#pop-force .common-pop-error');
			if (forcePop) {
				const st = window.getComputedStyle(forcePop);
				if (st && st.display !== 'none' && st.visibility !== 'hidden') {
					const txt = (forcePop.innerText || forcePop.textContent || '').toLowerCase();
					if (txt.includes('processing') || txt.includes('処理中')) {
						return 'processing';
					}
					if (txt.includes('f-001') || txt.includes('network error') && !txt.includes('b-001')) {
						return 'network';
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

// isBattleAutoOrAttacking reports whether Full Auto or an attack animation is currently active.
func isBattleAutoOrAttacking(ctx context.Context, cdp CDPDriver) bool {
	v, err := cdp.Eval(ctx, `(() => {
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

// isBattleReadyForInput reports whether the Attack button is visible and clickable in the viewport.
func isBattleReadyForInput(ctx context.Context, cdp CDPDriver) bool {
	v, err := cdp.Eval(ctx, `(() => {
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

// isPartyWiped reports whether any party-wipe / revival / cheer / wipe-tips overlay is visible,
// or all active front-line party members are knocked out with auto-attack stopped.
func isPartyWiped(ctx context.Context, cdp CDPDriver) bool {
	v, err := cdp.Eval(ctx, `(() => {
		try {
			const sels = [
				'.btn-revival',
				'div.cnt-raid .prt-tips',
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
			if (window.stage && window.stage.gGameStatus) {
				const s = window.stage.gGameStatus;
				if (!s.attacking && !s.auto_attack && s.player && Array.isArray(s.player.param) && s.player.param.length > 0) {
					const allDead = s.player.param.every(p => !p || (Number(p.hp) <= 0 && !p.alive));
					if (allDead) return true;
				}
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

// isBattleConcludedInState reports whether GBF's live battle state indicates the raid has finished.
func isBattleConcludedInState(ctx context.Context, cdp CDPDriver) bool {
	v, err := cdp.Eval(ctx, `(() => {
		try {
			const s = window.stage && window.stage.gGameStatus;
			return Boolean(s && s.finish);
		} catch (_) {
			return false;
		}
	})()`)
	if err != nil {
		return false
	}
	b, _ := v.(bool)
	return b
}

// readBattleProgressSignature extracts a compact snapshot of live GBF battle state
// (turn, attacking/lock flags, boss HP, party HP & charge bars) from window.stage.gGameStatus
// and DOM HP gauges so battle progress is detected reliably even without CDP Network packets.
func readBattleProgressSignature(ctx context.Context, cdp CDPDriver) string {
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
