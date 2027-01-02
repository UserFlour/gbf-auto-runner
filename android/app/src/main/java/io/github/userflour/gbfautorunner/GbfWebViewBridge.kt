package io.github.userflour.gbfautorunner

import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.view.MotionEvent
import android.webkit.JavascriptInterface
import android.webkit.WebView
import mobile.Engine
import mobile.WebViewBridge
import org.json.JSONObject
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import kotlin.random.Random

/**
 * Bridges Go's mobile.WebViewBridge <-> Android main WebView,
 * and exposes @JavascriptInterface callbacks so injected JS streams GBF Ajax/WS into Go.
 */
class GbfWebViewBridge(
    private val mainWebView: WebView,
    private val onNotifyCallback: (title: String, message: String) -> Unit
) : WebViewBridge {

    private val mainHandler = Handler(Looper.getMainLooper())
    private val ingestExecutor = Executors.newFixedThreadPool(2)

    @Volatile
    var engine: Engine? = null

    @Volatile
    private var cachedUrl: String = "https://game.granbluefantasy.jp/"

    fun updateCachedUrl(url: String?) {
        if (!url.isNullOrBlank()) {
            cachedUrl = url
        }
    }

    override fun evalJSON(script: String?): String {
        if (script.isNullOrBlank()) {
            return """{"ok":false,"error":"empty script"}"""
        }
        val wrapped = """
            (function() {
                try {
                    var __v = ($script);
                    return JSON.stringify({ ok: true, value: __v === undefined ? null : __v });
                } catch (e) {
                    return JSON.stringify({ ok: false, error: String(e) });
                }
            })()
        """.trimIndent()

        val latch = CountDownLatch(1)
        var out = """{"ok":false,"error":"eval timeout"}"""

        mainHandler.post {
            try {
                mainWebView.evaluateJavascript(wrapped) { raw ->
                    out = decodeEvalString(raw)
                    latch.countDown()
                }
            } catch (e: Exception) {
                out = JSONObject().put("ok", false).put("error", e.message ?: "eval error").toString()
                latch.countDown()
            }
        }

        latch.await(4500, TimeUnit.MILLISECONDS)
        return out
    }

    private fun decodeEvalString(raw: String?): String {
        if (raw.isNullOrBlank() || raw == "null") {
            return """{"ok":false,"error":"null eval response"}"""
        }
        return try {
            // evaluateJavascript returns a JSON-encoded string literal (e.g. "{\"ok\":true,...}")
            val unquoted = org.json.JSONTokener(raw).nextValue()
            if (unquoted is String) unquoted else raw
        } catch (_: Exception) {
            raw
        }
    }

    override fun navigate(url: String?) {
        val target = url?.trim().orEmpty()
        if (target.isEmpty()) return
        mainHandler.post {
            cachedUrl = target
            mainWebView.loadUrl(target)
        }
    }

    override fun click(x: Double, y: Double) {
        // Convert CSS viewport coordinates to Android WebView pixel coordinates.
        val latch = CountDownLatch(1)
        mainHandler.post {
            try {
                @Suppress("DEPRECATION")
                val scale = mainWebView.scale.takeIf { it > 0f }
                    ?: mainWebView.resources.displayMetrics.density
                val vx = (x.toFloat() * scale).coerceIn(1f, (mainWebView.width - 1).coerceAtLeast(1).toFloat())
                val vy = (y.toFloat() * scale).coerceIn(1f, (mainWebView.height - 1).coerceAtLeast(1).toFloat())
                val downTime = SystemClock.uptimeMillis()

                val down = MotionEvent.obtain(downTime, downTime, MotionEvent.ACTION_DOWN, vx, vy, 0)
                mainWebView.dispatchTouchEvent(down)
                down.recycle()

                val holdMs = Random.nextLong(30L, 75L)
                mainHandler.postDelayed({
                    try {
                        val upTime = SystemClock.uptimeMillis()
                        val up = MotionEvent.obtain(downTime, upTime, MotionEvent.ACTION_UP, vx, vy, 0)
                        mainWebView.dispatchTouchEvent(up)
                        up.recycle()
                    } finally {
                        latch.countDown()
                    }
                }, holdMs)
            } catch (_: Exception) {
                latch.countDown()
            }
        }
        latch.await(1500, TimeUnit.MILLISECONDS)
    }

    override fun currentURL(): String {
        val latch = CountDownLatch(1)
        var live = cachedUrl
        mainHandler.post {
            try {
                val u = mainWebView.url
                if (!u.isNullOrBlank()) {
                    live = u
                    cachedUrl = u
                }
            } finally {
                latch.countDown()
            }
        }
        latch.await(1200, TimeUnit.MILLISECONDS)
        return live
    }

    override fun onNotify(title: String?, message: String?) {
        onNotifyCallback(title.orEmpty(), message.orEmpty())
    }

    // --- @JavascriptInterface called by GbfPageScripts.MAIN_INIT_JS ---

    @JavascriptInterface
    fun onAjax(url: String?, status: Int, requestData: String?, responseBody: String?) {
        val eng = engine ?: return
        val u = url ?: return
        ingestExecutor.execute {
            try {
                eng.onPageAjax(u, status.toLong(), requestData ?: "", responseBody ?: "")
            } catch (_: Exception) {
            }
        }
    }

    @JavascriptInterface
    fun onWsFrame(direction: String?, payload: String?) {
        val eng = engine ?: return
        val data = payload ?: return
        ingestExecutor.execute {
            try {
                eng.onPageWSFrame(direction ?: "rx", data)
            } catch (_: Exception) {
            }
        }
    }

    fun shutdown() {
        ingestExecutor.shutdownNow()
    }
}
