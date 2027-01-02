package io.github.userflour.gbfautorunner

object GbfPageScripts {
    /**
     * Injected into the main GBF WebView:
     * 1) Applies clean viewport CSS (hides Mobage/GREE clutter and scrollbars).
     * 2) Hooks XHR, fetch, and WebSocket idempotently to stream GBF Ajax responses and
     *    Socket.IO frames to Go's mobile.Engine (feeding both workflow state machines and local Tarou).
     */
    const val MAIN_INIT_JS: String = """
(() => {
    if (window.top !== window.self) return;

    // 1. Clean mobile CSS
    const STYLE_ID = '__gbf-android-clean-css';
    if (document.head && !document.getElementById(STYLE_ID)) {
        const st = document.createElement('style');
        st.id = STYLE_ID;
        st.textContent = `
            ._2BWqQOPyLjOBWS8uhzI9ht:nth-of-type(1),
            ._3CTtyx1weTpsYWGGPfcPYc:nth-of-type(1),
            ._gpf-navL:nth-of-type(1),
            #gree-ui-wrapper { display: none !important; }
            .SdEyhW_kE0xoDznTZ5Wr-:nth-of-type(2),
            #gree-game-container,
            .slide-menu { margin-left: 0px !important; }
            ::-webkit-scrollbar { width: 0 !important; height: 0 !important; }
            img { -webkit-user-drag: none; -webkit-touch-callout: none; }
        `;
        document.head.appendChild(st);
    }

    if (window.__gbfAndroidHooked) return;
    window.__gbfAndroidHooked = true;

    const shouldForward = (url) => {
        if (!url || typeof url !== 'string') return false;
        if (url.indexOf('127.0.0.1') !== -1 || url.indexOf('localhost') !== -1) return false;
        if (url.indexOf('/assets') !== -1 || url.indexOf('/rest/sound/') !== -1) return false;
        return url.indexOf('granbluefantasy.jp') !== -1 || url.startsWith('/');
    };

    const toAbsUrl = (url) => {
        try { return new URL(url, location.href).href; } catch (_) { return String(url || ''); }
    };

    // 2. Hook XMLHttpRequest
    const origOpen = XMLHttpRequest.prototype.open;
    const origSend = XMLHttpRequest.prototype.send;

    XMLHttpRequest.prototype.open = function(method, url) {
        this.__gbfUrl = toAbsUrl(url);
        return origOpen.apply(this, arguments);
    };

    XMLHttpRequest.prototype.send = function(body) {
        const reqUrl = this.__gbfUrl || '';
        const reqBody = typeof body === 'string' ? body : '';
        if (shouldForward(reqUrl)) {
            this.addEventListener('loadend', function() {
                try {
                    if (!window.GbfAndroidBridge) return;
                    const rt = this.responseType;
                    if (rt && rt !== '' && rt !== 'text' && rt !== 'json') return;
                    const text = rt === 'json' ? JSON.stringify(this.response || {}) : (this.responseText || '');
                    window.GbfAndroidBridge.onAjax(reqUrl, this.status || 0, reqBody, text);
                } catch (_) {}
            });
        }
        return origSend.apply(this, arguments);
    };

    // 3. Hook fetch
    if (typeof window.fetch === 'function') {
        const origFetch = window.fetch;
        window.fetch = function(input, init) {
            const rawUrl = typeof input === 'string' ? input : (input && input.url ? input.url : '');
            const absUrl = toAbsUrl(rawUrl);
            const reqBody = (init && typeof init.body === 'string') ? init.body : '';
            const promise = origFetch.apply(this, arguments);
            if (shouldForward(absUrl)) {
                promise.then((resp) => {
                    try {
                        const clone = resp.clone();
                        clone.text().then((text) => {
                            try {
                                if (window.GbfAndroidBridge) {
                                    window.GbfAndroidBridge.onAjax(absUrl, resp.status || 0, reqBody, text || '');
                                }
                            } catch (_) {}
                        }).catch(() => {});
                    } catch (_) {}
                }).catch(() => {});
            }
            return promise;
        };
    }

    // 4. Hook WebSocket for live raid Socket.IO frames (42[...])
    if (typeof window.WebSocket === 'function') {
        const OrigWS = window.WebSocket;
        const WrappedWS = function(url, protocols) {
            const ws = protocols !== undefined ? new OrigWS(url, protocols) : new OrigWS(url);
            ws.addEventListener('message', (ev) => {
                try {
                    if (typeof ev.data === 'string' && ev.data.length > 2 && window.GbfAndroidBridge) {
                        window.GbfAndroidBridge.onWsFrame('rx', ev.data);
                    }
                } catch (_) {}
            });
            const origWsSend = ws.send;
            ws.send = function(data) {
                try {
                    if (typeof data === 'string' && data.length > 2 && window.GbfAndroidBridge) {
                        window.GbfAndroidBridge.onWsFrame('tx', data);
                    }
                } catch (_) {}
                return origWsSend.apply(this, arguments);
            };
            return ws;
        };
        WrappedWS.prototype = OrigWS.prototype;
        WrappedWS.CONNECTING = OrigWS.CONNECTING;
        WrappedWS.OPEN = OrigWS.OPEN;
        WrappedWS.CLOSING = OrigWS.CLOSING;
        WrappedWS.CLOSED = OrigWS.CLOSED;
        window.WebSocket = WrappedWS;
    }
})();
"""

    /**
     * Clean CSS only for the secondary GBF sub-pane (does NOT forward Ajax/WS to automation).
     */
    const val SUB_CLEAN_JS: String = """
(() => {
    const STYLE_ID = '__gbf-android-sub-css';
    if (document.head && !document.getElementById(STYLE_ID)) {
        const st = document.createElement('style');
        st.id = STYLE_ID;
        st.textContent = `
            ._2BWqQOPyLjOBWS8uhzI9ht:nth-of-type(1),
            ._3CTtyx1weTpsYWGGPfcPYc:nth-of-type(1),
            ._gpf-navL:nth-of-type(1),
            #gree-ui-wrapper { display: none !important; }
            .SdEyhW_kE0xoDznTZ5Wr-:nth-of-type(2),
            #gree-game-container,
            .slide-menu { margin-left: 0px !important; }
            ::-webkit-scrollbar { width: 0 !important; height: 0 !important; }
            img { -webkit-user-drag: none; -webkit-touch-callout: none; }
        `;
        document.head.appendChild(st);
    }
})();
"""
}
