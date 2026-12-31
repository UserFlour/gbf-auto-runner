package tarou

// tarouGuestCSS hides Tarou cloud account login, membership redemption, logout, and transfer-code (引继码)
// controls while keeping all local guest statistics, raid heatmap, support summons, and item inventory.
const tarouGuestCSS = `
<style id="__tarou-local-guest-style">
  /* Hide cloud login / membership header section in UserInfo popup */
  body[data-tarou-view="UserInfo"] main > section > section:first-child {
    display: none !important;
  }
  /* Hide the second row (引继码) inside AccountSync while keeping the first row (玩家 ID) */
  body[data-tarou-view="UserInfo"] main > section > div.grid > div.flex-wrap {
    display: none !important;
  }
  /* Hide update download button and logout menu item in sidePanel UserAvatarMenu */
  .el-dropdown-menu__item.is-divided:last-child {
    display: none !important;
  }
</style>
`

// tarouShimJS polyfills Chrome Extension MV3 APIs (chrome.storage, chrome.runtime, chrome.tabs,
// chrome.windows, chrome.debugger, chrome.notifications, chrome.sidePanel, chrome.contextMenus)
// against our embedded Go local server on 127.0.0.1, and redirects all cloud API fetches to
// local-only endpoints (/__tarou_api/*) so zero cloud login or external upload ever occurs.
const tarouShimJS = `(() => {
	if (window.__TAROU_SHIM_INSTALLED__) return;
	window.__TAROU_SHIM_INSTALLED__ = true;

	const ORIGIN = location.origin;
	const BC_NAME = '__tarou_local_storage_bc';
	const bc = typeof BroadcastChannel !== 'undefined' ? new BroadcastChannel(BC_NAME) : null;

	// Mark popup view name on <body> for targeted Guest-mode CSS rules.
	const markView = () => {
		if (!document.body) return;
		const q = (location.search || '').replace(/^\?/, '');
		if (q) document.body.dataset.tarouView = q;
	};
	if (document.readyState === 'loading') {
		document.addEventListener('DOMContentLoaded', markView);
	} else {
		markView();
	}

	// 1. Synchronous bootstrap of persistent storage from local Go server (127.0.0.1, <1ms).
	const memStore = Object.create(null);
	const sessionStore = Object.create(null);
	try {
		const xhr = new XMLHttpRequest();
		xhr.open('GET', ORIGIN + '/__tarou_local/storage', false);
		xhr.send(null);
		if (xhr.status === 200 && xhr.responseText) {
			const parsed = JSON.parse(xhr.responseText);
			if (parsed && typeof parsed === 'object') {
				for (const [k, v] of Object.entries(parsed)) {
					memStore[k] = v;
				}
			}
		}
	} catch (err) {
		console.warn('[tarou-local] initial storage load failed:', err);
	}

	const storageListeners = new Set();
	function emitStorageChanges(changes, area) {
		if (!changes || !Object.keys(changes).length) return;
		for (const fn of Array.from(storageListeners)) {
			try { fn(changes, area || 'local'); } catch (_) {}
		}
	}

	if (bc) {
		bc.onmessage = (ev) => {
			const msg = ev.data;
			if (!msg || typeof msg !== 'object') return;
			if (msg.type === 'set' && msg.items) {
				const changes = {};
				for (const [k, newVal] of Object.entries(msg.items)) {
					const oldVal = memStore[k];
					if (oldVal === newVal) continue;
					memStore[k] = newVal;
					changes[k] = { oldValue: oldVal, newValue: newVal };
				}
				emitStorageChanges(changes, 'local');
			} else if (msg.type === 'remove' && Array.isArray(msg.keys)) {
				const changes = {};
				for (const k of msg.keys) {
					if (k in memStore) {
						const oldVal = memStore[k];
						delete memStore[k];
						changes[k] = { oldValue: oldVal, newValue: undefined };
					}
				}
				emitStorageChanges(changes, 'local');
			} else if (msg.type === 'clear') {
				const changes = {};
				for (const k of Object.keys(memStore)) {
					changes[k] = { oldValue: memStore[k], newValue: undefined };
					delete memStore[k];
				}
				emitStorageChanges(changes, 'local');
			}
		};
	}

	const origFetch = window.fetch.bind(window);

	async function persistPatch(bodyObj) {
		try {
			const res = await origFetch(ORIGIN + '/__tarou_local/storage', {
				method: 'POST',
				headers: { 'Content-Type': 'application/json' },
				body: JSON.stringify(bodyObj)
			});
			if (res.ok) {
				const resp = await res.json();
				if (resp && resp.synced && typeof resp.synced === 'object') {
					const changes = {};
					for (const [k, v] of Object.entries(resp.synced)) {
						if (memStore[k] !== v) {
							const oldVal = memStore[k];
							memStore[k] = v;
							changes[k] = { oldValue: oldVal, newValue: v };
						}
					}
					if (Object.keys(changes).length) {
						emitStorageChanges(changes, 'local');
						if (bc) bc.postMessage({ type: 'set', items: resp.synced });
					}
				}
			}
		} catch (_) {}
	}

	function makeCallbackOrPromise(promise, cb) {
		if (typeof cb === 'function') {
			promise.then((res) => cb(res), () => cb(undefined));
			return;
		}
		return promise;
	}

	const localArea = {
		getKeys(cb) {
			return makeCallbackOrPromise(Promise.resolve(Object.keys(memStore)), cb);
		},
		get(keys, cb) {
			const p = Promise.resolve().then(() => {
				const out = {};
				if (keys == null) {
					Object.assign(out, memStore);
				} else if (typeof keys === 'string') {
					if (keys in memStore) out[keys] = memStore[keys];
				} else if (Array.isArray(keys)) {
					for (const k of keys) {
						if (k in memStore) out[k] = memStore[k];
					}
				} else if (typeof keys === 'object') {
					for (const [k, defVal] of Object.entries(keys)) {
						out[k] = (k in memStore) ? memStore[k] : defVal;
					}
				}
				return out;
			});
			return makeCallbackOrPromise(p, cb);
		},
		set(items, cb) {
			const p = Promise.resolve().then(async () => {
				const changes = {};
				const patch = {};
				for (const [k, v] of Object.entries(items || {})) {
					// Protect local guest token from accidental clearing.
					if ((k === 'token' || k === 'accountToken') && !v) {
						continue;
					}
					const oldVal = memStore[k];
					memStore[k] = v;
					patch[k] = v;
					if (oldVal !== v) {
						changes[k] = { oldValue: oldVal, newValue: v };
					}
				}
				if (Object.keys(changes).length) {
					emitStorageChanges(changes, 'local');
					if (bc) bc.postMessage({ type: 'set', items: patch });
				}
				if (Object.keys(patch).length) {
					await persistPatch({ op: 'set', items: patch });
				}
			});
			return makeCallbackOrPromise(p, cb);
		},
		remove(keys, cb) {
			const list = Array.isArray(keys) ? keys : [keys];
			const p = Promise.resolve().then(async () => {
				const filtered = list.filter((k) => k !== 'token' && k !== 'accountToken' && k !== 'accountInfo');
				const changes = {};
				for (const k of filtered) {
					if (k in memStore) {
						changes[k] = { oldValue: memStore[k], newValue: undefined };
						delete memStore[k];
					}
				}
				if (Object.keys(changes).length) {
					emitStorageChanges(changes, 'local');
					if (bc) bc.postMessage({ type: 'remove', keys: filtered });
					await persistPatch({ op: 'remove', keys: filtered });
				}
			});
			return makeCallbackOrPromise(p, cb);
		},
		clear(cb) {
			const p = Promise.resolve().then(async () => {
				const changes = {};
				for (const k of Object.keys(memStore)) {
					if (k === 'token' || k === 'accountToken' || k === 'accountInfo') continue;
					changes[k] = { oldValue: memStore[k], newValue: undefined };
					delete memStore[k];
				}
				emitStorageChanges(changes, 'local');
				if (bc) bc.postMessage({ type: 'clear' });
				await persistPatch({ op: 'clear' });
			});
			return makeCallbackOrPromise(p, cb);
		}
	};

	const sessionArea = {
		get(keys, cb) {
			const out = {};
			if (typeof keys === 'string') {
				if (keys in sessionStore) out[keys] = sessionStore[keys];
			} else if (Array.isArray(keys)) {
				for (const k of keys) if (k in sessionStore) out[k] = sessionStore[k];
			} else if (keys && typeof keys === 'object') {
				for (const [k, def] of Object.entries(keys)) out[k] = (k in sessionStore) ? sessionStore[k] : def;
			} else {
				Object.assign(out, sessionStore);
			}
			return makeCallbackOrPromise(Promise.resolve(out), cb);
		},
		set(items, cb) {
			Object.assign(sessionStore, items || {});
			return makeCallbackOrPromise(Promise.resolve(), cb);
		},
		remove(keys, cb) {
			const list = Array.isArray(keys) ? keys : [keys];
			for (const k of list) delete sessionStore[k];
			return makeCallbackOrPromise(Promise.resolve(), cb);
		},
		clear(cb) {
			for (const k of Object.keys(sessionStore)) delete sessionStore[k];
			return makeCallbackOrPromise(Promise.resolve(), cb);
		}
	};

	function makeEvent() {
		const set = new Set();
		return {
			addListener: (fn) => { if (typeof fn === 'function') set.add(fn); },
			removeListener: (fn) => { set.delete(fn); },
			hasListener: (fn) => set.has(fn),
			_emit: (...args) => { for (const fn of Array.from(set)) { try { fn(...args); } catch (_) {} } }
		};
	}

	const debuggerOnEvent = makeEvent();
	window.__tarouEmitDebuggerEvent = (source, method, params) => {
		debuggerOnEvent._emit(source, method, params);
	};

	let latestGbfUrl = 'https://game.granbluefantasy.jp/#mypage';
	window.addEventListener('message', (ev) => {
		if (ev.data && typeof ev.data.__gbfCurrentUrl === 'string') {
			latestGbfUrl = ev.data.__gbfCurrentUrl;
		}
	});

	function postToHost(payload) {
		try {
			if (window.top && window.top !== window) {
				window.top.postMessage(payload, '*');
			} else if (window.parent && window.parent !== window) {
				window.parent.postMessage(payload, '*');
			}
		} catch (_) {}
	}

	// Intercept window.open so popup links / external docs route cleanly through the host window.
	const origOpen = window.open ? window.open.bind(window) : null;
	window.open = (url, target, features) => {
		const u = String(url || '');
		if (u.includes('/src/views/popup/main.html')) {
			postToHost({ __tarouAction: 'openPopup', url: u, width: 720, height: 620 });
			return null;
		}
		if (u.includes('granbluefantasy.jp') || u.startsWith('/#') || u.startsWith('#')) {
			postToHost({ __tarouAction: 'navigateGbf', url: u });
			return null;
		}
		return origOpen ? origOpen(url, target, features) : null;
	};

	window.chrome = {
		runtime: {
			id: 'tarou-local-ext',
			lastError: null,
			getURL: (p) => ORIGIN + '/' + String(p || '').replace(/^\//, ''),
			getContexts: () => Promise.resolve([{
				contextType: 'SIDE_PANEL',
				documentUrl: ORIGIN + '/src/views/sidePanel/main.html',
				documentOrigin: ORIGIN,
				tabId: 1
			}]),
			getPlatformInfo: (cb) => makeCallbackOrPromise(Promise.resolve({ os: 'win', arch: 'x86-64' }), cb),
			onInstalled: makeEvent(),
			onStartup: makeEvent(),
			onMessage: makeEvent(),
			onConnect: makeEvent(),
			sendMessage: (_msg, cb) => makeCallbackOrPromise(Promise.resolve(), cb),
			connect: () => ({
				name: 'tarou',
				postMessage: () => {},
				disconnect: () => {},
				onMessage: makeEvent(),
				onDisconnect: makeEvent()
			})
		},
		storage: {
			local: localArea,
			session: sessionArea,
			sync: localArea,
			onChanged: {
				addListener: (fn) => storageListeners.add(fn),
				removeListener: (fn) => storageListeners.delete(fn),
				hasListener: (fn) => storageListeners.has(fn)
			}
		},
		tabs: {
			query: (_q, cb) => makeCallbackOrPromise(Promise.resolve([{ id: 1, active: true, currentWindow: true, windowId: 1, url: latestGbfUrl }]), cb),
			get: (tabId, cb) => makeCallbackOrPromise(Promise.resolve({ id: tabId || 1, active: true, windowId: 1, url: latestGbfUrl }), cb),
			create: (props, cb) => {
				if (props && props.url) postToHost({ __tarouAction: 'navigateGbf', url: props.url });
				return makeCallbackOrPromise(Promise.resolve({ id: 1, windowId: 1, url: (props && props.url) || latestGbfUrl }), cb);
			},
			update: (tabId, props, cb) => {
				const actualProps = typeof tabId === 'object' ? tabId : props;
				const actualCb = typeof tabId === 'object' ? props : cb;
				if (actualProps && actualProps.url) postToHost({ __tarouAction: 'navigateGbf', url: actualProps.url });
				return makeCallbackOrPromise(Promise.resolve({ id: 1, windowId: 1, url: (actualProps && actualProps.url) || latestGbfUrl }), actualCb);
			},
			remove: (_ids, cb) => makeCallbackOrPromise(Promise.resolve(), cb),
			onCreated: makeEvent(),
			onUpdated: makeEvent(),
			onRemoved: makeEvent()
		},
		windows: {
			get: (id, cb) => makeCallbackOrPromise(Promise.resolve({ id: id || 1, left: 100, top: 80, width: 860, height: 960, focused: true }), cb),
			getCurrent: (cb) => makeCallbackOrPromise(Promise.resolve({ id: 1, left: 100, top: 80, width: 860, height: 960, focused: true }), cb),
			create: (opts, cb) => {
				if (opts && opts.url) {
					postToHost({
						__tarouAction: 'openPopup',
						url: opts.url,
						width: opts.width || 720,
						height: opts.height || 620
					});
				}
				return makeCallbackOrPromise(Promise.resolve({ id: 2, focused: true }), cb);
			},
			update: (_id, _opts, cb) => makeCallbackOrPromise(Promise.resolve({ id: 2, focused: true }), cb)
		},
		debugger: {
			getTargets: (cb) => makeCallbackOrPromise(Promise.resolve([{ tabId: 1, attached: true, type: 'page', url: latestGbfUrl }]), cb),
			attach: (_target, _ver, cb) => makeCallbackOrPromise(Promise.resolve(), cb),
			detach: (_target, cb) => makeCallbackOrPromise(Promise.resolve(), cb),
			sendCommand: (_target, _method, _params, cb) => makeCallbackOrPromise(Promise.resolve({}), cb),
			onEvent: debuggerOnEvent,
			onDetach: makeEvent()
		},
		notifications: {
			create: (idOrOpts, optsOrCb, maybeCb) => {
				const opts = typeof idOrOpts === 'string' ? optsOrCb : idOrOpts;
				const cb = typeof idOrOpts === 'string' ? maybeCb : optsOrCb;
				if (opts && opts.message) {
					postToHost({ __tarouAction: 'notify', title: opts.title || '太郎提醒', message: opts.message });
				}
				return makeCallbackOrPromise(Promise.resolve('tarou-notif'), cb);
			}
		},
		sidePanel: {
			open: () => Promise.resolve(),
			setOptions: () => Promise.resolve(),
			setPanelBehavior: () => Promise.resolve()
		},
		contextMenus: {
			create: () => {},
			removeAll: () => {},
			onClicked: makeEvent()
		},
		action: {
			onClicked: makeEvent()
		},
		scripting: {
			executeScript: () => Promise.resolve([])
		},
		system: {
			display: {
				getInfo: () => Promise.resolve([{
					workArea: { left: 0, top: 0, width: 1920, height: 1040 },
					bounds: { left: 0, top: 0, width: 1920, height: 1080 }
				}])
			}
		}
	};

	// 2. Intercept cloud fetches so 100% of API & update checks stay local on 127.0.0.1!
	window.fetch = (input, init) => {
		const rawUrl = typeof input === 'string' ? input : (input && input.url ? input.url : String(input));
		if (rawUrl.startsWith('https://api.gbf.pub/tarou')) {
			const localPath = rawUrl.slice('https://api.gbf.pub/tarou'.length);
			return origFetch(ORIGIN + '/__tarou_api' + localPath, init);
		}
		if (rawUrl.includes('changelog.json') && rawUrl.includes('githubusercontent.com')) {
			return Promise.resolve(new Response(JSON.stringify([{
				version: '4.1.0',
				date: '2026-12-30',
				content: [{ title: '本地游客模式', content: ['已内置集成至 GBF Auto Runner'] }]
			}]), {
				status: 200,
				headers: { 'Content-Type': 'application/json' }
			}));
		}
		if (rawUrl.includes('acggate.net')) {
			return Promise.resolve(new Response('{}', { status: 200, headers: { 'Content-Type': 'application/json' } }));
		}
		return origFetch(input, init);
	};
})();
`

const tarouBackgroundHTML = `<!doctype html>
<html>
<head>
<meta charset="UTF-8">
<title>Tarou Background Parser</title>
<script src="/__tarou_shim.js"></script>
</head>
<body>
<script type="module">
import '/background.js';

const es = new EventSource('/__tarou_local/events');
es.addEventListener('ajax', (ev) => {
	try {
		if (typeof globalThis.__tarouHandleExpress === 'function') {
			globalThis.__tarouHandleExpress(ev.data);
		}
	} catch (err) {
		console.warn('[tarou-bg] ajax parse error:', err);
	}
});
es.addEventListener('ws', (ev) => {
	try {
		if (typeof window.__tarouEmitDebuggerEvent === 'function') {
			window.__tarouEmitDebuggerEvent({ tabId: 1 }, 'Network.webSocketFrameReceived', {
				response: { payloadData: ev.data }
			});
		}
	} catch (err) {
		console.warn('[tarou-bg] ws parse error:', err);
	}
});
</script>
</body>
</html>
`
