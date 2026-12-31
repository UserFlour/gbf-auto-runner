package browser

import (
	"encoding/json"
	"fmt"
)

const gbfInitJS = `(() => {
	if (window.top !== window.self) return;

	const DRAWER_HOST_ID = '__gbf-auto-drawer-host';
	const TOOL_BTN_ID = '__gbf-tool-entry-btn';
	const TAROU_BTN_ID = '__gbf-tarou-entry-btn';
	const SUB_BTN_ID = '__gbf-sub-entry-btn';
	const FALLBACK_BTN_ID = '__gbf-tool-fallback-btn';
	const TAROU_FALLBACK_BTN_ID = '__gbf-tarou-fallback-btn';
	const SUB_FALLBACK_BTN_ID = '__gbf-sub-fallback-btn';
	const TAROU_BG_FRAME_ID = '__gbf-tarou-bg-frame';
	const TAROU_MODAL_ID = '__gbf-tarou-modal-host';
	const DRAWER_MODE_KEY = '__gbf_drawer_mode';
	const STYLE_ID = '__gbf-auto-clean-style';
	const ZOOM_STYLE_ID = '__gbf-auto-zoom-style';
	const BRIGHT_OVERLAY_ID = '__gbf-auto-bright-overlay';
	const LAST_QUEST_KEY = '__gbf_auto_last_quest_url';
	const PANEL_WIDTH = 360;
	const SUB_PANEL_WIDTH = 386;

	let debugActive = false;
	let drawerOpen = false;
	let drawerMode = 'tool'; // 'tool' | 'tarou' | 'sub'
	try {
		const savedMode = sessionStorage.getItem(DRAWER_MODE_KEY);
		if (savedMode === 'tarou' || savedMode === 'tool' || savedMode === 'sub') drawerMode = savedMode;
	} catch (_) {}
	let tarouEndpoints = null;
	let pageCaptureTimer = null;
	let currentZoom = 1.0;
	let currentBrightness = 1.0;
	let notifyCfg = {
		notifyEnabled: false,
		notifySound: true,
		notifyToast: true,
		notifyBringFront: false
	};
	let uiSaveTimer = null;
	let zoomUISync = null;
	let brightnessUISync = null;
	let notifyUISync = null;
	let drawerUISync = null;
	let debugUISync = null;

	// 1. 界面精简 + 禁止拖拽图片（零顶栏，100% 保留原生 GBF 竖屏布局与底部固定栏）
	function ensureCleanCSS() {
		if (!document.head || document.getElementById(STYLE_ID)) return;
		const style = document.createElement('style');
		style.id = STYLE_ID;
		style.type = 'text/css';
		style.textContent = ` + "`" + `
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
			/* 固定在 GBF 右侧垂直导航栏列最底部的【工具】按钮（随窗口高度拉伸自动贴底） */
			#${TOOL_BTN_ID} {
				position: fixed;
				bottom: 12px;
				z-index: 2147483645;
				width: 48px;
				height: 44px;
				border-radius: 6px;
				border: 1px solid #d4af37;
				background: linear-gradient(180deg, #273752 0%, #162033 100%);
				color: #f6e7b8;
				font-family: "Segoe UI", "Microsoft YaHei", sans-serif;
				font-size: 12px;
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
			#${TOOL_BTN_ID}:hover {
				filter: brightness(1.18);
			}
			#${TOOL_BTN_ID}.open {
				border-color: #58a6ff;
				background: linear-gradient(180deg, #1f6feb 0%, #123c7a 100%);
				color: #ffffff;
			}
			#${TOOL_BTN_ID} .dot {
				width: 6px;
				height: 6px;
				border-radius: 50%;
				background: #6e7681;
			}
			#${TOOL_BTN_ID}.running .dot { background: #3fb950; box-shadow: 0 0 6px #3fb950; }
			#${TOOL_BTN_ID}.debugging .dot { background: #f85149; box-shadow: 0 0 6px #f85149; }

			/* 位于【工具】按钮正上方的【太郎】入口按钮 */
			#${TAROU_BTN_ID} {
				position: fixed;
				bottom: 62px;
				z-index: 2147483645;
				width: 48px;
				height: 44px;
				border-radius: 6px;
				border: 1px solid #d29922;
				background: linear-gradient(180deg, #3b2a1a 0%, #22170e 100%);
				color: #ffd88a;
				font-family: "Segoe UI", "Microsoft YaHei", sans-serif;
				font-size: 12px;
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
			#${TAROU_BTN_ID}:hover {
				filter: brightness(1.18);
			}
			#${TAROU_BTN_ID}.open {
				border-color: #f0883e;
				background: linear-gradient(180deg, #bd561d 0%, #7a320d 100%);
				color: #ffffff;
			}
			#${TAROU_BTN_ID} .sub {
				font-size: 9px;
				font-weight: 600;
				opacity: 0.85;
				line-height: 1;
			}

			/* 位于【太郎】按钮正上方的【副界面】双开入口按钮 */
			#${SUB_BTN_ID} {
				position: fixed;
				bottom: 112px;
				z-index: 2147483645;
				width: 48px;
				height: 44px;
				border-radius: 6px;
				border: 1px solid #2ea0a8;
				background: linear-gradient(180deg, #133442 0%, #0c202a 100%);
				color: #8ef0f5;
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
			#${SUB_BTN_ID}:hover {
				filter: brightness(1.18);
			}
			#${SUB_BTN_ID}.open {
				border-color: #56d4dd;
				background: linear-gradient(180deg, #1b7f8c 0%, #0f4e59 100%);
				color: #ffffff;
			}
			#${SUB_BTN_ID} .sub {
				font-size: 9px;
				font-weight: 600;
				opacity: 0.85;
				line-height: 1;
			}

			/* 非游戏页（如登录页）没有 cnt-submenu-navi-vertical 时的右下角兜底入口 */
			#${FALLBACK_BTN_ID}, #${TAROU_FALLBACK_BTN_ID}, #${SUB_FALLBACK_BTN_ID} {
				position: fixed;
				bottom: 12px;
				right: 8px;
				z-index: 2147483645;
				padding: 4px 10px;
				border-radius: 6px;
				border: 1px solid #d4af37;
				background: rgba(22, 32, 51, 0.94);
				color: #f6e7b8;
				font-family: "Segoe UI", "Microsoft YaHei", sans-serif;
				font-size: 12px;
				font-weight: 700;
				cursor: pointer;
				user-select: none;
				box-shadow: 0 2px 8px rgba(0,0,0,0.45);
			}
			#${TAROU_FALLBACK_BTN_ID} {
				bottom: 44px;
				border-color: #d29922;
				background: rgba(45, 29, 16, 0.94);
				color: #ffd88a;
			}
			#${SUB_FALLBACK_BTN_ID} {
				bottom: 76px;
				border-color: #2ea0a8;
				background: rgba(14, 44, 56, 0.94);
				color: #8ef0f5;
			}
		` + "`" + `;
		document.head.appendChild(style);
	}

	// 2. 页面缩放与亮度控制（持久化到 Go 端）
	function clampZoom(z) {
		z = Math.round(Number(z) * 100) / 100;
		if (!isFinite(z) || z <= 0) return 1.0;
		if (z < 0.5) return 0.5;
		if (z > 2.5) return 2.5;
		return z;
	}

	function clampBrightness(b) {
		b = Math.round(Number(b) * 100) / 100;
		if (!isFinite(b) || b <= 0) return 1.0;
		if (b < 0.2) return 0.2;
		if (b > 1.5) return 1.5;
		return b;
	}

	function getPanelCSSWidth(mode) {
		return (mode || drawerMode) === 'sub' ? SUB_PANEL_WIDTH : PANEL_WIDTH;
	}

	function getScaledPanelWidth(mode) {
		return Math.round(getPanelCSSWidth(mode) * currentZoom);
	}

	function applyVisualCSS() {
		if (!document.head) return;
		let style = document.getElementById(ZOOM_STYLE_ID);
		if (!style) {
			style = document.createElement('style');
			style.id = ZOOM_STYLE_ID;
			style.type = 'text/css';
			document.head.appendChild(style);
		}
		style.textContent = ` + "`" + `
			#mobage-game-container,
			#gree-game-container,
			#${DRAWER_HOST_ID},
			#${TOOL_BTN_ID},
			#${TAROU_BTN_ID},
			#${SUB_BTN_ID},
			#${FALLBACK_BTN_ID},
			#${TAROU_FALLBACK_BTN_ID},
			#${SUB_FALLBACK_BTN_ID} {
				zoom: ${currentZoom} !important;
			}
		` + "`" + `;

		// 亮度遮罩覆盖整个窗口（包含左侧游戏画面与右侧工具侧边栏），pointer-events:none 不影响交互
		if (document.body) {
			let overlay = document.getElementById(BRIGHT_OVERLAY_ID);
			if (!overlay) {
				overlay = document.createElement('div');
				overlay.id = BRIGHT_OVERLAY_ID;
				overlay.style.cssText = 'position:fixed;top:0;left:0;right:0;bottom:0;pointer-events:none;z-index:2147483647;';
				document.body.appendChild(overlay);
			}
			overlay.style.right = '0px';
			if (Math.abs(currentBrightness - 1.0) < 0.001) {
				overlay.style.display = 'none';
				overlay.style.backdropFilter = '';
			} else {
				overlay.style.display = 'block';
				overlay.style.backdropFilter = 'brightness(' + currentBrightness + ')';
			}
		}
	}

	function buildUISettingsPayload() {
		return JSON.stringify({
			zoom: currentZoom,
			brightness: currentBrightness,
			notifyEnabled: !!notifyCfg.notifyEnabled,
			notifySound: !!notifyCfg.notifySound,
			notifyToast: !!notifyCfg.notifyToast,
			notifyBringFront: !!notifyCfg.notifyBringFront
		});
	}

	function persistUISettings() {
		if (typeof window.__gbfUISettingsSave !== 'function') return;
		clearTimeout(uiSaveTimer);
		uiSaveTimer = setTimeout(() => {
			window.__gbfUISettingsSave(buildUISettingsPayload()).catch(() => {});
		}, 150);
	}

	function syncBookmarkLayout() {
		if (typeof window.__gbfBookmarkLayout === 'function') {
			window.__gbfBookmarkLayout({
				drawerOpen: drawerOpen,
				drawerMode: drawerMode,
				scaledPanelWidth: getScaledPanelWidth(),
				zoom: currentZoom
			});
		}
	}

	window.__gbfGetLayoutState = () => ({
		drawerOpen: drawerOpen,
		drawerMode: drawerMode,
		scaledPanelWidth: getScaledPanelWidth(),
		zoom: currentZoom
	});

	function setZoom(z, persist) {
		currentZoom = clampZoom(z);
		applyVisualCSS();
		if (drawerOpen) {
			const sw = getScaledPanelWidth();
			if (typeof window.__gbfDrawerResize === 'function') {
				window.__gbfDrawerResize(sw, window.devicePixelRatio || 1).catch(() => {});
			}
		}
		if (typeof window.__gbfSubViewVisuals === 'function') {
			window.__gbfSubViewVisuals(currentZoom, currentBrightness).catch(() => {});
		}
		syncBookmarkLayout();
		syncToolEntryButton();
		if (typeof zoomUISync === 'function') zoomUISync(currentZoom);
		if (persist) persistUISettings();
	}

	function setBrightness(b, persist) {
		currentBrightness = clampBrightness(b);
		applyVisualCSS();
		if (typeof window.__gbfSubViewVisuals === 'function') {
			window.__gbfSubViewVisuals(currentZoom, currentBrightness).catch(() => {});
		}
		if (typeof brightnessUISync === 'function') brightnessUISync(currentBrightness);
		if (persist) persistUISettings();
	}

	function loadSavedUISettings() {
		if (typeof window.__gbfUISettingsLoad !== 'function') return;
		window.__gbfUISettingsLoad().then((raw) => {
			if (!raw) return;
			const cfg = JSON.parse(raw);
			if (cfg && typeof cfg.zoom === 'number') setZoom(cfg.zoom, false);
			if (cfg && typeof cfg.brightness === 'number') setBrightness(cfg.brightness, false);
			if (cfg) {
				if (typeof cfg.notifyEnabled === 'boolean') notifyCfg.notifyEnabled = cfg.notifyEnabled;
				if (typeof cfg.notifySound === 'boolean') notifyCfg.notifySound = cfg.notifySound;
				if (typeof cfg.notifyToast === 'boolean') notifyCfg.notifyToast = cfg.notifyToast;
				if (typeof cfg.notifyBringFront === 'boolean') notifyCfg.notifyBringFront = cfg.notifyBringFront;
				if (typeof notifyUISync === 'function') notifyUISync(notifyCfg);
			}
		}).catch(() => {});
	}

	// Ctrl + 鼠标滚轮缩放
	window.addEventListener('wheel', (e) => {
		if (!e.ctrlKey) return;
		e.preventDefault();
		const delta = e.deltaY < 0 ? 0.05 : -0.05;
		setZoom(currentZoom + delta, true);
	}, { passive: false });

	// 3. 自动记录上次副本选召唤 URL
	function isSupporterHash(hash) {
		if (!hash) return false;
		return hash.includes('#quest/supporter/') ||
			(hash.includes('#event/sequenceraid') && hash.includes('/supporter')) ||
			hash.includes('#replicard/supporter/');
	}

	function recordQuestURL() {
		if (isSupporterHash(location.hash)) {
			try { localStorage.setItem(LAST_QUEST_KEY, location.href); } catch (_) {}
		}
	}

	// 4. Debug 模式采集工具（页面快照 + 点击路径）
	function isOurOverlay(el) {
		if (!el || !el.closest) return false;
		return !!el.closest('#' + DRAWER_HOST_ID + ', #' + TOOL_BTN_ID + ', #' + TAROU_BTN_ID + ', #' + SUB_BTN_ID + ', #' + FALLBACK_BTN_ID + ', #' + TAROU_FALLBACK_BTN_ID + ', #' + SUB_FALLBACK_BTN_ID + ', #' + TAROU_MODAL_ID + ', #__gbf-bm-dock-host');
	}

	function buildSelectorPath(el) {
		const parts = [];
		let cur = el;
		for (let depth = 0; cur && cur.nodeType === 1 && depth < 5; depth++) {
			let seg = cur.tagName.toLowerCase();
			if (cur.id) {
				seg += '#' + cur.id;
				parts.unshift(seg);
				break;
			}
			if (typeof cur.className === 'string' && cur.className.trim()) {
				const cls = cur.className.trim().split(/\s+/).slice(0, 3).join('.');
				seg += '.' + cls;
			}
			parts.unshift(seg);
			cur = cur.parentElement;
		}
		return parts.join(' > ');
	}

	function collectVisibleButtons() {
		const buttons = [];
		const nodes = document.querySelectorAll("button, a, [class*='btn-'], [class*='lis-'], [onclick], input[type='button'], input[type='submit']");
		for (const el of nodes) {
			if (isOurOverlay(el)) continue;
			const style = window.getComputedStyle(el);
			if (!style || style.display === 'none' || style.visibility === 'hidden' || parseFloat(style.opacity) === 0) continue;
			const rect = el.getBoundingClientRect();
			if (rect.width < 2 || rect.height < 2) continue;
			buttons.push({
				found: true,
				visible: true,
				x: Math.round(rect.left),
				y: Math.round(rect.top),
				width: Math.round(rect.width),
				height: Math.round(rect.height),
				text: (el.innerText || el.textContent || '').trim().replace(/\s+/g, ' ').slice(0, 60),
				tag: el.tagName.toLowerCase(),
				className: typeof el.className === 'string' ? el.className.trim() : '',
				id: el.id || ''
			});
			if (buttons.length >= 80) break;
		}
		return buttons;
	}

	function sendPageSnapshot(reason) {
		if (!debugActive || typeof window.__gbfDebugPage !== 'function') return;
		try {
			const payload = JSON.stringify({
				reason: reason || 'nav',
				url: window.location.href,
				title: document.title || '',
				html: document.documentElement ? document.documentElement.outerHTML : '',
				buttons: collectVisibleButtons()
			});
			window.__gbfDebugPage(payload).catch(() => {});
		} catch (_) {}
	}

	function schedulePageSnapshot(reason, delayMs) {
		if (!debugActive) return;
		clearTimeout(pageCaptureTimer);
		pageCaptureTimer = setTimeout(() => sendPageSnapshot(reason), delayMs);
	}

	window.addEventListener('hashchange', () => {
		recordQuestURL();
		schedulePageSnapshot('hashchange', 700);
	});
	recordQuestURL();

	document.addEventListener('click', (e) => {
		if (!debugActive || typeof window.__gbfDebugClick !== 'function') return;
		const target = e.target;
		if (!target || target.nodeType !== 1 || isOurOverlay(target)) return;
		try {
			const payload = JSON.stringify({
				url: window.location.href,
				tag: target.tagName.toLowerCase(),
				id: target.id || '',
				className: typeof target.className === 'string' ? target.className.trim() : '',
				selector: buildSelectorPath(target),
				text: (target.innerText || target.textContent || '').trim().replace(/\s+/g, ' ').slice(0, 80),
				x: Math.round(e.clientX),
				y: Math.round(e.clientY)
			});
			window.__gbfDebugClick(payload).catch(() => {});
		} catch (_) {}
	}, true);

	// 5. 细节优化
	window.addEventListener('blur', (e) => {
		const h = location.hash || '';
		const isStory =
			h.includes('#archive/story/play_view/') ||
			h.includes('#archive/story/play_view_event/') ||
			h.includes('/scene') ||
			!!document.querySelector('.pop-event-installment') ||
			(h.includes('#archive/detail_npc/') && !!document.querySelector('.prt-scene-comment'));
		if (isStory) {
			e.preventDefault();
			e.stopImmediatePropagation();
		}
	}, true);

	document.addEventListener('focusin', (e) => {
		const target = e.target;
		if (target && target.matches && target.matches('input.frm-room-key, input.frm-battle-key')) {
			try { target.select(); } catch (_) {}
		}
	});

	document.addEventListener('mousedown', (e) => {
		const target = e.target;
		if (target && typeof target.className === 'string' && target.className.includes('prt-skip-special-stage')) {
			e.preventDefault();
			e.stopImmediatePropagation();
		}
	}, true);

	document.addEventListener('contextmenu', (e) => {
		const target = e.target;
		if (target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA')) return;
		e.preventDefault();
	}, true);

	// 5b. 太郎（Tarou）本地数据桥接：捕获 GBF 页面 jQuery Ajax 数据并推送到本地解析器
	let tarouAjaxHooked = false;
	function ensureTarouAjaxHook() {
		if (tarouAjaxHooked) return;
		const jq = window.jQuery || window.$;
		if (!jq || !jq(document) || typeof jq(document).ajaxSuccess !== 'function') return;
		tarouAjaxHooked = true;
		jq(document).ajaxSuccess((_ev, _xhr, settings, data) => {
			try {
				if (!settings || typeof settings.url !== 'string') return;
				const url = new URL(settings.url, location.href).href;
				const requestData = typeof settings.data === 'string'
					? settings.data
					: (settings.data == null ? null : JSON.stringify(settings.data));
				const payload = JSON.stringify({
					url: url,
					requestData: requestData,
					responseData: data
				});
				if (tarouEndpoints && tarouEndpoints.baseUrl) {
					fetch(tarouEndpoints.baseUrl + '/__tarou_local/ingest', {
						method: 'POST',
						headers: { 'Content-Type': 'application/json' },
						body: payload
					}).catch(() => {});
				} else if (typeof window.__gbfTarouAjax === 'function') {
					window.__gbfTarouAjax(payload).catch(() => {});
				}
			} catch (_) {}
		});
	}
	setInterval(ensureTarouAjaxHook, 500);
	ensureTarouAjaxHook();

	// 接收太郎 iframe 的导航、弹窗与通知消息
	function closeTarouModal() {
		const m = document.getElementById(TAROU_MODAL_ID);
		if (m) m.remove();
	}

	function openTarouPopupModal(popupUrl, prefW, prefH) {
		closeTarouModal();
		if (!document.body || !popupUrl) return;
		const wrap = document.createElement('div');
		wrap.id = TAROU_MODAL_ID;
		wrap.style.cssText = 'position:fixed;inset:0;z-index:2147483646;background:rgba(0,0,0,0.62);display:flex;align-items:center;justify-content:center;padding:12px;';

		const box = document.createElement('div');
		const w = Math.min(Math.max(Number(prefW) || 680, 340), Math.max(340, window.innerWidth - 24));
		const h = Math.min(Math.max(Number(prefH) || 580, 360), Math.max(360, window.innerHeight - 24));
		box.style.cssText = 'width:' + w + 'px;height:' + h + 'px;max-width:calc(100vw - 20px);max-height:calc(100vh - 20px);background:#181a20;border:1px solid rgba(255,255,255,0.2);border-radius:8px;box-shadow:0 12px 36px rgba(0,0,0,0.65);display:flex;flex-direction:column;overflow:hidden;';

		const bar = document.createElement('div');
		bar.style.cssText = 'height:32px;padding:0 10px;background:#21262d;border-bottom:1px solid rgba(255,255,255,0.12);display:flex;align-items:center;justify-content:space-between;color:#e6edf3;font-family:"Segoe UI","Microsoft YaHei",sans-serif;font-size:12px;font-weight:700;user-select:none;';
		const viewTag = (popupUrl.split('?')[1] || '').trim();
		const titleMap = {
			Settings: '太郎 · 设置',
			UserInfo: '太郎 · 玩家信息与本地讨伐统计',
			Help: '太郎 · 帮助说明',
			ExportRecord: '太郎 · 战斗详情与操作轴',
			NpcDetail: '太郎 · 角色详情',
			BuildCompare: '太郎 · 编成配置对比',
			GachaRecord: '太郎 · 抽卡记录',
			ArtifactRule: '太郎 · 神器规则',
			ArtifactBox: '太郎 · 神器盒',
			DungeonMap: '太郎 · 沙盒肉鸽地图',
			RewardList: '太郎 · 奖励列表'
		};
		const titleSpan = document.createElement('span');
		titleSpan.textContent = titleMap[viewTag] || '太郎详情窗口';

		const closeBtn = document.createElement('button');
		closeBtn.textContent = '关闭 ✕';
		closeBtn.style.cssText = 'padding:2px 8px;border-radius:4px;border:1px solid rgba(255,255,255,0.18);background:#30363d;color:#e6edf3;font-size:11px;cursor:pointer;';
		closeBtn.addEventListener('click', closeTarouModal);

		bar.appendChild(titleSpan);
		bar.appendChild(closeBtn);

		const frame = document.createElement('iframe');
		frame.src = popupUrl;
		frame.style.cssText = 'flex:1;width:100%;border:0;background:#141414;';

		box.appendChild(bar);
		box.appendChild(frame);
		wrap.appendChild(box);
		wrap.addEventListener('click', (ev) => {
			if (ev.target === wrap) closeTarouModal();
		});
		document.body.appendChild(wrap);
	}

	window.addEventListener('message', (ev) => {
		const msg = ev.data;
		if (!msg || typeof msg !== 'object' || !msg.__tarouAction) return;
		if (msg.__tarouAction === 'navigateGbf' && typeof msg.url === 'string') {
			const u = msg.url.trim();
			if (!u) return;
			if (u.startsWith('/#')) {
				location.href = 'https://game.granbluefantasy.jp' + u;
			} else if (u.startsWith('#')) {
				location.href = 'https://game.granbluefantasy.jp/' + u;
			} else if (u.includes('granbluefantasy.jp')) {
				location.href = u;
			}
		} else if (msg.__tarouAction === 'openPopup' && typeof msg.url === 'string') {
			openTarouPopupModal(msg.url, msg.width, msg.height);
		}
	});

	// 6. 侧边栏开关（自动向右扩展/收起 WebView2 窗口，支持【工具】【太郎】【副界面】三模式无缝切换）
	let drawerModeSync = null;
	function setDrawerMode(mode) {
		drawerMode = (mode === 'tarou' || mode === 'sub') ? mode : 'tool';
		try { sessionStorage.setItem(DRAWER_MODE_KEY, drawerMode); } catch (_) {}
		if (typeof drawerModeSync === 'function') drawerModeSync(drawerMode);
		syncBookmarkLayout();
		syncToolEntryButton();
	}

	async function toggleDrawer(forceState) {
		const target = typeof forceState === 'boolean' ? forceState : !drawerOpen;
		const isSub = target && drawerMode === 'sub';
		if (typeof window.__gbfDrawerSet === 'function') {
			try {
				const res = await window.__gbfDrawerSet(target, getScaledPanelWidth(), window.devicePixelRatio || 1, isSub);
				drawerOpen = !!res;
			} catch (_) {
				drawerOpen = target;
			}
		} else {
			drawerOpen = target;
		}
		applyVisualCSS();
		if (typeof drawerUISync === 'function') drawerUISync(drawerOpen);
	}

	async function toggleDrawerByMode(mode) {
		if (drawerOpen) {
			if (drawerMode === mode) {
				await toggleDrawer(false);
			} else {
				setDrawerMode(mode);
				// Sync Go window width and native sub-view visibility seamlessly (keeps sub-view alive when switching to tool/tarou).
				await toggleDrawer(true);
			}
		} else {
			setDrawerMode(mode);
			await toggleDrawer(true);
		}
	}

	window.__gbfCloseSubView = () => {
		if (drawerOpen && drawerMode === 'sub') {
			toggleDrawer(false);
		}
	};

	window.__gbfStepZoom = (delta) => {
		if (typeof delta === 'number' && isFinite(delta)) {
			setZoom(currentZoom + delta, true);
		}
	};

	function syncToolEntryButton(isRunning) {
		if (!document.body) return;
		const nav = document.getElementById('cnt-submenu-navi-vertical');
		const fallback = document.getElementById(FALLBACK_BTN_ID);
		const tarouFb = document.getElementById(TAROU_FALLBACK_BTN_ID);
		const subFb = document.getElementById(SUB_FALLBACK_BTN_ID);
		const navRect = nav ? nav.getBoundingClientRect() : null;
		const hasVisibleNav = !!(navRect && navRect.width > 4 && navRect.height > 4);
		const scaledPanelW = getScaledPanelWidth();
		const overlayPanelW = (drawerOpen && drawerMode !== 'sub') ? scaledPanelW : 0;

		if (hasVisibleNav) {
			if (fallback) fallback.remove();
			if (tarouFb) tarouFb.remove();
			if (subFb) subFb.remove();

			let subBtn = document.getElementById(SUB_BTN_ID);
			if (!subBtn) {
				subBtn = document.createElement('div');
				subBtn.id = SUB_BTN_ID;
				subBtn.title = '展开 / 收起右侧 GBF 副界面（展开时点击书签将跳转副界面）';
				subBtn.innerHTML = '<span>副界面</span><span class="sub">双开</span>';
				subBtn.addEventListener('click', (e) => {
					e.preventDefault();
					e.stopPropagation();
					toggleDrawerByMode('sub');
				});
				document.body.appendChild(subBtn);
			}

			let tarouBtn = document.getElementById(TAROU_BTN_ID);
			if (!tarouBtn) {
				tarouBtn = document.createElement('div');
				tarouBtn.id = TAROU_BTN_ID;
				tarouBtn.title = '展开 / 收起太郎助手（本地游客统计）';
				tarouBtn.innerHTML = '<span>太郎</span><span class="sub">统计</span>';
				tarouBtn.addEventListener('click', (e) => {
					e.preventDefault();
					e.stopPropagation();
					toggleDrawerByMode('tarou');
				});
				document.body.appendChild(tarouBtn);
			}

			let btn = document.getElementById(TOOL_BTN_ID);
			if (!btn) {
				btn = document.createElement('div');
				btn.id = TOOL_BTN_ID;
				btn.title = '展开 / 收起右侧自动化工具栏';
				btn.innerHTML = '<span>工具</span><span class="dot"></span>';
				btn.addEventListener('click', (e) => {
					e.preventDefault();
					e.stopPropagation();
					toggleDrawerByMode('tool');
				});
				document.body.appendChild(btn);
			}
			// 水平居中对齐到 cnt-submenu-navi-vertical 所在列（考虑按钮自身 zoom 缩放），垂直贴合窗口最底部
			const visualBtnW = 48 * currentZoom;
			const maxVisualLeft = (window.innerWidth - overlayPanelW) - visualBtnW - 4;
			let visualLeft = navRect.left + (navRect.width - visualBtnW) / 2;
			if (visualLeft > maxVisualLeft) visualLeft = Math.max(4, maxVisualLeft);
			if (visualLeft < 4) visualLeft = 4;
			const leftPx = Math.round(visualLeft / currentZoom) + 'px';

			subBtn.style.left = leftPx;
			subBtn.classList.toggle('open', drawerOpen && drawerMode === 'sub');

			tarouBtn.style.left = leftPx;
			tarouBtn.classList.toggle('open', drawerOpen && drawerMode === 'tarou');

			btn.style.left = leftPx;
			btn.classList.toggle('open', drawerOpen && drawerMode === 'tool');
			if (typeof isRunning === 'boolean') {
				btn.classList.toggle('running', isRunning);
			}
			btn.classList.toggle('debugging', debugActive);
		} else {
			const oldBtn = document.getElementById(TOOL_BTN_ID);
			if (oldBtn) oldBtn.remove();
			const oldTarou = document.getElementById(TAROU_BTN_ID);
			if (oldTarou) oldTarou.remove();
			const oldSub = document.getElementById(SUB_BTN_ID);
			if (oldSub) oldSub.remove();

			if (!subFb) {
				const sfb = document.createElement('div');
				sfb.id = SUB_FALLBACK_BTN_ID;
				sfb.textContent = '【副界面】';
				sfb.addEventListener('click', (e) => {
					e.preventDefault();
					e.stopPropagation();
					toggleDrawerByMode('sub');
				});
				document.body.appendChild(sfb);
			}
			if (!tarouFb) {
				const tfb = document.createElement('div');
				tfb.id = TAROU_FALLBACK_BTN_ID;
				tfb.textContent = '【太郎】';
				tfb.addEventListener('click', (e) => {
					e.preventDefault();
					e.stopPropagation();
					toggleDrawerByMode('tarou');
				});
				document.body.appendChild(tfb);
			}
			if (!fallback) {
				const fb = document.createElement('div');
				fb.id = FALLBACK_BTN_ID;
				fb.textContent = '【工具】';
				fb.addEventListener('click', (e) => {
					e.preventDefault();
					e.stopPropagation();
					toggleDrawerByMode('tool');
				});
				document.body.appendChild(fb);
			}
			const rightPx = Math.round((overlayPanelW + 8) / currentZoom) + 'px';
			const fbNow = document.getElementById(FALLBACK_BTN_ID);
			if (fbNow) fbNow.style.right = rightPx;
			const tfbNow = document.getElementById(TAROU_FALLBACK_BTN_ID);
			if (tfbNow) tfbNow.style.right = rightPx;
			const sfbNow = document.getElementById(SUB_FALLBACK_BTN_ID);
			if (sfbNow) sfbNow.style.right = rightPx;
		}
	}

	window.addEventListener('resize', () => syncToolEntryButton());

	// 7. 构建右侧 340px 工具侧边栏（Shadow DOM 隔离）
	function ensureDrawer() {
		ensureCleanCSS();
		applyVisualCSS();
		syncToolEntryButton();

		if (!document.body || document.getElementById(DRAWER_HOST_ID)) return;

		const host = document.createElement('div');
		host.id = DRAWER_HOST_ID;
		host.style.cssText = 'position:fixed;top:0;right:0;bottom:0;width:' + PANEL_WIDTH + 'px;z-index:2147483646;display:none;pointer-events:auto;';

		const shadow = host.attachShadow({ mode: 'open' });
		shadow.innerHTML = ` + "`" + `
			<style>
				* { box-sizing: border-box; }
				.passthrough, .passthrough * { pointer-events: none !important; }
				.panel {
					width: ${PANEL_WIDTH}px;
					height: 100%;
					background: #141820;
					border-left: 1px solid rgba(255,255,255,0.16);
					color: #e6edf3;
					font-family: "Segoe UI", "Microsoft YaHei", sans-serif;
					font-size: 12px;
					display: flex;
					flex-direction: column;
					user-select: none;
				}
				.header {
					display: flex;
					align-items: center;
					justify-content: space-between;
					padding: 10px 12px;
					background: #1b212d;
					border-bottom: 1px solid rgba(255,255,255,0.12);
				}
				.title {
					font-size: 13px;
					font-weight: 700;
					color: #f6e7b8;
				}
				.body {
					flex: 1;
					overflow-y: auto;
					padding: 10px;
					display: flex;
					flex-direction: column;
					gap: 10px;
				}
				.card {
					background: #1b212d;
					border: 1px solid rgba(255,255,255,0.1);
					border-radius: 7px;
					padding: 10px;
				}
				.card-title {
					font-size: 12px;
					font-weight: 700;
					color: #9ecbff;
					margin-bottom: 8px;
					display: flex;
					align-items: center;
					justify-content: space-between;
				}
				.btn {
					appearance: none;
					border: 1px solid rgba(255,255,255,0.18);
					background: #2d333b;
					color: #e6edf3;
					border-radius: 5px;
					padding: 5px 10px;
					font-size: 12px;
					font-weight: 600;
					cursor: pointer;
				}
				.btn:hover { filter: brightness(1.12); }
				.btn:active { transform: translateY(1px); }
				.btn-sm { padding: 2px 8px; font-size: 11px; }
				.run-btn-group {
					display: grid;
					grid-template-columns: 1fr 1fr;
					gap: 8px;
					margin-bottom: 10px;
				}
				.assist-field {
					display: flex;
					align-items: center;
					justify-content: space-between;
					gap: 8px;
					padding: 7px 0;
					border-bottom: 1px solid rgba(255,255,255,0.06);
				}
				.assist-field:last-child { border-bottom: none; }
				.assist-field label { color: #c9d1d9; font-size: 12px; }
				.assist-select {
					height: 24px;
					padding: 0 6px;
					border: 1px solid #444c56;
					background: #0d1117;
					color: #e6edf3;
					border-radius: 4px;
					font-size: 12px;
				}
				.mode-opt {
					display: flex;
					align-items: flex-start;
					gap: 7px;
					padding: 7px 8px;
					margin-top: 6px;
					background: #11151d;
					border: 1px solid rgba(255,255,255,0.08);
					border-radius: 6px;
					cursor: pointer;
				}
				.mode-opt:hover { border-color: rgba(163,113,247,0.45); }
				.mode-opt input[type="radio"] { margin-top: 2px; accent-color: #a371f7; cursor: pointer; }
				.mode-opt-title { font-weight: 600; color: #f0f6fc; font-size: 12px; }
				.mode-opt-desc { font-size: 11px; color: #8b949e; margin-top: 2px; }
				.btn-run-off {
					width: 100%;
					padding: 8px 6px;
					border-color: rgba(139,148,158,0.6);
					background: #30363d;
					font-size: 12px;
				}
				.btn-run-on {
					width: 100%;
					padding: 8px 6px;
					border-color: rgba(63,185,80,0.85);
					background: #238636;
					color: #fff;
					font-size: 12px;
				}
				.btn-debug-off {
					width: 100%;
					border-color: rgba(88,166,255,0.6);
					background: #1f6feb;
					color: #fff;
				}
				.btn-debug-on {
					width: 100%;
					border-color: rgba(248,81,73,0.85);
					background: #da3633;
					color: #fff;
				}
				.task-row {
					display: flex;
					flex-direction: column;
					gap: 6px;
					padding: 7px 7px 7px 5px;
					margin-bottom: 6px;
					background: linear-gradient(180deg, #1b2230 0%, #151a25 100%);
					border: 1px solid rgba(255,255,255,0.09);
					border-radius: 6px;
					transition: border-color 0.15s, background 0.15s, transform 0.15s;
				}
				.task-row:hover {
					border-color: rgba(88,166,255,0.35);
				}
				.task-row.dragging, .folder-card.dragging {
					opacity: 0.45;
				}
				.task-row.drop-before {
					border-top: 2px solid #58a6ff;
				}
				.drag-handle {
					display: inline-flex;
					align-items: center;
					justify-content: center;
					width: 16px;
					height: 22px;
					color: #6e7681;
					font-size: 13px;
					letter-spacing: -2px;
					cursor: grab;
					flex-shrink: 0;
					border-radius: 3px;
				}
				.drag-handle:hover {
					color: #c9d1d9;
					background: rgba(255,255,255,0.07);
				}
				.drag-handle:active { cursor: grabbing; }
				.task-main {
					display: flex;
					align-items: center;
					justify-content: space-between;
					gap: 5px;
				}
				.task-left {
					display: flex;
					align-items: center;
					gap: 5px;
					min-width: 0;
					flex: 1;
				}
				.task-left input[type="checkbox"] {
					width: 14px;
					height: 14px;
					cursor: pointer;
					accent-color: #2ea043;
					flex-shrink: 0;
				}
				.task-name {
					font-weight: 600;
					color: #f0f6fc;
					white-space: nowrap;
					overflow: hidden;
					text-overflow: ellipsis;
				}
				.task-counter {
					display: flex;
					align-items: center;
					gap: 2px;
					flex-shrink: 0;
				}
				.task-ops {
					display: flex;
					align-items: center;
					gap: 3px;
					flex-shrink: 0;
				}
				.op-btn {
					border: 1px solid #444c56;
					background: #21262d;
					color: #c9d1d9;
					border-radius: 3px;
					padding: 1px 5px;
					font-size: 11px;
					cursor: pointer;
				}
				.op-btn:hover { background: #30363d; color: #fff; }
				.op-del { border-color: rgba(248,81,73,0.45); color: #ffa198; }
				.op-del:hover { background: #da3633; color: #fff; }
				.op-go { border-color: rgba(63,185,80,0.55); color: #7ee787; }
				.op-go:hover { background: #238636; color: #fff; }
				.task-edit-row {
					display: flex;
					align-items: center;
					gap: 4px;
					padding-left: 18px;
				}
				.task-edit-input {
					flex: 1;
					height: 24px;
					padding: 0 6px;
					border: 1px solid #58a6ff;
					background: #0d1117;
					color: #f0f6fc;
					border-radius: 3px;
					font-size: 12px;
				}
				.root-zone {
					min-height: 28px;
					padding: 6px;
					border-radius: 7px;
					border: 1px dashed rgba(255,255,255,0.12);
					background: rgba(13,17,23,0.55);
					transition: border-color 0.15s, background 0.15s;
				}
				.root-zone.drop-target {
					border-color: #58a6ff;
					background: rgba(31,111,235,0.12);
				}
				.zone-label {
					font-size: 11px;
					color: #8b949e;
					margin-bottom: 6px;
					display: flex;
					align-items: center;
					justify-content: space-between;
				}
				.folder-card {
					background: #181e2a;
					border: 1px solid rgba(212,175,55,0.28);
					border-radius: 8px;
					margin-top: 8px;
					overflow: hidden;
					transition: border-color 0.15s, box-shadow 0.15s;
				}
				.folder-card.drop-before {
					border-top: 2px solid #f6e7b8;
				}
				.folder-card.drop-target {
					border-color: #58a6ff;
					box-shadow: 0 0 0 2px rgba(88,166,255,0.22);
				}
				.folder-head {
					display: flex;
					align-items: center;
					gap: 5px;
					padding: 7px 8px 7px 5px;
					background: linear-gradient(180deg, #222b3c 0%, #1a2230 100%);
					border-bottom: 1px solid rgba(255,255,255,0.06);
					cursor: pointer;
				}
				.folder-chevron {
					width: 14px;
					text-align: center;
					color: #d4af37;
					font-size: 11px;
					flex-shrink: 0;
				}
				.folder-head input[type="checkbox"] {
					width: 14px;
					height: 14px;
					cursor: pointer;
					accent-color: #2ea043;
					flex-shrink: 0;
				}
				.folder-title {
					flex: 1;
					font-weight: 700;
					color: #f6e7b8;
					white-space: nowrap;
					overflow: hidden;
					text-overflow: ellipsis;
				}
				.folder-badge {
					font-size: 10px;
					color: #9ecbff;
					background: rgba(56,139,253,0.16);
					border: 1px solid rgba(56,139,253,0.3);
					border-radius: 10px;
					padding: 0 6px;
					flex-shrink: 0;
				}
				.folder-body {
					padding: 7px 7px 2px 7px;
					min-height: 24px;
				}
				.folder-body.collapsed {
					display: none;
				}
				.folder-empty {
					font-size: 11px;
					color: #6e7681;
					text-align: center;
					padding: 6px 0 10px 0;
				}
				.btn-folder-add {
					border-color: rgba(88,166,255,0.55);
					background: #1f6feb;
					color: #fff;
				}
				.btn-bm-entry {
					width: 100%;
					padding: 8px 10px;
					border-color: rgba(210,153,34,0.65);
					background: #9e6a03;
					color: #fff;
					font-size: 13px;
					display: flex;
					align-items: center;
					justify-content: space-between;
				}
				.bm-tabs {
					display: flex;
					gap: 6px;
					margin-bottom: 8px;
				}
				.bm-tab {
					flex: 1;
					padding: 5px;
					text-align: center;
					border-radius: 5px;
					border: 1px solid rgba(255,255,255,0.14);
					background: #141820;
					color: #8b949e;
					font-size: 12px;
					font-weight: 600;
					cursor: pointer;
				}
				.bm-tab.active {
					background: #1f6feb;
					border-color: rgba(88,166,255,0.7);
					color: #fff;
				}
				.bm-pane { display: none; }
				.bm-pane.active { display: block; }
				.bm-row {
					display: flex;
					align-items: center;
					justify-content: space-between;
					gap: 6px;
					padding: 6px 8px;
					margin-bottom: 5px;
					background: #141820;
					border: 1px solid rgba(255,255,255,0.08);
					border-radius: 5px;
				}
				.bm-swatch {
					width: 12px;
					height: 22px;
					border-radius: 3px;
					flex-shrink: 0;
					border: 1px solid rgba(255,255,255,0.2);
				}
				.bm-info {
					flex: 1;
					min-width: 0;
				}
				.bm-name {
					font-weight: 600;
					color: #f0f6fc;
					white-space: nowrap;
					overflow: hidden;
					text-overflow: ellipsis;
				}
				.bm-url {
					font-size: 10px;
					color: #8b949e;
					white-space: nowrap;
					overflow: hidden;
					text-overflow: ellipsis;
				}
				.bm-form {
					background: #11151d;
					border: 1px solid rgba(88,166,255,0.4);
					border-radius: 6px;
					padding: 8px;
					margin-bottom: 8px;
					display: none;
				}
				.bm-form.open { display: block; }
				.bm-form-row {
					display: flex;
					align-items: center;
					gap: 6px;
					margin-bottom: 6px;
				}
				.bm-form-row label { width: 48px; font-size: 11px; color: #8b949e; flex-shrink: 0; }
				.bm-form-row input {
					flex: 1;
					height: 24px;
					padding: 0 6px;
					border: 1px solid #444c56;
					background: #0d1117;
					color: #f0f6fc;
					border-radius: 3px;
					font-size: 12px;
				}
				.btn-assist-entry {
					width: 100%;
					padding: 8px 10px;
					border-color: rgba(163,113,247,0.65);
					background: #6e40c9;
					color: #fff;
					font-size: 13px;
					display: flex;
					align-items: center;
					justify-content: space-between;
				}
				.btn-plan-entry {
					width: 100%;
					padding: 8px 10px;
					border-color: rgba(88,166,255,0.65);
					background: #1f6feb;
					color: #fff;
					font-size: 13px;
					display: flex;
					align-items: center;
					justify-content: space-between;
				}
				.view {
					display: none;
					flex: 1;
					flex-direction: column;
					min-height: 0;
				}
				.view.active {
					display: flex;
				}
				.plan-full-body {
					flex: 1;
					overflow-y: auto;
					padding: 10px;
					display: flex;
					flex-direction: column;
					gap: 6px;
				}
				.btn-record {
					border-color: rgba(210,153,34,0.75);
					background: #9e6a03;
					color: #fff;
				}
				.arr-btn {
					border: 1px solid #444c56;
					background: #2d333b;
					color: #e6edf3;
					border-radius: 3px;
					width: 22px;
					height: 22px;
					font-size: 11px;
					cursor: pointer;
					padding: 0;
				}
				.cnt-input {
					width: 40px;
					height: 22px;
					border: 1px solid #444c56;
					background: #0d1117;
					color: #e6edf3;
					border-radius: 3px;
					text-align: center;
					font-size: 12px;
					-moz-appearance: textfield;
				}
				.cnt-input::-webkit-outer-spin-button,
				.cnt-input::-webkit-inner-spin-button {
					-webkit-appearance: none;
					margin: 0;
				}
				.proc-meta {
					background: #11151d;
					border-radius: 5px;
					padding: 7px 8px;
					margin-bottom: 6px;
					line-height: 1.6;
					font-size: 11px;
				}
				.proc-summary {
					background: #11151d;
					border-radius: 5px;
					padding: 6px 8px;
					margin-bottom: 6px;
					font-size: 11px;
				}
				.sum-row {
					display: flex;
					justify-content: space-between;
					align-items: center;
					padding: 3px 0;
					border-bottom: 1px solid rgba(255,255,255,0.06);
				}
				.sum-row:last-child { border-bottom: none; }
				.sum-ok { color: #3fb950; font-weight: 600; }
				.sum-warn { color: #d29922; font-weight: 600; }
				.sum-fail { color: #f85149; font-weight: 600; }
				.sum-run { color: #58a6ff; font-weight: 600; }
				.proc-logs {
					height: 150px;
					overflow-y: auto;
					background: #0d1117;
					border-radius: 5px;
					padding: 6px 8px;
					font-family: Consolas, "Microsoft YaHei", monospace;
					font-size: 11px;
					line-height: 1.45;
					color: #b1bac4;
					white-space: pre-wrap;
					word-break: break-all;
					user-select: text;
				}
				.slider-row {
					display: flex;
					align-items: center;
					gap: 6px;
					margin-bottom: 6px;
				}
				.slider-row input[type="range"] { flex: 1; cursor: pointer; }
				.slider-row input[type="number"] {
					width: 50px;
					padding: 2px 4px;
					border-radius: 3px;
					border: 1px solid #444c56;
					background: #0d1117;
					color: #e6edf3;
					text-align: center;
					font-size: 11px;
				}
				.presets {
					display: flex;
					flex-wrap: wrap;
					gap: 4px;
					margin-bottom: 8px;
				}
				.hint {
					font-size: 11px;
					color: #8b949e;
					margin-top: 4px;
					word-break: break-all;
				}
				.notify-head {
					display: flex;
					align-items: center;
					justify-content: space-between;
					gap: 6px;
					margin-bottom: 6px;
				}
				.notify-toggle {
					display: inline-flex;
					align-items: center;
					gap: 5px;
					cursor: pointer;
					font-size: 12px;
					color: #e6edf3;
				}
				.notify-opts {
					display: flex;
					flex-direction: column;
					gap: 5px;
					padding: 6px 8px;
					background: #141923;
					border: 1px solid rgba(255,255,255,0.08);
					border-radius: 6px;
					transition: opacity 0.15s ease;
				}
				.notify-opts.disabled {
					opacity: 0.45;
				}
				.notify-opt {
					display: flex;
					align-items: center;
					gap: 6px;
					font-size: 11px;
					color: #c9d1d9;
					cursor: pointer;
				}
				.notify-opt input, .notify-toggle input {
					accent-color: #388bfd;
					cursor: pointer;
					margin: 0;
				}
			</style>
			<div class="panel" id="panel-tool">
				<!-- 视图 1：工具主页 -->
				<div class="view active" id="view-home">
					<div class="header">
						<span class="title">GBF 工具主页</span>
						<button class="btn btn-sm" id="btn-collapse">收起 ◀</button>
					</div>
					<div class="body">
						<button class="btn btn-plan-entry" id="btn-open-plan">
							<span>【自发规划】</span>
							<span id="plan-badge" style="font-size:11px;opacity:0.9">进入配置 ▶</span>
						</button>

						<button class="btn btn-assist-entry" id="btn-open-assist">
							<span>【救援规划】</span>
							<span id="assist-badge" style="font-size:11px;opacity:0.9">进入配置 ▶</span>
						</button>

						<button class="btn btn-bm-entry" id="btn-open-bm">
							<span>【书签管理】</span>
							<span id="bm-badge" style="font-size:11px;opacity:0.9">进入配置 ▶</span>
						</button>

						<div class="card">
							<div class="run-btn-group">
								<button class="btn btn-run-off" id="btn-run">【开始自发】</button>
								<button class="btn btn-run-off" id="btn-run-assist">【开始救援】</button>
							</div>
							<div class="card-title"><span>当前进程</span></div>
							<div class="proc-meta" id="proc-meta">状态：空闲</div>
							<div class="proc-summary" id="proc-summary" style="display:none"></div>
							<div class="proc-logs" id="proc-logs">暂无执行日志</div>
						</div>

						<div class="card">
							<div class="notify-head">
								<label class="notify-toggle">
									<input type="checkbox" id="chk-notify-en">
									<span style="font-weight:700">脚本完成通知</span>
								</label>
								<button class="btn btn-sm" id="btn-notify-test" title="立即预览当前勾选的通知效果">测试</button>
							</div>
							<div class="notify-opts disabled" id="notify-opts">
								<label class="notify-opt">
									<input type="checkbox" id="chk-notify-sound" checked>
									<span>播放提示音</span>
								</label>
								<label class="notify-opt">
									<input type="checkbox" id="chk-notify-toast" checked>
									<span>调用 Windows 通知弹窗</span>
								</label>
								<label class="notify-opt">
									<input type="checkbox" id="chk-notify-front">
									<span>自动将窗口置顶到最前</span>
								</label>
							</div>
						</div>

						<div class="card">
							<div class="card-title"><span>页面缩放</span><span id="lbl-zoom">100%</span></div>
							<div class="slider-row">
								<button class="arr-btn" id="z-minus">-</button>
								<input type="range" id="z-range" min="50" max="250" step="5" value="100">
								<button class="arr-btn" id="z-plus">+</button>
								<input type="number" id="z-input" min="50" max="250" step="5" value="100"><span>%</span>
							</div>
							<div class="presets">
								<button class="btn btn-sm" data-z="75">75%</button>
								<button class="btn btn-sm" data-z="100">100%</button>
								<button class="btn btn-sm" data-z="125">125%</button>
								<button class="btn btn-sm" data-z="150">150%</button>
								<button class="btn btn-sm" data-z="175">175%</button>
							</div>

							<div class="card-title" style="margin-top:8px"><span>画面亮度</span><span id="lbl-bright">100%</span></div>
							<div class="slider-row">
								<button class="arr-btn" id="b-minus">-</button>
								<input type="range" id="b-range" min="20" max="150" step="5" value="100">
								<button class="arr-btn" id="b-plus">+</button>
								<input type="number" id="b-input" min="20" max="150" step="5" value="100"><span>%</span>
							</div>
							<div class="presets" style="margin-bottom:0">
								<button class="btn btn-sm" data-b="40">40%</button>
								<button class="btn btn-sm" data-b="60">60%</button>
								<button class="btn btn-sm" data-b="80">80%</button>
								<button class="btn btn-sm" data-b="100">100%</button>
								<button class="btn btn-sm" data-b="120">120%</button>
							</div>
							<div class="hint">也支持 Ctrl + 滚轮缩放，设置自动保存</div>
						</div>

						<div class="card">
							<div class="card-title"><span>调试录制（Debug）</span></div>
							<button class="btn btn-debug-off" id="btn-debug">Debug 录制：关</button>
							<div class="hint" id="debug-status">启动自发/救援时自动开启；记录页面、点击、抓包、脚本状态与失败现场快照</div>
						</div>
					</div>
				</div>

				<!-- 视图 2：独立自发规划页面 -->
				<div class="view" id="view-plan">
					<div class="header">
						<button class="btn btn-sm" id="btn-back-home">◀ 返回首页</button>
						<div style="display:flex;gap:5px;align-items:center">
							<button class="btn btn-sm btn-folder-add" id="btn-add-folder" title="创建一个新的下拉目录">+ 目录</button>
							<button class="btn btn-sm btn-record" id="btn-record-quest" title="在副本选召唤页点击，录入为新自动化任务">【录入】</button>
						</div>
					</div>
					<div class="plan-full-body">
						<div class="hint" id="plan-hint" style="margin-top:0">按住左侧 ⋮⋮ 可自由拖动排序或拖入目录，修改自动保存</div>
						<div id="plan-list"></div>
					</div>
				</div>

				<!-- 视图 3：独立救援规划页面 -->
				<div class="view" id="view-assist">
					<div class="header">
						<button class="btn btn-sm" id="btn-assist-back">◀ 返回首页</button>
						<span class="title">救援规划</span>
						<span style="width:48px"></span>
					</div>
					<div class="plan-full-body">
						<div class="card">
							<div class="card-title"><span>基础与房间筛选</span></div>
							<div class="assist-field">
								<label>目标完成次数</label>
								<div class="task-counter">
									<button class="arr-btn" id="a-cnt-dec">◀</button>
									<input type="number" class="cnt-input" id="a-cnt" min="1" max="999" value="10">
									<button class="arr-btn" id="a-cnt-inc">▶</button>
								</div>
							</div>
							<div class="assist-field">
								<label>Boss 最低血量 % (0=不限)</label>
								<div class="task-counter">
									<button class="arr-btn" id="a-hp-dec">◀</button>
									<input type="number" class="cnt-input" id="a-hp" min="0" max="100" value="0">
									<button class="arr-btn" id="a-hp-inc">▶</button>
								</div>
							</div>
							<div class="assist-field">
								<label>最大当前人数 (0=不限)</label>
								<div class="task-counter">
									<button class="arr-btn" id="a-mem-dec">◀</button>
									<input type="number" class="cnt-input" id="a-mem" min="0" max="30" value="0">
									<button class="arr-btn" id="a-mem-inc">▶</button>
								</div>
							</div>
							<div class="assist-field">
								<label>BP 消耗上限</label>
								<select class="assist-select" id="a-bp">
									<option value="0">不限</option>
									<option value="1">仅 1 BP</option>
									<option value="2">最多 2 BP</option>
								</select>
							</div>
						</div>

						<div class="card">
							<div class="card-title"><span>进本战斗策略</span></div>
							<label class="mode-opt">
								<input type="radio" name="a-mode" value="finish" checked>
								<div>
									<div class="mode-opt-title">打完结算（默认）</div>
									<div class="mode-opt-desc">开启 Full Auto，直到 Boss 死亡或我方全灭</div>
								</div>
							</label>
							<label class="mode-opt">
								<input type="radio" name="a-mode" value="turn_exit">
								<div style="flex:1">
									<div class="mode-opt-title">打满指定回合退出</div>
									<div class="mode-opt-desc">开启 Full Auto，达到设定回合后自动退回救援列表</div>
									<div class="task-counter" style="margin-top:6px">
										<span style="font-size:11px;color:#8b949e;margin-right:4px">退出回合:</span>
										<button class="arr-btn" id="a-turn-dec" type="button">◀</button>
										<input type="number" class="cnt-input" id="a-turn" min="1" max="99" value="2">
										<button class="arr-btn" id="a-turn-inc" type="button">▶</button>
									</div>
								</div>
							</label>
							<label class="mode-opt">
								<input type="radio" name="a-mode" value="wanpan">
								<div>
									<div class="mode-opt-title">摸一下就退</div>
									<div class="mode-opt-desc">不按 FA，直接点击 Attack 后立刻退回救援列表</div>
								</div>
							</label>
						</div>
						<div class="hint" id="assist-hint">配合游戏内救援搜索列表使用，修改自动保存</div>
					</div>
				</div>

				<!-- 视图 4：独立书签管理页面（替代旧悬浮窗，零冲突） -->
				<div class="view" id="view-bm">
					<div class="header">
						<button class="btn btn-sm" id="btn-bm-back">◀ 返回首页</button>
						<span class="title">书签管理</span>
						<button class="btn btn-sm btn-folder-add" id="btn-bm-add">+ 添加</button>
					</div>
					<div class="plan-full-body">
						<div class="bm-tabs">
							<div class="bm-tab active" id="bm-tab-list">书签列表</div>
							<div class="bm-tab" id="bm-tab-opt">显示选项</div>
						</div>

						<div class="bm-pane active" id="bm-pane-list">
							<div class="bm-form" id="bm-form">
								<div class="bm-form-row"><label>名称</label><input id="bm-f-name" type="text" placeholder="书签显示名"></div>
								<div class="bm-form-row"><label>网址</label><input id="bm-f-url" type="text" placeholder="#mypage / reload / back / none"></div>
								<div class="bm-form-row"><label>颜色</label><input id="bm-f-bg" type="color" value="#297fc8" style="padding:1px 2px"></div>
								<div class="bm-form-row"><label>序号</label><input id="bm-f-idx" type="number" min="1" max="100" value="1"></div>
								<div class="bm-form-row"><label>父序号</label><input id="bm-f-parent" type="number" min="0" max="100" value="0" placeholder="0=顶级"></div>
								<div style="display:flex;gap:6px;justify-content:flex-end;margin-top:6px">
									<button class="btn btn-sm" id="bm-f-cancel">取消</button>
									<button class="btn btn-sm btn-folder-add" id="bm-f-save">保存</button>
								</div>
							</div>
							<div style="display:flex;gap:6px;margin-bottom:8px">
								<input type="file" id="bm-ipt-import" accept=".json" style="display:none">
								<label for="bm-ipt-import" class="btn btn-sm" style="flex:1;text-align:center">导入 JSON</label>
								<button class="btn btn-sm" id="btn-bm-export" style="flex:1">导出 JSON</button>
							</div>
							<div id="bm-list-box"></div>
						</div>

						<div class="bm-pane" id="bm-pane-opt">
							<div class="card">
								<div class="assist-field">
									<label>停靠位置</label>
									<select class="assist-select" id="bm-o-pos">
										<option value="left">左侧边缘</option>
										<option value="right">右侧边缘</option>
									</select>
								</div>
								<div class="assist-field">
									<label>显示模式</label>
									<select class="assist-select" id="bm-o-mode">
										<option value="-2">始终展开</option>
										<option value="-1">始终露边（悬停展开）</option>
										<option value="0">完全隐藏（悬停出现）</option>
										<option value="10">10秒后自动淡出</option>
									</select>
								</div>
								<div class="assist-field">
									<label>露边宽度 (px)</label>
									<input type="number" class="cnt-input" id="bm-o-margin" min="0" max="100" value="4">
								</div>
								<div class="assist-field">
									<label>按钮尺寸</label>
									<select class="assist-select" id="bm-o-size">
										<option value="1">大</option>
										<option value="2">中</option>
										<option value="3">小</option>
									</select>
								</div>
								<div class="assist-field">
									<label>文字对齐</label>
									<select class="assist-select" id="bm-o-align">
										<option value="left">左对齐</option>
										<option value="center">居中</option>
										<option value="right">右对齐</option>
									</select>
								</div>
								<div class="assist-field">
									<label>交错样式</label>
									<select class="assist-select" id="bm-o-mixed">
										<option value="yes">交错</option>
										<option value="no">齐平</option>
									</select>
								</div>
								<div class="assist-field">
									<label>过渡动画</label>
									<select class="assist-select" id="bm-o-anim">
										<option value="open">启用</option>
										<option value="close">关闭</option>
									</select>
								</div>
							</div>
							<div class="hint">选项修改后即时生效并自动保存到 data/bookmarks.json</div>
						</div>
					</div>
				</div>
			</div>

			<div class="panel" id="panel-tarou" style="display:none">
				<div class="header" style="padding:6px 10px">
					<span class="title" style="color:#ffd88a">太郎 · 游客本地统计</span>
					<div style="display:flex;gap:5px;align-items:center">
						<button class="btn btn-sm" id="btn-tarou-reload" title="刷新太郎面板">刷新</button>
						<button class="btn btn-sm" id="btn-tarou-collapse">收起 ◀</button>
					</div>
				</div>
				<iframe id="tarou-side-frame" style="flex:1;width:100%;height:100%;border:0;background:#141414;"></iframe>
			</div>
		` + "`" + `;

		const panelTool = shadow.getElementById('panel-tool');
		const panelTarou = shadow.getElementById('panel-tarou');
		const tarouSideFrame = shadow.getElementById('tarou-side-frame');
		const btnTarouReload = shadow.getElementById('btn-tarou-reload');
		const btnTarouCollapse = shadow.getElementById('btn-tarou-collapse');

		const viewHome = shadow.getElementById('view-home');
		const viewPlan = shadow.getElementById('view-plan');
		const viewAssist = shadow.getElementById('view-assist');
		const viewBm = shadow.getElementById('view-bm');
		const btnOpenPlan = shadow.getElementById('btn-open-plan');
		const btnOpenAssist = shadow.getElementById('btn-open-assist');
		const btnOpenBm = shadow.getElementById('btn-open-bm');
		const btnBackHome = shadow.getElementById('btn-back-home');
		const btnAssistBack = shadow.getElementById('btn-assist-back');
		const btnBmBack = shadow.getElementById('btn-bm-back');
		const planBadge = shadow.getElementById('plan-badge');
		const assistBadge = shadow.getElementById('assist-badge');
		const bmBadge = shadow.getElementById('bm-badge');
		const btnCollapse = shadow.getElementById('btn-collapse');
		const btnAddFolder = shadow.getElementById('btn-add-folder');
		const btnRecordQuest = shadow.getElementById('btn-record-quest');
		const planHint = shadow.getElementById('plan-hint');
		const btnRun = shadow.getElementById('btn-run');
		const btnRunAssist = shadow.getElementById('btn-run-assist');
		const btnDebug = shadow.getElementById('btn-debug');
		const debugStatus = shadow.getElementById('debug-status');
		const planList = shadow.getElementById('plan-list');
		const procMeta = shadow.getElementById('proc-meta');
		const procSummary = shadow.getElementById('proc-summary');
		const procLogs = shadow.getElementById('proc-logs');
		const lblZoom = shadow.getElementById('lbl-zoom');
		const lblBright = shadow.getElementById('lbl-bright');
		const zRange = shadow.getElementById('z-range');
		const zInput = shadow.getElementById('z-input');
		const bRange = shadow.getElementById('b-range');
		const bInput = shadow.getElementById('b-input');

		function ensureTarouFramesLoaded() {
			if (!tarouEndpoints) return;
			// Always run the hidden background parser iframe so GBF data is recorded even while sidebar is closed.
			if (document.body && !document.getElementById(TAROU_BG_FRAME_ID) && tarouEndpoints.bgUrl) {
				const bgFrame = document.createElement('iframe');
				bgFrame.id = TAROU_BG_FRAME_ID;
				bgFrame.src = tarouEndpoints.bgUrl;
				bgFrame.style.cssText = 'position:fixed;width:0;height:0;border:0;opacity:0;pointer-events:none;left:-9999px;top:-9999px;';
				document.body.appendChild(bgFrame);
			}
			// Load the visible Tarou sidePanel iframe only when its panel is actually shown (non-zero width),
			// preventing Tarou's window.innerWidth/360 scaling from initializing at scale(0) while display:none.
			if (drawerOpen && drawerMode === 'tarou' && tarouSideFrame && !tarouSideFrame.getAttribute('src') && tarouEndpoints.sidePanelUrl) {
				tarouSideFrame.src = tarouEndpoints.sidePanelUrl;
			}
		}

		function syncGbfUrlToTarou() {
			try {
				if (tarouSideFrame && tarouSideFrame.contentWindow) {
					tarouSideFrame.contentWindow.postMessage({ __gbfCurrentUrl: location.href }, '*');
				}
				const bgF = document.getElementById(TAROU_BG_FRAME_ID);
				if (bgF && bgF.contentWindow) {
					bgF.contentWindow.postMessage({ __gbfCurrentUrl: location.href }, '*');
				}
			} catch (_) {}
		}
		window.addEventListener('hashchange', syncGbfUrlToTarou);

		drawerModeSync = (m) => {
			const isTarou = m === 'tarou';
			const isSub = m === 'sub';
			host.style.display = (drawerOpen && !isSub) ? 'block' : 'none';
			panelTool.style.display = (!isTarou && !isSub) ? 'flex' : 'none';
			panelTarou.style.display = isTarou ? 'flex' : 'none';
			if (isTarou) {
				ensureTarouFramesLoaded();
				syncGbfUrlToTarou();
			}
		};
		drawerModeSync(drawerMode);

		btnTarouCollapse.addEventListener('click', () => toggleDrawer(false));
		btnTarouReload.addEventListener('click', () => {
			if (tarouEndpoints && tarouEndpoints.sidePanelUrl) {
				tarouSideFrame.src = tarouEndpoints.sidePanelUrl;
			}
		});

		if (typeof window.__gbfTarouInfo === 'function') {
			window.__gbfTarouInfo().then((raw) => {
				if (!raw) return;
				tarouEndpoints = JSON.parse(raw);
				ensureTarouFramesLoaded();
				setTimeout(syncGbfUrlToTarou, 600);
			}).catch(() => {});
		}

		drawerUISync = (open) => {
			drawerOpen = !!open;
			host.style.display = (drawerOpen && drawerMode !== 'sub') ? 'block' : 'none';
			drawerModeSync(drawerMode);
			syncBookmarkLayout();
			applyVisualCSS();
			syncToolEntryButton();
		};

		zoomUISync = (z) => {
			const pct = Math.round(z * 100);
			lblZoom.textContent = pct + '%';
			zRange.value = String(pct);
			zInput.value = String(pct);
		};
		brightnessUISync = (b) => {
			const pct = Math.round(b * 100);
			lblBright.textContent = pct + '%';
			bRange.value = String(pct);
			bInput.value = String(pct);
		};
		debugUISync = (st) => {
			debugActive = !!(st && st.active);
			if (debugActive) {
				btnDebug.textContent = 'Debug 录制：开';
				btnDebug.classList.remove('btn-debug-off');
				btnDebug.classList.add('btn-debug-on');
				debugStatus.textContent = '录制中：' + (st.sessionDir || '');
			} else {
				btnDebug.textContent = 'Debug 录制：关';
				btnDebug.classList.remove('btn-debug-on');
				btnDebug.classList.add('btn-debug-off');
				if (st && st.sessionDir && st.eventCount > 0) {
					debugStatus.textContent = '已停止 (' + st.eventCount + '条)：' + st.sessionDir;
				} else {
					debugStatus.textContent = '启动自发/救援时自动开启；记录页面、点击、抓包、脚本状态与失败现场快照';
				}
			}
			syncToolEntryButton();
		};

		const chkNotifyEn = shadow.getElementById('chk-notify-en');
		const chkNotifySound = shadow.getElementById('chk-notify-sound');
		const chkNotifyToast = shadow.getElementById('chk-notify-toast');
		const chkNotifyFront = shadow.getElementById('chk-notify-front');
		const notifyOptsEl = shadow.getElementById('notify-opts');
		const btnNotifyTest = shadow.getElementById('btn-notify-test');

		notifyUISync = (cfg) => {
			chkNotifyEn.checked = !!cfg.notifyEnabled;
			chkNotifySound.checked = !!cfg.notifySound;
			chkNotifyToast.checked = !!cfg.notifyToast;
			chkNotifyFront.checked = !!cfg.notifyBringFront;
			notifyOptsEl.classList.toggle('disabled', !cfg.notifyEnabled);
		};
		const onNotifyChange = () => {
			notifyCfg.notifyEnabled = chkNotifyEn.checked;
			notifyCfg.notifySound = chkNotifySound.checked;
			notifyCfg.notifyToast = chkNotifyToast.checked;
			notifyCfg.notifyBringFront = chkNotifyFront.checked;
			notifyUISync(notifyCfg);
			persistUISettings();
		};
		chkNotifyEn.addEventListener('change', onNotifyChange);
		chkNotifySound.addEventListener('change', onNotifyChange);
		chkNotifyToast.addEventListener('change', onNotifyChange);
		chkNotifyFront.addEventListener('change', onNotifyChange);
		btnNotifyTest.addEventListener('click', async () => {
			try {
				if (typeof window.__gbfUISettingsSave === 'function') {
					await window.__gbfUISettingsSave(buildUISettingsPayload());
				}
				if (typeof window.__gbfNotifyTest === 'function') {
					await window.__gbfNotifyTest();
				}
			} catch (_) {}
		});

		zoomUISync(currentZoom);
		brightnessUISync(currentBrightness);
		notifyUISync(notifyCfg);

		function showSidebarView(v) {
			viewHome.classList.toggle('active', v === 'home');
			viewPlan.classList.toggle('active', v === 'plan');
			viewAssist.classList.toggle('active', v === 'assist');
			viewBm.classList.toggle('active', v === 'bm');
		}

		btnCollapse.addEventListener('click', () => toggleDrawer(false));
		btnOpenPlan.addEventListener('click', () => {
			loadPlanTasks();
			showSidebarView('plan');
		});
		btnOpenAssist.addEventListener('click', () => {
			loadAssistConfig();
			showSidebarView('assist');
		});
		btnOpenBm.addEventListener('click', () => {
			loadBookmarks();
			showSidebarView('bm');
		});
		btnBackHome.addEventListener('click', () => {
			editingTaskId = '';
			editingFolderId = '';
			showSidebarView('home');
			updatePlanBadge();
		});
		btnAssistBack.addEventListener('click', () => showSidebarView('home'));
		btnBmBack.addEventListener('click', () => showSidebarView('home'));

		window.__gbfOpenBookmarkManager = () => {
			loadBookmarks();
			showSidebarView('bm');
			if (drawerOpen) {
				if (drawerMode !== 'tool') {
					setDrawerMode('tool');
					toggleDrawer(true);
				}
			} else {
				setDrawerMode('tool');
				toggleDrawer(true);
			}
		};

		let planDoc = { folders: [], tasks: [] };
		let editingTaskId = '';
		let editingFolderId = '';
		let dragState = null; // { kind: 'task'|'folder', id: string }

		function updatePlanBadge() {
			const enabledCnt = planDoc.tasks.filter((t) => t.enabled).length;
			planBadge.textContent = '已选 ' + enabledCnt + '/' + planDoc.tasks.length + ' ▶';
		}

		function nextNewTaskName() {
			const used = new Set(planDoc.tasks.map((t) => t.name));
			let n = 1;
			while (used.has('新任务' + n)) n++;
			return '新任务' + n;
		}

		function nextNewFolderName() {
			const used = new Set(planDoc.folders.map((f) => f.name));
			let n = 1;
			while (used.has('新目录' + n)) n++;
			return '新目录' + n;
		}

		function savePlanDoc() {
			if (typeof window.__gbfPlanSave !== 'function') return;
			window.__gbfPlanSave(JSON.stringify(planDoc)).catch(() => {});
		}

		btnAddFolder.addEventListener('click', () => {
			const name = nextNewFolderName();
			const id = 'folder_' + Date.now();
			planDoc.folders.push({ id, name, collapsed: false });
			editingFolderId = id;
			editingTaskId = '';
			savePlanDoc();
			renderPlanList();
			planHint.textContent = '已创建目录【' + name + '】，可拖动任务放入其中';
			planHint.style.color = '#9ecbff';
		});

		btnRecordQuest.addEventListener('click', () => {
			if (!isSupporterHash(location.hash)) {
				planHint.textContent = '请先进入目标副本的【选召唤石】页面后再点【录入】';
				planHint.style.color = '#f85149';
				return;
			}
			const name = nextNewTaskName();
			planDoc.tasks.push({
				id: 'custom_' + Date.now(),
				name: name,
				description: '录入副本 (' + location.hash + ')',
				questUrl: location.href,
				enabled: true,
				count: 3,
				folderId: ''
			});
			editingTaskId = '';
			editingFolderId = '';
			savePlanDoc();
			renderPlanList();
			planHint.textContent = '已录入【' + name + '】到未分组区：' + location.hash;
			planHint.style.color = '#3fb950';
		});

		function moveTask(taskId, targetFolderId, beforeTaskId) {
			const srcIdx = planDoc.tasks.findIndex((t) => t.id === taskId);
			if (srcIdx < 0) return;
			if (beforeTaskId && beforeTaskId === taskId) return;
			const [task] = planDoc.tasks.splice(srcIdx, 1);
			task.folderId = targetFolderId || '';
			if (beforeTaskId) {
				const dstIdx = planDoc.tasks.findIndex((t) => t.id === beforeTaskId);
				if (dstIdx >= 0) {
					planDoc.tasks.splice(dstIdx, 0, task);
				} else {
					planDoc.tasks.push(task);
				}
			} else {
				planDoc.tasks.push(task);
			}
			if (targetFolderId) {
				const f = planDoc.folders.find((x) => x.id === targetFolderId);
				if (f) f.collapsed = false;
			}
			savePlanDoc();
			renderPlanList();
		}

		function moveFolder(folderId, beforeFolderId) {
			if (folderId === beforeFolderId) return;
			const srcIdx = planDoc.folders.findIndex((f) => f.id === folderId);
			const dstIdx = planDoc.folders.findIndex((f) => f.id === beforeFolderId);
			if (srcIdx < 0 || dstIdx < 0) return;
			const [folder] = planDoc.folders.splice(srcIdx, 1);
			const newDst = planDoc.folders.findIndex((f) => f.id === beforeFolderId);
			planDoc.folders.splice(newDst >= 0 ? newDst : planDoc.folders.length, 0, folder);
			savePlanDoc();
			renderPlanList();
		}

		function createTaskRow(task) {
			const row = document.createElement('div');
			row.className = 'task-row';
			row.draggable = false;

			const mainLine = document.createElement('div');
			mainLine.className = 'task-main';

			const handle = document.createElement('span');
			handle.className = 'drag-handle';
			handle.textContent = '⋮⋮';
			handle.title = '按住拖动排序或拖入目录';
			handle.addEventListener('mousedown', () => { row.draggable = true; });
			handle.addEventListener('mouseup', () => { row.draggable = false; });

			row.addEventListener('dragstart', (e) => {
				dragState = { kind: 'task', id: task.id };
				row.classList.add('dragging');
				e.dataTransfer.effectAllowed = 'move';
				e.dataTransfer.setData('text/plain', 'task:' + task.id);
				e.stopPropagation();
			});
			row.addEventListener('dragend', () => {
				row.draggable = false;
				row.classList.remove('dragging');
				dragState = null;
				shadow.querySelectorAll('.drop-before, .drop-target').forEach((el) => {
					el.classList.remove('drop-before', 'drop-target');
				});
			});
			row.addEventListener('dragover', (e) => {
				if (!dragState || dragState.kind !== 'task' || dragState.id === task.id) return;
				e.preventDefault();
				e.stopPropagation();
				row.classList.add('drop-before');
			});
			row.addEventListener('dragleave', () => row.classList.remove('drop-before'));
			row.addEventListener('drop', (e) => {
				if (!dragState || dragState.kind !== 'task') return;
				e.preventDefault();
				e.stopPropagation();
				row.classList.remove('drop-before');
				moveTask(dragState.id, task.folderId || '', task.id);
			});

			const left = document.createElement('div');
			left.className = 'task-left';
			const cb = document.createElement('input');
			cb.type = 'checkbox';
			cb.checked = !!task.enabled;
			cb.addEventListener('change', () => {
				task.enabled = cb.checked;
				savePlanDoc();
				updatePlanBadge();
				renderPlanList();
			});
			const nameSpan = document.createElement('span');
			nameSpan.className = 'task-name';
			nameSpan.textContent = task.name;
			nameSpan.title = (task.description || '') + '\n' + (task.questUrl || '');
			left.appendChild(handle);
			left.appendChild(cb);
			left.appendChild(nameSpan);

			const counter = document.createElement('div');
			counter.className = 'task-counter';
			const btnDec = document.createElement('button');
			btnDec.className = 'arr-btn';
			btnDec.textContent = '◀';
			const numIpt = document.createElement('input');
			numIpt.type = 'number';
			numIpt.className = 'cnt-input';
			numIpt.min = '1';
			numIpt.max = '999';
			numIpt.value = String(task.count || 1);
			const btnInc = document.createElement('button');
			btnInc.className = 'arr-btn';
			btnInc.textContent = '▶';

			const applyCount = (v) => {
				let n = parseInt(v, 10);
				if (!isFinite(n) || n < 1) n = 1;
				if (n > 999) n = 999;
				task.count = n;
				numIpt.value = String(n);
				savePlanDoc();
			};
			btnDec.addEventListener('click', () => applyCount((task.count || 1) - 1));
			btnInc.addEventListener('click', () => applyCount((task.count || 1) + 1));
			numIpt.addEventListener('change', () => applyCount(numIpt.value));

			counter.appendChild(btnDec);
			counter.appendChild(numIpt);
			counter.appendChild(btnInc);

			const ops = document.createElement('div');
			ops.className = 'task-ops';
			const btnEdit = document.createElement('button');
			btnEdit.className = 'op-btn';
			btnEdit.textContent = '改';
			btnEdit.title = '修改任务名';
			btnEdit.addEventListener('click', () => {
				editingTaskId = (editingTaskId === task.id) ? '' : task.id;
				editingFolderId = '';
				renderPlanList();
			});
			const btnDel = document.createElement('button');
			btnDel.className = 'op-btn op-del';
			btnDel.textContent = '删';
			btnDel.title = '删除任务';
			btnDel.addEventListener('click', () => {
				const i = planDoc.tasks.findIndex((t) => t.id === task.id);
				if (i >= 0) planDoc.tasks.splice(i, 1);
				if (editingTaskId === task.id) editingTaskId = '';
				savePlanDoc();
				renderPlanList();
			});
			const btnGo = document.createElement('button');
			btnGo.className = 'op-btn op-go';
			btnGo.textContent = '进';
			btnGo.title = '直接跳转到该副本链接';
			btnGo.addEventListener('click', () => {
				if (!task.questUrl) return;
				let target = task.questUrl.trim();
				if (target.startsWith('#')) {
					target = 'https://game.granbluefantasy.jp/' + target;
				}
				location.href = target;
			});
			ops.appendChild(btnEdit);
			ops.appendChild(btnDel);
			ops.appendChild(btnGo);

			mainLine.appendChild(left);
			mainLine.appendChild(counter);
			mainLine.appendChild(ops);
			row.appendChild(mainLine);

			if (editingTaskId === task.id) {
				const editRow = document.createElement('div');
				editRow.className = 'task-edit-row';
				const nameIpt = document.createElement('input');
				nameIpt.type = 'text';
				nameIpt.className = 'task-edit-input';
				nameIpt.value = task.name || '';
				nameIpt.placeholder = '输入新的任务名称';
				const saveName = () => {
					const newName = nameIpt.value.trim();
					if (newName) {
						task.name = newName;
						savePlanDoc();
					}
					editingTaskId = '';
					renderPlanList();
				};
				nameIpt.addEventListener('keydown', (e) => {
					if (e.key === 'Enter') saveName();
					if (e.key === 'Escape') { editingTaskId = ''; renderPlanList(); }
				});
				const btnOk = document.createElement('button');
				btnOk.className = 'op-btn';
				btnOk.textContent = '确定';
				btnOk.addEventListener('click', saveName);
				const btnCancel = document.createElement('button');
				btnCancel.className = 'op-btn';
				btnCancel.textContent = '取消';
				btnCancel.addEventListener('click', () => { editingTaskId = ''; renderPlanList(); });
				editRow.appendChild(nameIpt);
				editRow.appendChild(btnOk);
				editRow.appendChild(btnCancel);
				row.appendChild(editRow);
				setTimeout(() => { nameIpt.focus(); nameIpt.select(); }, 0);
			}

			return row;
		}

		function renderPlanList() {
			updatePlanBadge();
			planList.innerHTML = '';

			// 1. 顶部：未分组（无目录）任务区，始终排在所有目录上面
			const rootTasks = planDoc.tasks.filter((t) => !t.folderId);
			const rootZone = document.createElement('div');
			rootZone.className = 'root-zone';
			const rootLabel = document.createElement('div');
			rootLabel.className = 'zone-label';
			rootLabel.innerHTML = '<span>未分组任务（优先执行）</span><span>' + rootTasks.length + ' 项</span>';
			rootZone.appendChild(rootLabel);

			rootZone.addEventListener('dragover', (e) => {
				if (!dragState || dragState.kind !== 'task') return;
				e.preventDefault();
				rootZone.classList.add('drop-target');
			});
			rootZone.addEventListener('dragleave', () => rootZone.classList.remove('drop-target'));
			rootZone.addEventListener('drop', (e) => {
				if (!dragState || dragState.kind !== 'task') return;
				e.preventDefault();
				rootZone.classList.remove('drop-target');
				moveTask(dragState.id, '', '');
			});

			if (rootTasks.length === 0) {
				const empty = document.createElement('div');
				empty.className = 'folder-empty';
				empty.textContent = '可将任务拖回此处，或点【录入】新增';
				rootZone.appendChild(empty);
			} else {
				rootTasks.forEach((t) => rootZone.appendChild(createTaskRow(t)));
			}
			planList.appendChild(rootZone);

			// 2. 下方：可折叠下拉目录列表
			planDoc.folders.forEach((folder) => {
				const card = document.createElement('div');
				card.className = 'folder-card';
				card.draggable = false;

				const head = document.createElement('div');
				head.className = 'folder-head';

				const fHandle = document.createElement('span');
				fHandle.className = 'drag-handle';
				fHandle.textContent = '⋮⋮';
				fHandle.title = '按住拖动调整目录顺序';
				fHandle.addEventListener('mousedown', (e) => { e.stopPropagation(); card.draggable = true; });
				fHandle.addEventListener('mouseup', () => { card.draggable = false; });

				card.addEventListener('dragstart', (e) => {
					if (dragState && dragState.kind === 'task') return;
					dragState = { kind: 'folder', id: folder.id };
					card.classList.add('dragging');
					e.dataTransfer.effectAllowed = 'move';
					e.dataTransfer.setData('text/plain', 'folder:' + folder.id);
				});
				card.addEventListener('dragend', () => {
					card.draggable = false;
					card.classList.remove('dragging');
					dragState = null;
					shadow.querySelectorAll('.drop-before, .drop-target').forEach((el) => {
						el.classList.remove('drop-before', 'drop-target');
					});
				});
				card.addEventListener('dragover', (e) => {
					if (!dragState) return;
					e.preventDefault();
					if (dragState.kind === 'folder' && dragState.id !== folder.id) {
						card.classList.add('drop-before');
					} else if (dragState.kind === 'task') {
						card.classList.add('drop-target');
					}
				});
				card.addEventListener('dragleave', () => {
					card.classList.remove('drop-before', 'drop-target');
				});
				card.addEventListener('drop', (e) => {
					if (!dragState) return;
					e.preventDefault();
					e.stopPropagation();
					card.classList.remove('drop-before', 'drop-target');
					if (dragState.kind === 'folder') {
						moveFolder(dragState.id, folder.id);
					} else if (dragState.kind === 'task') {
						moveTask(dragState.id, folder.id, '');
					}
				});

				const chevron = document.createElement('span');
				chevron.className = 'folder-chevron';
				chevron.textContent = folder.collapsed ? '▸' : '▾';
				chevron.title = folder.collapsed ? '展开目录' : '收起目录';

				const title = document.createElement('span');
				title.className = 'folder-title';
				title.textContent = folder.name;

				const fTasks = planDoc.tasks.filter((t) => t.folderId === folder.id);
				const fEnabled = fTasks.filter((t) => t.enabled).length;

				const fCb = document.createElement('input');
				fCb.type = 'checkbox';
				fCb.title = '一键全选 / 全不选本目录任务';
				fCb.checked = fTasks.length > 0 && fEnabled === fTasks.length;
				fCb.indeterminate = fEnabled > 0 && fEnabled < fTasks.length;
				fCb.addEventListener('click', (e) => e.stopPropagation());
				fCb.addEventListener('change', (e) => {
					e.stopPropagation();
					const checked = fCb.checked;
					planDoc.tasks.forEach((t) => {
						if (t.folderId === folder.id) t.enabled = checked;
					});
					savePlanDoc();
					renderPlanList();
				});

				const badge = document.createElement('span');
				badge.className = 'folder-badge';
				badge.textContent = fEnabled + '/' + fTasks.length;

				const ops = document.createElement('div');
				ops.className = 'task-ops';
				const btnFEdit = document.createElement('button');
				btnFEdit.className = 'op-btn';
				btnFEdit.textContent = '改';
				btnFEdit.title = '重命名目录';
				btnFEdit.addEventListener('click', (e) => {
					e.stopPropagation();
					editingFolderId = (editingFolderId === folder.id) ? '' : folder.id;
					editingTaskId = '';
					renderPlanList();
				});
				const btnFDel = document.createElement('button');
				btnFDel.className = 'op-btn op-del';
				btnFDel.textContent = '删';
				btnFDel.title = '删除目录（目录内任务将移回未分组区）';
				btnFDel.addEventListener('click', (e) => {
					e.stopPropagation();
					planDoc.tasks.forEach((t) => { if (t.folderId === folder.id) t.folderId = ''; });
					const fi = planDoc.folders.findIndex((x) => x.id === folder.id);
					if (fi >= 0) planDoc.folders.splice(fi, 1);
					if (editingFolderId === folder.id) editingFolderId = '';
					savePlanDoc();
					renderPlanList();
				});
				ops.appendChild(btnFEdit);
				ops.appendChild(btnFDel);

				head.addEventListener('click', () => {
					const cur = planDoc.folders.find((x) => x.id === folder.id);
					if (!cur) return;
					cur.collapsed = !cur.collapsed;
					savePlanDoc();
					renderPlanList();
				});

				head.appendChild(fHandle);
				head.appendChild(chevron);
				head.appendChild(fCb);
				head.appendChild(title);
				head.appendChild(badge);
				head.appendChild(ops);
				card.appendChild(head);

				if (editingFolderId === folder.id) {
					const editRow = document.createElement('div');
					editRow.className = 'task-edit-row';
					editRow.style.padding = '6px 8px';
					const fIpt = document.createElement('input');
					fIpt.type = 'text';
					fIpt.className = 'task-edit-input';
					fIpt.value = folder.name || '';
					fIpt.placeholder = '输入目录名称';
					const saveFName = () => {
						const nv = fIpt.value.trim();
						const cur = planDoc.folders.find((x) => x.id === folder.id);
						if (nv && cur) {
							cur.name = nv;
							savePlanDoc();
						}
						editingFolderId = '';
						renderPlanList();
					};
					fIpt.addEventListener('keydown', (e) => {
						if (e.key === 'Enter') saveFName();
						if (e.key === 'Escape') { editingFolderId = ''; renderPlanList(); }
					});
					const okB = document.createElement('button');
					okB.className = 'op-btn';
					okB.textContent = '确定';
					okB.addEventListener('click', saveFName);
					const clB = document.createElement('button');
					clB.className = 'op-btn';
					clB.textContent = '取消';
					clB.addEventListener('click', () => { editingFolderId = ''; renderPlanList(); });
					editRow.appendChild(fIpt);
					editRow.appendChild(okB);
					editRow.appendChild(clB);
					card.appendChild(editRow);
					setTimeout(() => { fIpt.focus(); fIpt.select(); }, 0);
				}

				const body = document.createElement('div');
				body.className = 'folder-body' + (folder.collapsed ? ' collapsed' : '');
				if (fTasks.length === 0) {
					const empty = document.createElement('div');
					empty.className = 'folder-empty';
					empty.textContent = '拖动任务到此目录';
					body.appendChild(empty);
				} else {
					fTasks.forEach((t) => body.appendChild(createTaskRow(t)));
				}
				card.appendChild(body);
				planList.appendChild(card);
			});
		}

		function loadPlanTasks() {
			if (typeof window.__gbfPlanGet !== 'function') return;
			window.__gbfPlanGet().then((raw) => {
				if (!raw) return;
				const parsed = JSON.parse(raw);
				if (Array.isArray(parsed)) {
					planDoc = { folders: [], tasks: parsed };
				} else if (parsed && Array.isArray(parsed.tasks)) {
					planDoc = { folders: parsed.folders || [], tasks: parsed.tasks || [] };
				}
				renderPlanList();
			}).catch(() => {});
		}

		// 救援规划配置读写与绑定
		let assistCfg = { targetCount: 10, minBossHP: 0, maxMembers: 0, maxBP: 0, battleMode: 'finish', exitAfterTurns: 2 };
		const aCnt = shadow.getElementById('a-cnt');
		const aHp = shadow.getElementById('a-hp');
		const aMem = shadow.getElementById('a-mem');
		const aBp = shadow.getElementById('a-bp');
		const aTurn = shadow.getElementById('a-turn');
		const aModeRadios = shadow.querySelectorAll('input[name="a-mode"]');

		function updateAssistBadge() {
			const modeMap = { finish: '打完', turn_exit: assistCfg.exitAfterTurns + 'T退', wanpan: '摸一下' };
			assistBadge.textContent = assistCfg.targetCount + '次·' + (modeMap[assistCfg.battleMode] || '打完') + ' ▶';
		}

		function syncAssistInputs() {
			aCnt.value = String(assistCfg.targetCount || 10);
			aHp.value = String(assistCfg.minBossHP || 0);
			aMem.value = String(assistCfg.maxMembers || 0);
			aBp.value = String(assistCfg.maxBP || 0);
			aTurn.value = String(assistCfg.exitAfterTurns || 2);
			aModeRadios.forEach((r) => { r.checked = (r.value === assistCfg.battleMode); });
			updateAssistBadge();
		}

		function saveAssistConfig() {
			updateAssistBadge();
			if (typeof window.__gbfAssistSave !== 'function') return;
			window.__gbfAssistSave(JSON.stringify(assistCfg)).catch(() => {});
		}

		function loadAssistConfig() {
			if (typeof window.__gbfAssistGet !== 'function') return;
			window.__gbfAssistGet().then((raw) => {
				if (!raw) return;
				assistCfg = Object.assign(assistCfg, JSON.parse(raw));
				syncAssistInputs();
			}).catch(() => {});
		}

		const bindNum = (ipt, decBtn, incBtn, key, minV, maxV, step) => {
			const apply = (v) => {
				let n = parseInt(v, 10);
				if (!isFinite(n)) n = minV;
				if (n < minV) n = minV;
				if (n > maxV) n = maxV;
				assistCfg[key] = n;
				ipt.value = String(n);
				saveAssistConfig();
			};
			decBtn.addEventListener('click', (e) => { e.preventDefault(); apply((assistCfg[key] || 0) - step); });
			incBtn.addEventListener('click', (e) => { e.preventDefault(); apply((assistCfg[key] || 0) + step); });
			ipt.addEventListener('change', () => apply(ipt.value));
		};
		bindNum(aCnt, shadow.getElementById('a-cnt-dec'), shadow.getElementById('a-cnt-inc'), 'targetCount', 1, 999, 1);
		bindNum(aHp, shadow.getElementById('a-hp-dec'), shadow.getElementById('a-hp-inc'), 'minBossHP', 0, 100, 10);
		bindNum(aMem, shadow.getElementById('a-mem-dec'), shadow.getElementById('a-mem-inc'), 'maxMembers', 0, 30, 1);
		bindNum(aTurn, shadow.getElementById('a-turn-dec'), shadow.getElementById('a-turn-inc'), 'exitAfterTurns', 1, 99, 1);
		aBp.addEventListener('change', () => { assistCfg.maxBP = parseInt(aBp.value, 10) || 0; saveAssistConfig(); });
		aModeRadios.forEach((r) => {
			r.addEventListener('change', () => {
				if (r.checked) { assistCfg.battleMode = r.value; saveAssistConfig(); }
			});
		});

		function renderLiveStatus(st) {
			if (!st) return;
			syncToolEntryButton(!!st.running);
			if (st.running && st.mode === 'self') {
				btnRun.textContent = '【停止自发】';
				btnRun.classList.remove('btn-run-off');
				btnRun.classList.add('btn-run-on');
			} else {
				btnRun.textContent = '【开始自发】';
				btnRun.classList.remove('btn-run-on');
				btnRun.classList.add('btn-run-off');
			}
			if (st.running && st.mode === 'assist') {
				btnRunAssist.textContent = '【停止救援】';
				btnRunAssist.classList.remove('btn-run-off');
				btnRunAssist.classList.add('btn-run-on');
			} else {
				btnRunAssist.textContent = '【开始救援】';
				btnRunAssist.classList.remove('btn-run-on');
				btnRunAssist.classList.add('btn-run-off');
			}

			procMeta.innerHTML =
				'<div>状态：<b>' + (st.state || '空闲') + '</b>' +
				(st.queueTotal > 0 ? ' （队列 ' + st.queueIndex + '/' + st.queueTotal + '）' : '') + '</div>' +
				(st.overallResult ? '<div>总记录：<b>' + st.overallResult + '</b></div>' : '') +
				'<div>当前任务：' + (st.currentTask || '无') +
				(st.target > 0 ? '（成功 ' + (st.succeeded || 0) + ' / 失败 ' + (st.failed || 0) + ' / 目标 ' + st.target + '）' : '') + '</div>' +
				'<div>当前步骤：' + (st.currentStep || '等待启动') + '</div>';

			if (Array.isArray(st.summaries) && st.summaries.length > 0) {
				procSummary.style.display = 'block';
				procSummary.innerHTML = '<div style="color:#8b949e;margin-bottom:4px">本次任务总记录：</div>' +
					st.summaries.map((s) => {
						let cls = 'sum-run';
						if (s.status === '全部成功') cls = 'sum-ok';
						else if (s.status === '已达上限') cls = 'sum-warn';
						else if (s.failed > 0 || s.status === '已暂停' || s.status === '全部失败') cls = 'sum-fail';
						return '<div class="sum-row"><span>' + s.name + '（成功 ' + s.succeeded + ' / 失败 ' + s.failed + ' / 目标 ' + s.target + '）</span>' +
							'<span class="' + cls + '">' + s.status + '</span></div>';
					}).join('');
			} else {
				procSummary.style.display = 'none';
			}

			if (Array.isArray(st.logs) && st.logs.length > 0) {
				const atBottom = procLogs.scrollHeight - procLogs.scrollTop - procLogs.clientHeight < 28;
				procLogs.textContent = st.logs.join('\n');
				if (atBottom) procLogs.scrollTop = procLogs.scrollHeight;
			} else {
				procLogs.textContent = '暂无执行日志';
			}
		}

		function pollDebugStatus() {
			if (typeof window.__gbfDebugStatus !== 'function') return;
			window.__gbfDebugStatus().then((raw) => {
				if (!raw) return;
				const st = JSON.parse(raw);
				const wasActive = debugActive;
				debugUISync(st);
				if (!wasActive && st.active) {
					sendPageSnapshot('debug_auto_start');
				}
			}).catch(() => {});
		}

		function pollPlanStatus() {
			if (typeof window.__gbfPlanStatus !== 'function') return;
			window.__gbfPlanStatus().then((raw) => {
				if (raw) renderLiveStatus(JSON.parse(raw));
			}).catch(() => {});
			pollDebugStatus();
		}

		btnRun.addEventListener('click', async () => {
			if (typeof window.__gbfPlanToggle !== 'function') return;
			try {
				const raw = await window.__gbfPlanToggle();
				if (raw) renderLiveStatus(JSON.parse(raw));
				pollDebugStatus();
			} catch (_) {}
		});

		btnRunAssist.addEventListener('click', async () => {
			if (typeof window.__gbfAssistToggle !== 'function') return;
			try {
				const raw = await window.__gbfAssistToggle();
				if (raw) renderLiveStatus(JSON.parse(raw));
				pollDebugStatus();
			} catch (_) {}
		});

		btnDebug.addEventListener('click', async () => {
			if (typeof window.__gbfDebugToggle !== 'function') return;
			try {
				const raw = await window.__gbfDebugToggle();
				const st = JSON.parse(raw);
				debugUISync(st);
				if (st.active) sendPageSnapshot('debug_start');
			} catch (err) {
				debugStatus.textContent = '切换失败: ' + (err && err.message ? err.message : String(err));
			}
		});

		shadow.getElementById('z-minus').addEventListener('click', () => setZoom(currentZoom - 0.05, true));
		shadow.getElementById('z-plus').addEventListener('click', () => setZoom(currentZoom + 0.05, true));
		zRange.addEventListener('input', () => setZoom(Number(zRange.value) / 100, true));
		zInput.addEventListener('change', () => setZoom(Number(zInput.value) / 100, true));
		shadow.querySelectorAll('[data-z]').forEach((b) => {
			b.addEventListener('click', () => setZoom(Number(b.dataset.z) / 100, true));
		});

		shadow.getElementById('b-minus').addEventListener('click', () => setBrightness(currentBrightness - 0.05, true));
		shadow.getElementById('b-plus').addEventListener('click', () => setBrightness(currentBrightness + 0.05, true));
		bRange.addEventListener('input', () => setBrightness(Number(bRange.value) / 100, true));
		bInput.addEventListener('change', () => setBrightness(Number(bInput.value) / 100, true));
		shadow.querySelectorAll('[data-b]').forEach((b) => {
			b.addEventListener('click', () => setBrightness(Number(b.dataset.b) / 100, true));
		});

		document.body.appendChild(host);

		// 书签管理视图逻辑（统一由右侧侧边栏管理，与 Dock 实时联动）
		let bmSnap = { data: [], config: { position: 'left', hideDelay: 10, animation: true, margin: 4, size: 2, align: 'left', mixed: 'yes' } };
		let bmEditIdx = -1;
		const bmTabList = shadow.getElementById('bm-tab-list');
		const bmTabOpt = shadow.getElementById('bm-tab-opt');
		const bmPaneList = shadow.getElementById('bm-pane-list');
		const bmPaneOpt = shadow.getElementById('bm-pane-opt');
		const bmListBox = shadow.getElementById('bm-list-box');
		const bmForm = shadow.getElementById('bm-form');
		const bmFName = shadow.getElementById('bm-f-name');
		const bmFUrl = shadow.getElementById('bm-f-url');
		const bmFBg = shadow.getElementById('bm-f-bg');
		const bmFIdx = shadow.getElementById('bm-f-idx');
		const bmFParent = shadow.getElementById('bm-f-parent');
		const bmOPos = shadow.getElementById('bm-o-pos');
		const bmOMode = shadow.getElementById('bm-o-mode');
		const bmOMargin = shadow.getElementById('bm-o-margin');
		const bmOSize = shadow.getElementById('bm-o-size');
		const bmOAlign = shadow.getElementById('bm-o-align');
		const bmOMixed = shadow.getElementById('bm-o-mixed');
		const bmOAnim = shadow.getElementById('bm-o-anim');

		bmTabList.addEventListener('click', () => {
			bmTabList.classList.add('active'); bmTabOpt.classList.remove('active');
			bmPaneList.classList.add('active'); bmPaneOpt.classList.remove('active');
		});
		bmTabOpt.addEventListener('click', () => {
			bmTabOpt.classList.add('active'); bmTabList.classList.remove('active');
			bmPaneOpt.classList.add('active'); bmPaneList.classList.remove('active');
		});

		function syncBmOptionsUI() {
			const c = bmSnap.config || {};
			bmOPos.value = c.position === 'right' ? 'right' : 'left';
			const hd = c.hideDelay | 0;
			bmOMode.value = (hd === -2 || hd === -1 || hd === 0) ? String(hd) : '10';
			bmOMargin.value = String(c.margin | 0);
			bmOSize.value = String(c.size || 2);
			bmOAlign.value = c.align || 'left';
			bmOMixed.value = c.mixed === 'no' ? 'no' : 'yes';
			bmOAnim.value = c.animation === false ? 'close' : 'open';
		}

		function saveBookmarks() {
			if (typeof window.__gbfBookmarkApplySnapshot === 'function') {
				window.__gbfBookmarkApplySnapshot(bmSnap);
			}
			bmBadge.textContent = '共 ' + (bmSnap.data ? bmSnap.data.length : 0) + ' 个 ▶';
			if (typeof window.__gbfBookmarkSave !== 'function') return;
			window.__gbfBookmarkSave(JSON.stringify(bmSnap)).then((raw) => {
				if (raw) {
					bmSnap = JSON.parse(raw);
					if (typeof window.__gbfBookmarkApplySnapshot === 'function') {
						window.__gbfBookmarkApplySnapshot(bmSnap);
					}
					renderBookmarkManagerList();
				}
			}).catch(() => {});
		}

		function renderBookmarkManagerList() {
			const items = Array.isArray(bmSnap.data) ? bmSnap.data : [];
			bmBadge.textContent = '共 ' + items.length + ' 个 ▶';
			bmListBox.innerHTML = '';
			if (!items.length) {
				bmListBox.innerHTML = '<div class="hint">暂无书签，点击右上角「+ 添加」创建</div>';
				return;
			}
			items.forEach((it, idx) => {
				const row = document.createElement('div');
				row.className = 'bm-row';
				const sw = document.createElement('span');
				sw.className = 'bm-swatch';
				sw.style.background = it.background || '#297fc8';
				const info = document.createElement('div');
				info.className = 'bm-info';
				const nm = document.createElement('div');
				nm.className = 'bm-name';
				nm.textContent = (it.parent ? '[' + it.parent + '→' + it.index + '] ' : '[' + it.index + '] ') + (it.name || 'NoName');
				const ur = document.createElement('div');
				ur.className = 'bm-url';
				ur.textContent = it.url || '';
				info.appendChild(nm);
				info.appendChild(ur);

				const ops = document.createElement('div');
				ops.className = 'task-ops';
				const bEdit = document.createElement('button');
				bEdit.className = 'op-btn';
				bEdit.textContent = '改';
				bEdit.addEventListener('click', () => {
					bmEditIdx = idx;
					bmFName.value = it.name || '';
					bmFUrl.value = it.url || '';
					bmFBg.value = it.background || '#297fc8';
					bmFIdx.value = String(it.index || 1);
					bmFParent.value = String(it.parent || 0);
					bmForm.classList.add('open');
					bmFName.focus();
				});
				const bDel = document.createElement('button');
				bDel.className = 'op-btn op-del';
				bDel.textContent = '删';
				bDel.addEventListener('click', () => {
					bmSnap.data.splice(idx, 1);
					saveBookmarks();
					renderBookmarkManagerList();
				});
				ops.appendChild(bEdit);
				ops.appendChild(bDel);

				row.appendChild(sw);
				row.appendChild(info);
				row.appendChild(ops);
				bmListBox.appendChild(row);
			});
		}

		function loadBookmarks() {
			if (typeof window.__gbfBookmarkLoad !== 'function') return;
			window.__gbfBookmarkLoad().then((raw) => {
				if (!raw) return;
				bmSnap = JSON.parse(raw);
				syncBmOptionsUI();
				renderBookmarkManagerList();
			}).catch(() => {});
		}

		shadow.getElementById('btn-bm-add').addEventListener('click', () => {
			bmTabList.click();
			bmEditIdx = -1;
			bmFName.value = '';
			bmFUrl.value = location.hash || '#mypage';
			bmFBg.value = '#297fc8';
			const used = new Set((bmSnap.data || []).filter((x) => !x.parent).map((x) => x.index));
			let nx = 1;
			while (used.has(nx) && nx < 100) nx++;
			bmFIdx.value = String(nx);
			bmFParent.value = '0';
			bmForm.classList.add('open');
			bmFName.focus();
		});
		shadow.getElementById('bm-f-cancel').addEventListener('click', () => bmForm.classList.remove('open'));
		shadow.getElementById('bm-f-save').addEventListener('click', () => {
			const url = bmFUrl.value.trim();
			if (!url) return;
			const item = {
				name: bmFName.value.trim() || url.replace(/^#/, ''),
				url: url,
				background: bmFBg.value || '#297fc8',
				index: parseInt(bmFIdx.value, 10) || 1,
				parent: parseInt(bmFParent.value, 10) || 0
			};
			if (bmEditIdx >= 0 && bmEditIdx < bmSnap.data.length) {
				bmSnap.data[bmEditIdx] = item;
			} else {
				bmSnap.data.push(item);
			}
			bmForm.classList.remove('open');
			saveBookmarks();
			renderBookmarkManagerList();
		});

		const onBmOptChange = () => {
			bmSnap.config = {
				position: bmOPos.value,
				hideDelay: parseInt(bmOMode.value, 10),
				margin: parseInt(bmOMargin.value, 10) || 0,
				size: parseInt(bmOSize.value, 10) || 2,
				align: bmOAlign.value,
				mixed: bmOMixed.value,
				animation: bmOAnim.value === 'open'
			};
			saveBookmarks();
		};
		[bmOPos, bmOMode, bmOMargin, bmOSize, bmOAlign, bmOMixed, bmOAnim].forEach((el) => {
			el.addEventListener('change', onBmOptChange);
		});

		shadow.getElementById('bm-ipt-import').addEventListener('change', function () {
			if (!this.files || !this.files.length) return;
			const reader = new FileReader();
			reader.onload = (ev) => {
				try {
					const obj = JSON.parse(ev.target.result);
					if (Array.isArray(obj.data)) bmSnap.data = obj.data;
					if (obj.config) Object.assign(bmSnap.config, obj.config);
					syncBmOptionsUI();
					saveBookmarks();
					renderBookmarkManagerList();
				} catch (_) {}
			};
			reader.readAsText(this.files[0]);
		});
		shadow.getElementById('btn-bm-export').addEventListener('click', () => {
			if (typeof window.__gbfBookmarkExport === 'function') {
				window.__gbfBookmarkExport().catch(() => {});
			}
		});

		// 保留点击穿透辅助，确保自动化点击游戏元素绝不被侧边栏或书签栏误拦截
		window.__gbfSetOverlayPassthrough = (on) => {
			host.style.pointerEvents = on ? 'none' : 'auto';
			for (const el of shadow.children) {
				if (el.tagName !== 'STYLE') el.classList.toggle('passthrough', !!on);
			}
			if (typeof window.__gbfBookmarkPassthrough === 'function') {
				window.__gbfBookmarkPassthrough(on);
			}
		};

		// 同步 Go 端的所有状态（缩放/亮度、侧边栏展开态、自发/救援/书签、执行状态、Debug状态）
		loadSavedUISettings();
		loadPlanTasks();
		loadAssistConfig();
		loadBookmarks();
		pollPlanStatus();
		setInterval(pollPlanStatus, 1000);

		if (typeof window.__gbfDrawerState === 'function') {
			Promise.all([
				window.__gbfDrawerState().catch(() => false),
				typeof window.__gbfSubViewState === 'function' ? window.__gbfSubViewState().catch(() => false) : Promise.resolve(false)
			]).then(([open, subActive]) => {
				if (open && subActive) {
					drawerMode = 'sub';
					try { sessionStorage.setItem(DRAWER_MODE_KEY, 'sub'); } catch (_) {}
				} else if (open && !subActive && drawerMode === 'sub') {
					drawerMode = 'tool';
					try { sessionStorage.setItem(DRAWER_MODE_KEY, 'tool'); } catch (_) {}
				}
				drawerUISync(!!open);
			}).catch(() => {});
		}
		if (typeof window.__gbfDebugStatus === 'function') {
			window.__gbfDebugStatus().then((raw) => {
				const st = JSON.parse(raw);
				debugUISync(st);
				if (st.active) schedulePageSnapshot('page_load', 800);
			}).catch(() => {});
		}
	}

	ensureCleanCSS();
	if (document.readyState === 'loading') {
		document.addEventListener('DOMContentLoaded', ensureDrawer);
	} else {
		ensureDrawer();
	}
	setInterval(ensureDrawer, 1000);
})();`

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
