package io.github.userflour.gbfautorunner

import android.Manifest
import android.annotation.SuppressLint
import android.app.AlertDialog
import android.app.Dialog
import android.content.Context
import android.content.pm.PackageManager
import android.graphics.Color
import android.graphics.drawable.GradientDrawable
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.os.Message
import android.view.GestureDetector
import android.view.Gravity
import android.view.MotionEvent
import android.view.View
import android.view.WindowManager
import android.webkit.CookieManager
import android.webkit.WebChromeClient
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.Button
import android.widget.EditText
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import android.widget.Toast
import androidx.appcompat.app.AppCompatActivity
import androidx.core.app.ActivityCompat
import androidx.core.content.ContextCompat
import com.google.android.material.bottomsheet.BottomSheetDialog
import io.github.userflour.gbfautorunner.databinding.ActivityMainBinding
import mobile.Engine
import mobile.Mobile
import org.json.JSONArray
import org.json.JSONObject
import kotlin.math.abs

class MainActivity : AppCompatActivity() {

    private enum class ActivePane { MAIN, SUB, TAROU, TOOL }

    private lateinit var binding: ActivityMainBinding
    private lateinit var bridge: GbfWebViewBridge
    private lateinit var toolBridge: GbfToolBridge
    private var engine: Engine? = null

    private var activePane: ActivePane = ActivePane.MAIN
    private var subLoaded = false
    private var tarouLoaded = false
    private var toolLoaded = false
    private var keepAwakeEnabled = true
    private var blackoutActive = false
    private var userBrightness: Float = WindowManager.LayoutParams.BRIGHTNESS_OVERRIDE_NONE
    private var fgServiceRunning = false

    private val uiHandler = Handler(Looper.getMainLooper())
    private var pollActive = false
    private var lastBlackoutShiftAt = 0L

    private val statusPollRunnable = object : Runnable {
        override fun run() {
            if (!pollActive) return
            refreshLiveStatus()
            uiHandler.postDelayed(this, 1000L)
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        binding = ActivityMainBinding.inflate(layoutInflater)
        setContentView(binding.root)

        requestNotificationPermissionIfNeeded()
        NotificationHelper.ensureChannels(this)
        window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)

        bridge = GbfWebViewBridge(binding.mainWebView) { title, msg ->
            runOnUiThread {
                NotificationHelper.showAlert(this, title, msg)
            }
        }

        toolBridge = GbfToolBridge(
            context = this,
            engineProvider = { engine },
            getCurrentMainUrlFn = { bridge.currentURL() },
            navigateMainFn = { u -> runOnUiThread { binding.mainWebView.loadUrl(u) } },
            executeBookmarkFn = { u -> runOnUiThread { executeBookmarkAction(u) } },
            switchToMainFn = { runOnUiThread { switchPane(ActivePane.MAIN) } },
            enterBlackoutFn = { runOnUiThread { setBlackoutMode(true) } },
            setKeepAwakeFn = { on -> runOnUiThread { applyKeepAwake(on) } },
            setBrightnessFn = { level -> runOnUiThread { applyUserBrightness(level) } }
        )

        setupWebViews()
        initGoEngine()
        setupFloatingBallAndMenu()
        setupBlackoutOverlay()

        binding.mainWebView.loadUrl(GBF_HOME_URL)

        pollActive = true
        uiHandler.postDelayed(statusPollRunnable, 800L)
    }

    private fun requestNotificationPermissionIfNeeded() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            if (ContextCompat.checkSelfPermission(this, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) {
                ActivityCompat.requestPermissions(this, arrayOf(Manifest.permission.POST_NOTIFICATIONS), 101)
            }
        }
    }

    @SuppressLint("SetJavaScriptEnabled")
    private fun configureWebViewCommon(wv: WebView, enablePopups: Boolean = false) {
        CookieManager.getInstance().apply {
            setAcceptCookie(true)
            setAcceptThirdPartyCookies(wv, true)
        }
        wv.settings.apply {
            javaScriptEnabled = true
            domStorageEnabled = true
            databaseEnabled = true
            useWideViewPort = true
            loadWithOverviewMode = true
            mediaPlaybackRequiresUserGesture = false
            mixedContentMode = WebSettings.MIXED_CONTENT_ALWAYS_ALLOW
            setSupportZoom(true)
            builtInZoomControls = true
            displayZoomControls = false
            if (enablePopups) {
                setSupportMultipleWindows(true)
                javaScriptCanOpenWindowsAutomatically = true
            }
            userAgentString = userAgentString.replace("; wv", "")
        }
        wv.webChromeClient = if (enablePopups) createPopupAwareChromeClient() else WebChromeClient()
    }

    private fun createPopupAwareChromeClient(): WebChromeClient {
        return object : WebChromeClient() {
            override fun onCreateWindow(
                view: WebView?,
                isDialog: Boolean,
                isUserGesture: Boolean,
                resultMsg: Message?
            ): Boolean {
                val transport = resultMsg?.obj as? WebView.WebViewTransport ?: return false
                val popupWebView = WebView(this@MainActivity)
                configureWebViewCommon(popupWebView, enablePopups = false)

                val dialog = Dialog(this@MainActivity, android.R.style.Theme_Black_NoTitleBar_Fullscreen)
                val container = LinearLayout(this@MainActivity).apply {
                    orientation = LinearLayout.VERTICAL
                    setBackgroundColor(getColor(R.color.gbf_bg))
                }
                val topBar = LinearLayout(this@MainActivity).apply {
                    orientation = LinearLayout.HORIZONTAL
                    gravity = Gravity.CENTER_VERTICAL
                    setBackgroundColor(getColor(R.color.gbf_surface))
                    setPadding(24, 16, 16, 16)
                }
                topBar.addView(TextView(this@MainActivity).apply {
                    text = "账号登录窗口"
                    setTextColor(getColor(R.color.gbf_gold_light))
                    textSize = 14f
                    layoutParams = LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f)
                })
                topBar.addView(Button(this@MainActivity).apply {
                    text = "关闭"
                    textSize = 12f
                    setTextColor(Color.WHITE)
                    setBackgroundColor(getColor(R.color.gbf_surface_alt))
                    setOnClickListener { dialog.dismiss() }
                })
                container.addView(topBar)
                container.addView(
                    popupWebView,
                    LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, 0, 1f)
                )
                dialog.setContentView(container)

                popupWebView.webViewClient = WebViewClient()
                popupWebView.webChromeClient = object : WebChromeClient() {
                    override fun onCloseWindow(window: WebView?) {
                        CookieManager.getInstance().flush()
                        if (dialog.isShowing) dialog.dismiss()
                    }
                }
                dialog.setOnDismissListener {
                    CookieManager.getInstance().flush()
                    popupWebView.stopLoading()
                    popupWebView.destroy()
                }
                dialog.show()

                transport.webView = popupWebView
                resultMsg.sendToTarget()
                return true
            }
        }
    }

    @SuppressLint("SetJavaScriptEnabled")
    private fun setupWebViews() {
        configureWebViewCommon(binding.mainWebView, enablePopups = true)
        binding.mainWebView.addJavascriptInterface(bridge, "GbfAndroidBridge")
        binding.mainWebView.webViewClient = object : WebViewClient() {
            override fun onPageStarted(view: WebView?, url: String?, favicon: android.graphics.Bitmap?) {
                bridge.updateCachedUrl(url)
                view?.evaluateJavascript(GbfPageScripts.MAIN_INIT_JS, null)
            }

            override fun onPageFinished(view: WebView?, url: String?) {
                bridge.updateCachedUrl(url)
                view?.evaluateJavascript(GbfPageScripts.MAIN_INIT_JS, null)
            }
        }

        configureWebViewCommon(binding.subWebView, enablePopups = true)
        binding.subWebView.webViewClient = object : WebViewClient() {
            override fun onPageFinished(view: WebView?, url: String?) {
                view?.evaluateJavascript(GbfPageScripts.SUB_CLEAN_JS, null)
            }
        }

        configureWebViewCommon(binding.tarouWebView)
        binding.tarouWebView.webViewClient = WebViewClient()

        binding.toolWebView.settings.apply {
            javaScriptEnabled = true
            domStorageEnabled = true
            allowFileAccess = true
            setSupportZoom(false)
            builtInZoomControls = false
            displayZoomControls = false
        }
        binding.toolWebView.setBackgroundColor(getColor(R.color.gbf_bg))
        binding.toolWebView.addJavascriptInterface(toolBridge, "GbfToolBridge")
        binding.toolWebView.webChromeClient = WebChromeClient()
        binding.toolWebView.webViewClient = WebViewClient()

        configureWebViewCommon(binding.tarouBgWebView)
        binding.tarouBgWebView.webViewClient = WebViewClient()
    }

    private fun initGoEngine() {
        try {
            val eng = Mobile.newEngine(filesDir.absolutePath, bridge)
            engine = eng
            bridge.engine = eng

            val bgUrl = eng.tarouBackgroundURL()
            if (bgUrl.isNotBlank()) {
                binding.tarouBgWebView.loadUrl(bgUrl)
            }
        } catch (e: Exception) {
            Toast.makeText(this, "核心引擎初始化失败: ${e.message}", Toast.LENGTH_LONG).show()
        }
    }

    private fun activeGbfWebView(): WebView {
        return if (activePane == ActivePane.SUB) binding.subWebView else binding.mainWebView
    }

    private fun styleFloatingBall(running: Boolean, paused: Boolean) {
        val density = resources.displayMetrics.density
        val strokeColor = when {
            running -> getColor(R.color.gbf_green)
            paused -> getColor(R.color.gbf_red)
            else -> getColor(R.color.gbf_gold)
        }
        val bgColor = when {
            running -> Color.parseColor("#E6142B1D")
            paused -> Color.parseColor("#E632161A")
            else -> Color.parseColor("#E6172133")
        }
        binding.floatingBall.background = GradientDrawable().apply {
            shape = GradientDrawable.OVAL
            setColor(bgColor)
            setStroke((2f * density).toInt(), strokeColor)
        }
    }

    private fun styleMenuCard() {
        val density = resources.displayMetrics.density
        binding.fabMenuCard.background = GradientDrawable().apply {
            setColor(Color.parseColor("#F5141A26"))
            cornerRadius = 16f * density
            setStroke((1f * density).toInt(), Color.parseColor("#55D4AF37"))
        }
    }

    private fun setMenuOpen(open: Boolean) {
        binding.fabMenuOverlay.visibility = if (open) View.VISIBLE else View.GONE
        binding.floatingBall.alpha = if (open) 1.0f else 0.80f
        if (open) {
            refreshLiveStatus()
        }
    }

    @SuppressLint("ClickableViewAccessibility")
    private fun setupFloatingBallAndMenu() {
        styleFloatingBall(running = false, paused = false)
        styleMenuCard()

        // Restore saved floating ball position once laid out
        val prefs = getSharedPreferences("gbf_fab_prefs", Context.MODE_PRIVATE)
        binding.rootContainer.post {
            val savedX = prefs.getFloat("fab_x", -1f)
            val savedY = prefs.getFloat("fab_y", -1f)
            if (savedX >= 0f && savedY >= 0f) {
                val maxX = (binding.rootContainer.width - binding.floatingBall.width).coerceAtLeast(0).toFloat()
                val maxY = (binding.rootContainer.height - binding.floatingBall.height).coerceAtLeast(0).toFloat()
                binding.floatingBall.x = savedX.coerceIn(0f, maxX)
                binding.floatingBall.y = savedY.coerceIn(40f, maxY)
            }
        }

        // Smooth drag + magnetic snap to nearest left/right screen edge + tap to toggle menu
        var downRawX = 0f
        var downRawY = 0f
        var startX = 0f
        var startY = 0f
        var dragging = false
        val touchSlop = (10 * resources.displayMetrics.density)

        binding.floatingBall.setOnTouchListener { v, ev ->
            when (ev.actionMasked) {
                MotionEvent.ACTION_DOWN -> {
                    downRawX = ev.rawX
                    downRawY = ev.rawY
                    startX = v.x
                    startY = v.y
                    dragging = false
                    v.alpha = 1.0f
                    true
                }
                MotionEvent.ACTION_MOVE -> {
                    val dx = ev.rawX - downRawX
                    val dy = ev.rawY - downRawY
                    if (!dragging && (abs(dx) > touchSlop || abs(dy) > touchSlop)) {
                        dragging = true
                    }
                    if (dragging) {
                        val maxX = (binding.rootContainer.width - v.width).coerceAtLeast(0).toFloat()
                        val maxY = (binding.rootContainer.height - v.height).coerceAtLeast(0).toFloat()
                        v.x = (startX + dx).coerceIn(0f, maxX)
                        v.y = (startY + dy).coerceIn(24f, maxY)
                    }
                    true
                }
                MotionEvent.ACTION_UP, MotionEvent.ACTION_CANCEL -> {
                    if (!dragging) {
                        setMenuOpen(binding.fabMenuOverlay.visibility != View.VISIBLE)
                    } else {
                        val parentW = binding.rootContainer.width
                        val margin = (6 * resources.displayMetrics.density)
                        val snapX = if (v.x + v.width / 2f < parentW / 2f) {
                            margin
                        } else {
                            (parentW - v.width - margin).coerceAtLeast(0f)
                        }
                        v.animate().x(snapX).setDuration(180).start()
                        v.alpha = 0.80f
                        prefs.edit().putFloat("fab_x", snapX).putFloat("fab_y", v.y).apply()
                    }
                    true
                }
                else -> false
            }
        }

        binding.fabMenuOverlay.setOnClickListener { setMenuOpen(false) }
        binding.btnMenuClose.setOnClickListener { setMenuOpen(false) }

        binding.btnBack.setOnClickListener {
            setMenuOpen(false)
            when (activePane) {
                ActivePane.TOOL -> switchPane(ActivePane.MAIN)
                ActivePane.TAROU -> if (binding.tarouWebView.canGoBack()) binding.tarouWebView.goBack() else switchPane(ActivePane.MAIN)
                else -> {
                    val wv = activeGbfWebView()
                    if (wv.canGoBack()) wv.goBack()
                }
            }
        }
        binding.btnReload.setOnClickListener {
            setMenuOpen(false)
            when (activePane) {
                ActivePane.TOOL -> binding.toolWebView.evaluateJavascript("window.__gbfToolRefresh && window.__gbfToolRefresh();", null)
                ActivePane.TAROU -> binding.tarouWebView.reload()
                else -> activeGbfWebView().reload()
            }
        }
        binding.btnHome.setOnClickListener {
            setMenuOpen(false)
            if (activePane == ActivePane.TAROU || activePane == ActivePane.TOOL) switchPane(ActivePane.MAIN)
            activeGbfWebView().loadUrl(GBF_MYPAGE_URL)
        }
        binding.btnUnclaimed.setOnClickListener {
            setMenuOpen(false)
            if (activePane == ActivePane.TAROU || activePane == ActivePane.TOOL) switchPane(ActivePane.MAIN)
            activeGbfWebView().loadUrl(GBF_UNCLAIMED_URL)
        }

        binding.btnPaneMain.setOnClickListener { setMenuOpen(false); switchPane(ActivePane.MAIN) }
        binding.btnSubView.setOnClickListener { setMenuOpen(false); switchPane(ActivePane.SUB) }
        binding.btnTarou.setOnClickListener { setMenuOpen(false); switchPane(ActivePane.TAROU) }
        binding.btnTools.setOnClickListener { setMenuOpen(false); switchPane(ActivePane.TOOL) }

        binding.btnBookmarks.setOnClickListener {
            setMenuOpen(false)
            showBookmarkSheet()
        }
        binding.btnQuickBlackout.setOnClickListener {
            setMenuOpen(false)
            setBlackoutMode(true)
        }
    }

    private fun switchPane(target: ActivePane) {
        activePane = target
        binding.mainWebView.visibility = if (target == ActivePane.MAIN) View.VISIBLE else View.GONE
        binding.subWebView.visibility = if (target == ActivePane.SUB) View.VISIBLE else View.GONE
        binding.tarouWebView.visibility = if (target == ActivePane.TAROU) View.VISIBLE else View.GONE
        binding.toolWebView.visibility = if (target == ActivePane.TOOL) View.VISIBLE else View.GONE

        if (target == ActivePane.SUB && !subLoaded) {
            subLoaded = true
            binding.subWebView.loadUrl(GBF_MYPAGE_URL)
        }
        if (target == ActivePane.TAROU && !tarouLoaded) {
            val url = engine?.tarouSidePanelURL().orEmpty()
            if (url.isNotBlank()) {
                tarouLoaded = true
                binding.tarouWebView.loadUrl(url)
            }
        }
        if (target == ActivePane.TOOL) {
            if (!toolLoaded) {
                toolLoaded = true
                binding.toolWebView.loadUrl("file:///android_asset/tool_panel.html")
            } else {
                binding.toolWebView.evaluateJavascript("window.__gbfToolRefresh && window.__gbfToolRefresh();", null)
            }
        }
        refreshLiveStatus()
    }

    @SuppressLint("ClickableViewAccessibility")
    private fun setupBlackoutOverlay() {
        val dblTap = GestureDetector(this, object : GestureDetector.SimpleOnGestureListener() {
            override fun onDoubleTap(e: MotionEvent): Boolean {
                setBlackoutMode(false)
                return true
            }
        })
        binding.blackoutOverlay.setOnTouchListener { _, ev ->
            dblTap.onTouchEvent(ev)
            true
        }
    }

    private fun applyKeepAwake(on: Boolean) {
        keepAwakeEnabled = on
        if (on || blackoutActive) {
            window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        } else {
            window.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        }
    }

    private fun applyUserBrightness(level: Float) {
        userBrightness = if (level < 0f) WindowManager.LayoutParams.BRIGHTNESS_OVERRIDE_NONE else level.coerceIn(0.05f, 1.0f)
        if (!blackoutActive) {
            val lp = window.attributes
            lp.screenBrightness = userBrightness
            window.attributes = lp
        }
    }

    private fun setBlackoutMode(enable: Boolean) {
        blackoutActive = enable
        val lp = window.attributes
        if (enable) {
            lp.screenBrightness = 0.01f
            window.attributes = lp
            window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
            binding.blackoutOverlay.visibility = View.VISIBLE
            binding.floatingBall.visibility = View.GONE
            lastBlackoutShiftAt = System.currentTimeMillis()
        } else {
            lp.screenBrightness = userBrightness
            window.attributes = lp
            if (!keepAwakeEnabled) {
                window.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
            }
            binding.blackoutOverlay.visibility = View.GONE
            binding.floatingBall.visibility = View.VISIBLE
        }
    }

    private fun showBookmarkSheet() {
        val eng = engine ?: return
        val raw = try { eng.getBookmarksJSON() } catch (_: Exception) { return }
        val snap = try { JSONObject(raw) } catch (_: Exception) { return }
        val items = snap.optJSONArray("data") ?: JSONArray()

        val dialog = BottomSheetDialog(this)
        val root = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setBackgroundColor(getColor(R.color.gbf_bg))
            setPadding(24, 24, 24, 28)
        }

        val targetLabel = if (activePane == ActivePane.SUB) "书签快捷跳转（↗ 副屏）" else "书签快捷跳转（主界面）"
        val header = LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
        }
        header.addView(TextView(this).apply {
            text = targetLabel
            setTextColor(getColor(R.color.gbf_gold_light))
            textSize = 15f
            layoutParams = LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f)
        })
        header.addView(Button(this).apply {
            text = "+ 收藏当前页"
            textSize = 11.5f
            setTextColor(getColor(R.color.gbf_gold_light))
            setBackgroundColor(getColor(R.color.gbf_surface_alt))
            setOnClickListener {
                dialog.dismiss()
                promptAddBookmark()
            }
        })
        root.addView(header)

        val scroll = ScrollView(this).apply {
            val lp = LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT)
            lp.topMargin = 14
            layoutParams = lp
        }
        val grid = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }

        var currentRow: LinearLayout? = null
        var col = 0
        for (i in 0 until items.length()) {
            val it = items.getJSONObject(i)
            val u = it.optString("url", "")
            if (u == "none" || u.isBlank()) continue

            if (col % 3 == 0) {
                currentRow = LinearLayout(this).apply {
                    orientation = LinearLayout.HORIZONTAL
                    val lp = LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT)
                    lp.bottomMargin = 10
                    layoutParams = lp
                }
                grid.addView(currentRow)
            }
            val bgHex = it.optString("background", "#297fc8")
            val bgColor = try { Color.parseColor(bgHex) } catch (_: Exception) { getColor(R.color.gbf_surface_alt) }
            val lum = 0.299 * Color.red(bgColor) + 0.587 * Color.green(bgColor) + 0.114 * Color.blue(bgColor)
            val fgColor = if (lum > 165.0) Color.parseColor("#111827") else Color.WHITE

            val pillBg = GradientDrawable().apply {
                setColor(bgColor)
                cornerRadius = 18f
            }
            val btnHeight = (50 * resources.displayMetrics.density).toInt()
            val btn = Button(this).apply {
                text = it.optString("name", u)
                textSize = 13f
                isAllCaps = false
                setTextColor(fgColor)
                background = pillBg
                val lp = LinearLayout.LayoutParams(0, btnHeight, 1f)
                lp.marginEnd = 8
                layoutParams = lp
                setOnClickListener {
                    dialog.dismiss()
                    executeBookmarkAction(u)
                }
            }
            currentRow?.addView(btn)
            col++
        }
        scroll.addView(grid)
        root.addView(scroll)
        dialog.setContentView(root)
        dialog.show()
    }

    private fun executeBookmarkAction(rawUrl: String) {
        if (activePane == ActivePane.TAROU || activePane == ActivePane.TOOL) switchPane(ActivePane.MAIN)
        val wv = activeGbfWebView()
        when (rawUrl) {
            "back" -> if (wv.canGoBack()) wv.goBack()
            "forward" -> if (wv.canGoForward()) wv.goForward()
            "reload" -> wv.reload()
            "back&forward" -> {
                if (wv.canGoBack()) {
                    wv.goBack()
                    uiHandler.postDelayed({ if (wv.canGoForward()) wv.goForward() }, 120L)
                }
            }
            else -> {
                val target = if (rawUrl.startsWith("#")) "https://game.granbluefantasy.jp/$rawUrl" else rawUrl
                wv.loadUrl(target)
            }
        }
    }

    private fun promptAddBookmark() {
        val current = activeGbfWebView().url ?: GBF_MYPAGE_URL
        val shortUrl = current.removePrefix("https://game.granbluefantasy.jp/")
        val input = EditText(this).apply { hint = "输入书签名称" }
        AlertDialog.Builder(this)
            .setTitle("添加书签")
            .setMessage(shortUrl)
            .setView(input)
            .setPositiveButton("保存") { _, _ ->
                val name = input.text.toString().trim().ifEmpty { "书签" }
                try {
                    engine?.addBookmark(name, shortUrl, "#297fc8")
                    Toast.makeText(this, "已添加书签：$name", Toast.LENGTH_SHORT).show()
                } catch (e: Exception) {
                    Toast.makeText(this, "添加失败: ${e.message}", Toast.LENGTH_SHORT).show()
                }
            }
            .setNegativeButton("取消", null)
            .show()
    }

    private fun refreshLiveStatus() {
        val eng = engine ?: return
        val raw = try { eng.statusJSON() } catch (_: Exception) { return }
        val st = try { JSONObject(raw) } catch (_: Exception) { return }

        val running = st.optBoolean("running", false)
        val state = st.optString("state", "空闲")
        val task = st.optString("currentTask", "")
        val step = st.optString("currentStep", "")
        val ok = st.optInt("succeeded", 0)
        val fail = st.optInt("failed", 0)
        val target = st.optInt("target", 0)
        val paused = state == "已暂停" || state == "部分失败"

        val paneTag = when (activePane) {
            ActivePane.MAIN -> "主界面"
            ActivePane.SUB -> "副屏"
            ActivePane.TAROU -> "太郎"
            ActivePane.TOOL -> "工具台"
        }

        val summary = if (running) {
            "$paneTag · $task ($ok/$target 败$fail)"
        } else {
            "$paneTag · $state"
        }

        binding.menuStatusText.text = summary
        binding.menuStatusDot.setBackgroundColor(
            when {
                running -> getColor(R.color.gbf_green)
                paused -> getColor(R.color.gbf_red)
                else -> getColor(R.color.gbf_text_dim)
            }
        )

        styleFloatingBall(running = running, paused = paused)
        if (running && target > 0) {
            binding.floatingBallLabel.text = "$ok/$target"
            binding.floatingBallLabel.textSize = 13f
        } else {
            binding.floatingBallLabel.text = "⚔"
            binding.floatingBallLabel.textSize = 21f
        }

        if (blackoutActive) {
            binding.blackoutStatusText.text = "防烧屏挂机模式\n$summary\n$step\n\n双击屏幕解锁"
            val now = System.currentTimeMillis()
            if (now - lastBlackoutShiftAt > 45_000L) {
                lastBlackoutShiftAt = now
                binding.blackoutStatusText.translationX = ((-40..40).random()).toFloat()
                binding.blackoutStatusText.translationY = ((-90..90).random()).toFloat()
            }
        }

        if (running) {
            RunnerForegroundService.startOrUpdate(this, "$task · 成功$ok/失败$fail/共$target · $step")
            fgServiceRunning = true
        } else if (fgServiceRunning) {
            RunnerForegroundService.stop(this)
            fgServiceRunning = false
        }
    }

    @Deprecated("Deprecated in Java")
    override fun onBackPressed() {
        when {
            blackoutActive -> setBlackoutMode(false)
            binding.fabMenuOverlay.visibility == View.VISIBLE -> setMenuOpen(false)
            activePane != ActivePane.MAIN -> switchPane(ActivePane.MAIN)
            binding.mainWebView.canGoBack() -> binding.mainWebView.goBack()
            else -> super.onBackPressed()
        }
    }

    override fun onDestroy() {
        pollActive = false
        uiHandler.removeCallbacks(statusPollRunnable)
        RunnerForegroundService.stop(this)
        try { engine?.close() } catch (_: Exception) {}
        bridge.shutdown()
        super.onDestroy()
    }

    companion object {
        private const val GBF_HOME_URL = "https://game.granbluefantasy.jp/"
        private const val GBF_MYPAGE_URL = "https://game.granbluefantasy.jp/#mypage"
        private const val GBF_UNCLAIMED_URL = "https://game.granbluefantasy.jp/#quest/assist/unclaimed"
    }
}
