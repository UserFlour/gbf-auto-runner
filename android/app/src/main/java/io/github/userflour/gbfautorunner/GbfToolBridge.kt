package io.github.userflour.gbfautorunner

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.webkit.JavascriptInterface
import mobile.Engine

/**
 * Exposes Go mobile.Engine + native Android controls to the rich HTML Tool Panel (assets/tool_panel.html).
 */
class GbfToolBridge(
    private val context: Context,
    private val engineProvider: () -> Engine?,
    private val getCurrentMainUrlFn: () -> String,
    private val navigateMainFn: (String) -> Unit,
    private val executeBookmarkFn: (String) -> Unit,
    private val switchToMainFn: () -> Unit,
    private val enterBlackoutFn: () -> Unit,
    private val setKeepAwakeFn: (Boolean) -> Unit,
    private val setBrightnessFn: (Float) -> Unit
) {

    @JavascriptInterface
    fun getStatusJSON(): String = runCatching { engineProvider()?.statusJSON() ?: "{}" }.getOrDefault("{}")

    @JavascriptInterface
    fun getTasksJSON(): String = runCatching { engineProvider()?.getTasksJSON() ?: "{}" }.getOrDefault("{}")

    @JavascriptInterface
    fun saveTasksJSON(raw: String): String = engineProvider()?.saveTasksJSON(raw) ?: "{}"

    @JavascriptInterface
    fun getAssistJSON(): String = runCatching { engineProvider()?.getAssistJSON() ?: "{}" }.getOrDefault("{}")

    @JavascriptInterface
    fun saveAssistJSON(raw: String): String = engineProvider()?.saveAssistJSON(raw) ?: "{}"

    @JavascriptInterface
    fun toggleRun(): String = engineProvider()?.toggleRun() ?: "{}"

    @JavascriptInterface
    fun toggleAssist(): String = engineProvider()?.toggleAssist() ?: "{}"

    @JavascriptInterface
    fun getBookmarksJSON(): String = runCatching { engineProvider()?.getBookmarksJSON() ?: "{}" }.getOrDefault("{}")

    @JavascriptInterface
    fun saveBookmarksJSON(raw: String): String = engineProvider()?.saveBookmarksJSON(raw) ?: "{}"

    @JavascriptInterface
    fun exportConfigString(): String = engineProvider()?.exportConfigString() ?: ""

    @JavascriptInterface
    fun importConfigString(code: String): String = engineProvider()?.importConfigString(code) ?: "{}"

    @JavascriptInterface
    fun copyToClipboard(text: String) {
        val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
        cm.setPrimaryClip(ClipData.newPlainText("GBF Auto Runner Config", text))
    }

    @JavascriptInterface
    fun getClipboardText(): String {
        return try {
            val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
            cm.primaryClip?.getItemAt(0)?.coerceToText(context)?.toString().orEmpty()
        } catch (_: Exception) {
            ""
        }
    }

    @JavascriptInterface
    fun getCurrentMainUrl(): String = getCurrentMainUrlFn()

    @JavascriptInterface
    fun navigateMain(url: String) = navigateMainFn(url)

    @JavascriptInterface
    fun executeBookmark(url: String) = executeBookmarkFn(url)

    @JavascriptInterface
    fun switchToMain() = switchToMainFn()

    @JavascriptInterface
    fun enterBlackout() = enterBlackoutFn()

    @JavascriptInterface
    fun setKeepAwake(on: Boolean) = setKeepAwakeFn(on)

    @JavascriptInterface
    fun setBrightness(level: Float) = setBrightnessFn(level)
}
