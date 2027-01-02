//go:build windows

package browser

import (
	"fmt"
	"strings"
)

const subViewDefaultURL = "https://game.granbluefantasy.jp/#mypage"

// buildSubViewInitJS builds the init script injected into the secondary GBF WebView2 pane.
// It applies the same UI cleanup, zoom, brightness, context-menu suppression, and adds a
// subtle bottom-right badge in the submenu column so the user can tell left/right apart at a glance.
func buildSubViewInitJS(initZoom, initBrightness float64) string {
	if initZoom <= 0 {
		initZoom = 1.0
	}
	if initBrightness <= 0 {
		initBrightness = 1.0
	}
	tpl := `(() => {
	if (window.top !== window.self) return;

	const CLEAN_STYLE_ID = '__gbf-sub-clean-style';
	const VISUAL_STYLE_ID = '__gbf-sub-visual-style';
	const BRIGHT_ID = '__gbf-sub-bright-overlay';
	const BADGE_ID = '__gbf-sub-pane-badge';

	let subZoom = __INIT_ZOOM__;
	let subBright = __INIT_BRIGHT__;

	function clampZoom(z) {
		z = Math.round(Number(z) * 100) / 100;
		if (!isFinite(z) || z <= 0) return 1.0;
		if (z < 0.5) return 0.5;
		if (z > 2.5) return 2.5;
		return z;
	}
	function clampBright(b) {
		b = Math.round(Number(b) * 100) / 100;
		if (!isFinite(b) || b <= 0) return 1.0;
		if (b < 0.2) return 0.2;
		if (b > 1.5) return 1.5;
		return b;
	}

	function ensureSubCleanCSS() {
		if (!document.head || document.getElementById(CLEAN_STYLE_ID)) return;
		const style = document.createElement('style');
		style.id = CLEAN_STYLE_ID;
		style.type = 'text/css';
		style.textContent = `+"`"+`
			html {
				border-left: 1px solid rgba(56, 189, 248, 0.42);
				box-sizing: border-box;
			}
			._2BWqQOPyLjOBWS8uhzI9ht:nth-of-type(1),
			._3CTtyx1weTpsYWGGPfcPYc:nth-of-type(1),
			._gpf-navL:nth-of-type(1),
			#gree-ui-wrapper {
				display: none !important;
			}
			.SdEyhW_kE0xoDznTZ5Wr-:nth-of-type(2),
			#gree-game-container,
			.slide-menu {
				margin-left: 0px !important;
			}
			::-webkit-scrollbar {
				width: 0px !important;
				height: 0px !important;
			}
			img {
				-webkit-user-drag: none;
			}
			#${BADGE_ID} {
				position: fixed;
				bottom: 12px;
				z-index: 2147483645;
				width: 48px;
				height: 44px;
				border-radius: 6px;
				border: 1px solid #38bdf8;
				background: linear-gradient(180deg, #133b4a 0%, #0b222c 100%);
				color: #9beeff;
				font-family: "Segoe UI", "Microsoft YaHei", sans-serif;
				font-size: 11px;
				font-weight: 700;
				display: flex;
				flex-direction: column;
				align-items: center;
				justify-content: center;
				gap: 2px;
				cursor: pointer;
				box-shadow: 0 2px 6px rgba(0,0,0,0.45);
				user-select: none;
				box-sizing: border-box;
			}
			#${BADGE_ID}:hover {
				filter: brightness(1.18);
			}
			#${BADGE_ID} .sub {
				font-size: 9px;
				font-weight: 600;
				opacity: 0.85;
				line-height: 1;
			}
		`+"`"+`;
		document.head.appendChild(style);
	}

	function applySubVisuals() {
		if (document.head) {
			let st = document.getElementById(VISUAL_STYLE_ID);
			if (!st) {
				st = document.createElement('style');
				st.id = VISUAL_STYLE_ID;
				st.type = 'text/css';
				document.head.appendChild(st);
			}
			st.textContent = `+"`"+`
				#mobage-game-container,
				#gree-game-container,
				#${BADGE_ID} {
					zoom: ${subZoom} !important;
				}
			`+"`"+`;
		}
		if (document.body) {
			let ov = document.getElementById(BRIGHT_ID);
			if (!ov) {
				ov = document.createElement('div');
				ov.id = BRIGHT_ID;
				ov.style.cssText = 'position:fixed;top:0;left:0;right:0;bottom:0;pointer-events:none;z-index:2147483647;';
				document.body.appendChild(ov);
			}
			if (Math.abs(subBright - 1.0) < 0.001) {
				ov.style.display = 'none';
				ov.style.backdropFilter = '';
			} else {
				ov.style.display = 'block';
				ov.style.backdropFilter = 'brightness(' + subBright + ')';
			}
		}
		syncSubBadge();
	}

	function syncSubBadge() {
		if (!document.body) return;
		const nav = document.getElementById('cnt-submenu-navi-vertical');
		const navRect = nav ? nav.getBoundingClientRect() : null;
		const hasNav = !!(navRect && navRect.width > 4 && navRect.height > 4);
		let badge = document.getElementById(BADGE_ID);
		if (!badge) {
			badge = document.createElement('div');
			badge.id = BADGE_ID;
			badge.title = '当前为右侧副界面（点击收起）';
			badge.innerHTML = '<span>副界面</span><span class="sub">收起 ◀</span>';
			badge.addEventListener('click', (e) => {
				e.preventDefault();
				e.stopPropagation();
				try {
					if (window.chrome && window.chrome.webview) {
						window.chrome.webview.postMessage('__gbf_sub_close');
					}
				} catch (_) {}
			});
			document.body.appendChild(badge);
		}
		const visualBtnW = 48 * subZoom;
		if (hasNav) {
			let visualLeft = navRect.left + (navRect.width - visualBtnW) / 2;
			const maxLeft = window.innerWidth - visualBtnW - 4;
			if (visualLeft > maxLeft) visualLeft = Math.max(4, maxLeft);
			if (visualLeft < 4) visualLeft = 4;
			badge.style.left = Math.round(visualLeft / subZoom) + 'px';
			badge.style.right = 'auto';
		} else {
			badge.style.left = 'auto';
			badge.style.right = Math.round(8 / subZoom) + 'px';
		}
	}

	window.__gbfSubApplyVisuals = (z, b) => {
		if (typeof z === 'number') subZoom = clampZoom(z);
		if (typeof b === 'number') subBright = clampBright(b);
		applySubVisuals();
	};

	window.addEventListener('contextmenu', (e) => {
		e.preventDefault();
	}, true);

	window.addEventListener('wheel', (e) => {
		if (!e.ctrlKey) return;
		e.preventDefault();
		const delta = e.deltaY < 0 ? '0.05' : '-0.05';
		try {
			if (window.chrome && window.chrome.webview) {
				window.chrome.webview.postMessage('__gbf_sub_zoom:' + delta);
			}
		} catch (_) {}
	}, { passive: false });

	window.addEventListener('resize', syncSubBadge);

	function boot() {
		ensureSubCleanCSS();
		applySubVisuals();
	}
	boot();
	if (document.readyState === 'loading') {
		document.addEventListener('DOMContentLoaded', boot);
	}
	setInterval(boot, 1200);
})();`
	tpl = strings.ReplaceAll(tpl, "__INIT_ZOOM__", fmt.Sprintf("%.4f", initZoom))
	tpl = strings.ReplaceAll(tpl, "__INIT_BRIGHT__", fmt.Sprintf("%.4f", initBrightness))
	return tpl
}

// installSubView configures the secondary side-by-side GBF WebView2 pane (lazy-initialized on first open).
func (h *Host) installSubView() {
	if h.wv == nil {
		return
	}
	zoom, brightness := 1.0, 1.0
	if h.uiSettings != nil {
		s := h.uiSettings.Get()
		zoom = s.Zoom
		brightness = s.Brightness
	}
	h.wv.SubInit(buildSubViewInitJS(zoom, brightness))
	h.wv.SubSetMessageCallback(func(msg string) {
		m := strings.TrimSpace(msg)
		if m == "__gbf_sub_close" {
			h.wv.Dispatch(func() {
				h.wv.Eval("if (typeof window.__gbfCloseSubView === 'function') window.__gbfCloseSubView();")
			})
			return
		}
		if strings.HasPrefix(m, "__gbf_sub_zoom:") {
			delta := strings.TrimPrefix(m, "__gbf_sub_zoom:")
			if delta == "0.05" || delta == "-0.05" {
				h.wv.Dispatch(func() {
					h.wv.Eval("if (typeof window.__gbfStepZoom === 'function') window.__gbfStepZoom(" + delta + ");")
				})
			}
		}
	})
}

// SyncSubViewVisuals pushes updated zoom and brightness values into the secondary GBF pane.
func (h *Host) SyncSubViewVisuals(zoom, brightness float64) {
	if h.wv == nil {
		return
	}
	js := fmt.Sprintf("if (typeof window.__gbfSubApplyVisuals === 'function') window.__gbfSubApplyVisuals(%.4f, %.4f);", zoom, brightness)
	h.wv.Dispatch(func() {
		h.wv.SubEval(js)
	})
}

// SubViewAction performs a bookmark navigation or history action on the secondary GBF pane
// without disturbing the main GBF automation pane on the left.
func (h *Host) SubViewAction(action, targetURL string) {
	if h.wv == nil {
		return
	}
	act := strings.TrimSpace(action)
	u := strings.TrimSpace(targetURL)
	h.wv.Dispatch(func() {
		switch act {
		case "navigate":
			if u != "" {
				h.wv.SubNavigate(u)
			}
		case "reload":
			h.wv.SubEval("location.reload();")
		case "back":
			h.wv.SubEval("history.back();")
		case "forward":
			h.wv.SubEval("history.forward();")
		case "back&forward":
			h.wv.SubEval("history.back(); setTimeout(() => history.forward(), 100);")
		}
	})
}
