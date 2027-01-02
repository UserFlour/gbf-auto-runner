//go:build windows

package browser

import (
	"encoding/json"
	"fmt"
	"path/filepath"

	"gbf-auto-runner/internal/bookmark"
)

// bookmarkDockInitJS renders a clean, Shadow DOM isolated bookmark strip dock
// that coordinates seamlessly with the right tool sidebar, bottom tool button, and page zoom.
const bookmarkDockInitJS = `(() => {
	if (window.top !== window.self) return;

	const DOCK_HOST_ID = '__gbf-bm-dock-host';

	let state = {
		data: [],
		config: {
			position: 'left',
			hideDelay: 10,
			animation: true,
			margin: 4,
			size: 2,
			align: 'left',
			mixed: 'yes'
		}
	};

	let layout = {
		drawerOpen: false,
		drawerMode: 'tool',
		scaledPanelWidth: 0,
		zoom: 1.0
	};

	let hideTimer = null;
	let dockShadow = null;
	let dockHost = null;

	const fontColor = (rgb) => {
		if (!rgb || rgb[0] !== '#') return '#fff';
		const str = rgb.slice(1);
		let r = 0, g = 0, b = 0;
		if (str.length === 6) {
			r = parseInt(str.slice(0, 2), 16);
			g = parseInt(str.slice(2, 4), 16);
			b = parseInt(str.slice(4, 6), 16);
		} else if (str.length === 3) {
			r = parseInt(str[0] + str[0], 16);
			g = parseInt(str[1] + str[1], 16);
			b = parseInt(str[2] + str[2], 16);
		}
		const lum = (0.299 * r + 0.587 * g + 0.114 * b) / 255;
		return lum > 0.68 ? '#111' : '#fff';
	};

	const sizeMetrics = (sz) => {
		if (sz === 1) return { w: 112, h: 36, fs: 14 };
		if (sz === 3) return { w: 72, h: 24, fs: 11 };
		return { w: 88, h: 30, fs: 12 };
	};

	function handleAction(item) {
		const u = (item.url || '').trim();
		if (!u || u === 'none') return;
		const targetSub = !!(layout.drawerOpen && layout.drawerMode === 'sub' && typeof window.__gbfSubViewAction === 'function');
		if (targetSub) {
			if (u === 'reload' || u === 'back' || u === 'forward' || u === 'back&forward') {
				window.__gbfSubViewAction(u, '').catch(() => {});
				return;
			}
			const fullUrl = u.startsWith('#') ? ('https://game.granbluefantasy.jp/' + u) : u;
			window.__gbfSubViewAction('navigate', fullUrl).catch(() => {});
			return;
		}
		if (u === 'reload') { location.reload(); return; }
		if (u === 'back') { history.back(); return; }
		if (u === 'forward') { history.forward(); return; }
		if (u === 'back&forward') { history.back(); setTimeout(() => history.forward(), 100); return; }
		if (u.startsWith('#')) {
			location.href = 'https://game.granbluefantasy.jp/' + u;
		} else {
			location.href = u;
		}
	}

	function scheduleHide(rail) {
		clearTimeout(hideTimer);
		const delay = Number(state.config.hideDelay);
		if (!rail) return;
		if (delay > 0) {
			hideTimer = setTimeout(() => {
				rail.classList.add('faded');
			}, delay * 1000);
		} else {
			rail.classList.remove('faded');
		}
	}

	function updateDockPosition() {
		if (!dockHost || !dockShadow) return;
		const cfg = state.config || {};
		const z = layout.zoom > 0 ? layout.zoom : 1.0;
		const m = sizeMetrics(cfg.size | 0);
		const isRight = cfg.position === 'right';
		const isFull = (cfg.hideDelay | 0) === -2;
		const isAutoHide = (cfg.hideDelay | 0) === 0;
		const tabW = isFull ? Math.max(44, m.w - 20) : m.w;
		const margin = Math.max(0, Math.min(tabW, cfg.margin | 0));
		const peekOffset = isFull ? 0 : (tabW - margin);

		// Reserve space below for the bottom-right【副界面】【太郎】【工具】buttons so bookmarks never cover them.
		const bottomReserve = Math.round(164 / z);
		dockHost.style.zoom = String(z);
		dockHost.style.top = '0px';
		dockHost.style.bottom = bottomReserve + 'px';

		if (isRight) {
			// In sub-view mode, the main WebView2 is already natively split to the left half,
			// so right=0 sits cleanly along the divider without shifting into the left game screen.
			const rightBase = (layout.drawerOpen && layout.drawerMode !== 'sub')
				? Math.round(layout.scaledPanelWidth / z)
				: 0;
			dockHost.style.left = 'auto';
			dockHost.style.right = rightBase + 'px';
		} else {
			dockHost.style.right = 'auto';
			dockHost.style.left = '0px';
		}

		const subTip = dockShadow.getElementById('bm-sub-tip');
		if (subTip) {
			subTip.style.display = (layout.drawerOpen && layout.drawerMode === 'sub') ? 'block' : 'none';
		}

		const dyn = dockShadow.getElementById('bm-dyn-style');
		if (!dyn) return;

		const animCSS = cfg.animation ? 'transition: transform 0.16s ease, opacity 0.18s ease;' : 'transition: none;';
		const hiddenTx = isRight ? ('translateX(' + peekOffset + 'px)') : ('translateX(-' + peekOffset + 'px)');
		const alignVal = (cfg.align === 'center' || cfg.align === 'right') ? cfg.align : 'left';
		const radiusCSS = isRight ? 'border-radius: 6px 0 0 6px;' : 'border-radius: 0 6px 6px 0;';
		const subSideCSS = isRight
			? 'right: calc(100% + 4px); left: auto;'
			: 'left: calc(100% + 4px); right: auto;';

		dyn.textContent = ` + "`" + `
			.rail {
				width: ${tabW}px;
				transform: ${hiddenTx};
				${animCSS}
				opacity: ${isAutoHide ? '0' : '1'};
			}
			.rail.faded {
				opacity: 0;
			}
			.rail:hover,
			.rail:focus-within {
				transform: translateX(0px) !important;
				opacity: 1 !important;
			}
			.tab-wrap {
				justify-content: ${isRight ? 'flex-end' : 'flex-start'};
			}
			.tab {
				width: ${tabW}px;
				height: ${m.h}px;
				line-height: ${m.h}px;
				font-size: ${m.fs}px;
				text-align: ${alignVal};
				padding: ${isFull ? '0 5px' : '0 8px'};
				${radiusCSS}
			}
			.tab.stagger {
				width: ${Math.max(40, tabW - 6)}px;
			}
			.rail:hover .tab.stagger {
				width: ${tabW}px;
			}
			.sub-pop {
				${subSideCSS}
			}
		` + "`" + `;
	}

	function renderDock() {
		if (!dockShadow) return;
		const rail = dockShadow.getElementById('bm-rail');
		if (!rail) return;
		const tipEl = dockShadow.getElementById('bm-sub-tip');
		rail.innerHTML = '';
		if (tipEl) rail.appendChild(tipEl);

		const all = Array.isArray(state.data) ? state.data : [];
		const parents = all.filter((it) => !it.parent).sort((a, b) => (a.index || 0) - (b.index || 0));
		const childrenByParent = new Map();
		all.filter((it) => !!it.parent).sort((a, b) => (a.index || 0) - (b.index || 0)).forEach((ch) => {
			const pid = ch.parent | 0;
			if (!childrenByParent.has(pid)) childrenByParent.set(pid, []);
			childrenByParent.get(pid).push(ch);
		});

		const mixed = state.config && state.config.mixed === 'yes';

		parents.forEach((item, idx) => {
			const wrap = document.createElement('div');
			wrap.className = 'tab-wrap';

			const bg = item.background || '#297fc8';
			const fg = item.color || fontColor(bg);
			const kids = childrenByParent.get(item.index | 0) || [];

			const tab = document.createElement('button');
			tab.type = 'button';
			tab.className = 'tab' + (mixed && idx % 2 === 1 ? ' stagger' : '');
			tab.style.background = bg;
			tab.style.color = fg;
			tab.title = item.name + (item.url && item.url !== 'none' ? ' (' + item.url + ')' : '');
			tab.textContent = (kids.length > 0 ? '▸ ' : '') + (item.name || 'NoName');
			tab.addEventListener('click', (e) => {
				e.preventDefault();
				e.stopPropagation();
				handleAction(item);
			});
			wrap.appendChild(tab);

			if (kids.length > 0) {
				const sub = document.createElement('div');
				sub.className = 'sub-pop';
				kids.forEach((ch) => {
					const cBg = ch.background || '#297fc8';
					const cFg = ch.color || fontColor(cBg);
					const cBtn = document.createElement('button');
					cBtn.type = 'button';
					cBtn.className = 'sub-tab';
					cBtn.style.background = cBg;
					cBtn.style.color = cFg;
					cBtn.textContent = ch.name || 'NoName';
					cBtn.title = ch.url || '';
					cBtn.addEventListener('click', (e) => {
						e.preventDefault();
						e.stopPropagation();
						handleAction(ch);
					});
					sub.appendChild(cBtn);
				});
				wrap.appendChild(sub);
			}

			rail.appendChild(wrap);
		});

		updateDockPosition();
		scheduleHide(rail);
	}

	async function mountBookmarkDock() {
		if (!document.body || document.getElementById(DOCK_HOST_ID)) return;

		if (typeof window.__gbfBookmarkLoad === 'function') {
			try {
				const raw = await window.__gbfBookmarkLoad();
				if (raw) state = JSON.parse(raw);
			} catch (_) {}
		}

		const host = document.createElement('div');
		host.id = DOCK_HOST_ID;
		host.style.cssText = 'position:fixed;top:0;bottom:64px;left:0;z-index:2147483644;pointer-events:none;overflow:visible;';

		const shadow = host.attachShadow({ mode: 'open' });
		shadow.innerHTML = ` + "`" + `
			<style>
				* { box-sizing: border-box; }
				.passthrough, .passthrough * { pointer-events: none !important; }
				.rail {
					height: 100%;
					display: flex;
					flex-direction: column;
					gap: 4px;
					padding: 8px 0;
					pointer-events: auto;
					overflow-y: visible;
					font-family: "Segoe UI", "Microsoft YaHei", sans-serif;
				}
				.tab-wrap {
					position: relative;
					display: flex;
					align-items: center;
				}
				.tab {
					appearance: none;
					border: 1px solid rgba(0, 0, 0, 0.25);
					padding: 0 8px;
					font-weight: 600;
					font-family: inherit;
					white-space: nowrap;
					overflow: hidden;
					text-overflow: ellipsis;
					cursor: pointer;
					box-shadow: 0 2px 6px rgba(0, 0, 0, 0.35);
					transition: filter 0.12s ease, width 0.15s ease;
				}
				.tab:hover { filter: brightness(1.08); }
				.tab:active { filter: brightness(0.9); }
				.sub-pop {
					position: absolute;
					top: 0;
					display: none;
					flex-direction: column;
					gap: 3px;
					padding: 4px;
					background: rgba(20, 24, 32, 0.96);
					border: 1px solid rgba(255, 255, 255, 0.18);
					border-radius: 6px;
					box-shadow: 0 6px 18px rgba(0, 0, 0, 0.55);
					z-index: 10;
					min-width: 104px;
				}
				.tab-wrap:hover > .sub-pop {
					display: flex;
				}
				.sub-tab {
					appearance: none;
					border: 1px solid rgba(0, 0, 0, 0.25);
					border-radius: 4px;
					padding: 4px 10px;
					font-size: 12px;
					font-weight: 600;
					font-family: inherit;
					text-align: left;
					white-space: nowrap;
					cursor: pointer;
				}
				.sub-tab:hover { filter: brightness(1.1); }
				.sub-tip {
					display: none;
					font-size: 10px;
					font-weight: 700;
					text-align: center;
					padding: 3px 4px;
					border-radius: 4px;
					background: rgba(14, 116, 144, 0.94);
					color: #cffafe;
					border: 1px solid rgba(56, 189, 248, 0.65);
					box-shadow: 0 2px 6px rgba(0, 0, 0, 0.35);
					white-space: nowrap;
					pointer-events: none;
				}
			</style>
			<style id="bm-dyn-style"></style>
			<div class="rail" id="bm-rail" title="右键点击可打开右侧【书签管理】">
				<div class="sub-tip" id="bm-sub-tip">↗ 副界面</div>
			</div>
		` + "`" + `;

		const rail = shadow.getElementById('bm-rail');
		rail.addEventListener('contextmenu', (e) => {
			e.preventDefault();
			e.stopPropagation();
			if (typeof window.__gbfOpenBookmarkManager === 'function') {
				window.__gbfOpenBookmarkManager();
			}
		});
		rail.addEventListener('mouseenter', () => {
			clearTimeout(hideTimer);
			rail.classList.remove('faded');
		});
		rail.addEventListener('mouseleave', () => scheduleHide(rail));

		dockHost = host;
		dockShadow = shadow;
		document.body.appendChild(host);

		// Sync initial layout with tool sidebar if available.
		if (typeof window.__gbfGetLayoutState === 'function') {
			try {
				const st = window.__gbfGetLayoutState();
				if (st) Object.assign(layout, st);
			} catch (_) {}
		}

		renderDock();
	}

	window.__gbfBookmarkApplySnapshot = (snap) => {
		if (!snap) return;
		state = snap;
		renderDock();
	};

	window.__gbfBookmarkLayout = (opts) => {
		if (opts) Object.assign(layout, opts);
		updateDockPosition();
	};

	window.__gbfBookmarkPassthrough = (on) => {
		if (!dockShadow) return;
		const rail = dockShadow.getElementById('bm-rail');
		if (rail) rail.classList.toggle('passthrough', !!on);
	};

	if (document.readyState === 'loading') {
		document.addEventListener('DOMContentLoaded', mountBookmarkDock);
	} else {
		mountBookmarkDock();
	}
	setInterval(mountBookmarkDock, 1500);
})();`

// installBookmarks binds Go bookmark persistence handlers and injects the rewritten Shadow DOM bookmark dock.
func (h *Host) installBookmarks(store *bookmark.Store) error {
	if store == nil {
		return nil
	}

	if err := h.wv.Bind("__gbfBookmarkLoad", func() (string, error) {
		raw, err := json.Marshal(store.Snapshot())
		if err != nil {
			return "", err
		}
		return string(raw), nil
	}); err != nil {
		return fmt.Errorf("bind __gbfBookmarkLoad: %w", err)
	}

	if err := h.wv.Bind("__gbfBookmarkSave", func(payload string) (string, error) {
		if err := store.SaveJSON(payload); err != nil {
			return "", err
		}
		raw, err := json.Marshal(store.Snapshot())
		if err != nil {
			return "", err
		}
		return string(raw), nil
	}); err != nil {
		return fmt.Errorf("bind __gbfBookmarkSave: %w", err)
	}

	if err := h.wv.Bind("__gbfBookmarkExport", func() (string, error) {
		outPath := filepath.Join("data", "GBF-Bookmark-Config.json")
		return store.ExportTo(outPath)
	}); err != nil {
		return fmt.Errorf("bind __gbfBookmarkExport: %w", err)
	}

	h.wv.Init(bookmarkDockInitJS)
	return nil
}
