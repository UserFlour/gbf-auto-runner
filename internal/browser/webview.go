//go:build windows

package browser

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"gbf-auto-runner/internal/bookmark"
	"gbf-auto-runner/internal/tarou"

	webview2 "github.com/jchv/go-webview2"
)

// ResolveAvailableCDPPort returns preferred if 127.0.0.1:preferred is free,
// otherwise allocates an available local TCP port to avoid conflicts with other apps.
func ResolveAvailableCDPPort(preferred int) int {
	if preferred > 0 {
		if ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", preferred)); err == nil {
			_ = ln.Close()
			return preferred
		}
	}
	if ln, err := net.Listen("tcp", "127.0.0.1:0"); err == nil {
		addr := ln.Addr().(*net.TCPAddr)
		_ = ln.Close()
		return addr.Port
	}
	if preferred > 0 {
		return preferred
	}
	return 9222
}

// Config controls the embedded WebView2 window and CDP debugging port.
type Config struct {
	Title          string
	Width          uint
	Height         uint
	InitialURL     string
	DataDir        string
	BookmarkFile   string
	UISettingsFile string
	TarouDir       string
	LogDir         string
	CDPPort        int
	Proxy          string // "", "direct" (--no-proxy-server), or proxy URL like "http://127.0.0.1:7897"
	Debug          bool
}

// DefaultConfig returns a mobile-friendly WebView2 configuration suitable for GBF.
func DefaultConfig() Config {
	return Config{
		Title:          "GBF Auto Runner (WebView2)",
		Width:          402,
		Height:         960,
		InitialURL:     "https://game.granbluefantasy.jp/",
		DataDir:        filepath.Join("data", "webview2"),
		BookmarkFile:   filepath.Join("data", "bookmarks.json"),
		UISettingsFile: filepath.Join("data", "ui_settings.json"),
		TarouDir:       filepath.Join("data", "tarou"),
		LogDir:         "logs",
		CDPPort:        9222,
		Proxy:          "direct",
		Debug:          true,
	}
}

// PlanController bridges the workflow PlanManager to WebView2 UI controls.
type PlanController interface {
	GetTasksJSON() (string, error)
	SaveTasksJSON(raw string) (string, error)
	GetAssistJSON() (string, error)
	SaveAssistJSON(raw string) (string, error)
	ToggleRun() (string, error)
	ToggleAssist() (string, error)
	StatusJSON() (string, error)
}

// Host wraps the native Windows WebView2 window.
type Host struct {
	cfg           Config
	wv            webview2.WebView
	bookmarks     *bookmark.Store
	uiSettings    *UISettingsStore
	tarou         *tarou.Server
	recorder      *DebugRecorder
	planCtrl      PlanController
	drawerMu      sync.Mutex
	drawerOpen    bool
	drawerDeltaPx int32
	subViewActive bool
}

// NewHost creates a WebView2 window with persistent UserDataFolder and remote debugging enabled.
// Must be called on the main OS thread (use runtime.LockOSThread in main).
func NewHost(cfg Config) (*Host, error) {
	absDataDir, err := filepath.Abs(cfg.DataDir)
	if err != nil {
		return nil, fmt.Errorf("resolve data dir: %w", err)
	}
	if err := os.MkdirAll(absDataDir, 0o755); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}

	// Build WebView2 additional browser arguments (CDP port + optional proxy override).
	var extraArgs []string
	existing := strings.TrimSpace(os.Getenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS"))
	if existing != "" {
		extraArgs = append(extraArgs, existing)
	}
	if cfg.CDPPort > 0 && !strings.Contains(existing, "--remote-debugging-port=") {
		extraArgs = append(extraArgs, fmt.Sprintf("--remote-debugging-port=%d", cfg.CDPPort))
	}
	// Prevent Chromium/WebView2 from freezing requestAnimationFrame and throttling JS timers
	// when the GBF window is occluded by other windows/fullscreen games or minimized during long FA battles.
	for _, flag := range []string{
		"--disable-background-timer-throttling",
		"--disable-renderer-backgrounding",
		"--disable-backgrounding-occluded-windows",
	} {
		if !strings.Contains(existing, flag) {
			extraArgs = append(extraArgs, flag)
		}
	}
	proxy := strings.TrimSpace(cfg.Proxy)
	if strings.EqualFold(proxy, "direct") || strings.EqualFold(proxy, "direct://") || strings.EqualFold(proxy, "none") {
		if !strings.Contains(existing, "--no-proxy-server") {
			extraArgs = append(extraArgs, "--no-proxy-server")
		}
	} else if proxy != "" && !strings.Contains(existing, "--proxy-server=") {
		extraArgs = append(extraArgs, "--proxy-server="+proxy)
	}
	joinedArgs := strings.Join(extraArgs, " ")
	if joinedArgs != "" {
		_ = os.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", joinedArgs)
	}

	var uiStore *UISettingsStore
	if cfg.UISettingsFile != "" {
		uiStore, err = NewUISettingsStore(cfg.UISettingsFile)
		if err != nil {
			return nil, fmt.Errorf("init ui settings store: %w", err)
		}
	}

	initW, initH := cfg.Width, cfg.Height
	if uiStore != nil {
		initW, initH = calcScaledWindowSize(cfg.Width, cfg.Height, uiStore.Get().Zoom)
	}

	wv := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:                      cfg.Debug,
		AutoFocus:                  true,
		DataPath:                   absDataDir,
		AdditionalBrowserArguments: joinedArgs,
		WindowOptions: webview2.WindowOptions{
			Title:  cfg.Title,
			Width:  initW,
			Height: initH,
			Center: true,
		},
	})
	if wv == nil {
		return nil, fmt.Errorf("failed to initialize WebView2 runtime (ensure Microsoft Edge WebView2 Runtime is installed)")
	}

	var bmStore *bookmark.Store
	if cfg.BookmarkFile != "" {
		bmStore, err = bookmark.NewStore(cfg.BookmarkFile)
		if err != nil {
			wv.Destroy()
			return nil, fmt.Errorf("init bookmark store: %w", err)
		}
	}

	tarouDir := cfg.TarouDir
	if tarouDir == "" {
		tarouDir = filepath.Join("data", "tarou")
	}
	tarouSrv, err := tarou.NewServer(tarouDir)
	if err != nil {
		wv.Destroy()
		return nil, fmt.Errorf("init tarou local server: %w", err)
	}

	h := &Host{
		cfg:        cfg,
		wv:         wv,
		bookmarks:  bmStore,
		uiSettings: uiStore,
		tarou:      tarouSrv,
		recorder:   NewDebugRecorder(cfg.LogDir),
	}
	h.applyWindowIcon()
	h.installSubView()
	if err := h.installDebugToolbar(); err != nil {
		_ = tarouSrv.Close()
		wv.Destroy()
		return nil, err
	}
	if err := h.installBookmarks(bmStore); err != nil {
		_ = tarouSrv.Close()
		wv.Destroy()
		return nil, err
	}

	if cfg.InitialURL != "" {
		wv.Navigate(cfg.InitialURL)
	}

	return h, nil
}

// Bookmarks returns the Go bookmark store attached to this host.
func (h *Host) Bookmarks() *bookmark.Store {
	return h.bookmarks
}

// Recorder returns the debug session recorder attached to this host.
func (h *Host) Recorder() *DebugRecorder {
	return h.recorder
}

// AttachPlanController connects a PlanController to handle【脚本规划】and【开始脚本】UI actions.
func (h *Host) AttachPlanController(pc PlanController) {
	h.planCtrl = pc
}

// AttachTarouCDP hooks CDP WebSocket frame events into the local Tarou battle tracker.
func (h *Host) AttachTarouCDP(cdp *CDPClient) {
	if h == nil || h.tarou == nil || cdp == nil {
		return
	}
	cdp.OnEvent(func(ev CDPEvent) {
		if ev.Method != "Network.webSocketFrameReceived" {
			return
		}
		var p struct {
			Response struct {
				PayloadData string `json:"payloadData"`
			} `json:"response"`
		}
		if json.Unmarshal(ev.Params, &p) == nil && strings.HasPrefix(p.Response.PayloadData, "42") {
			h.tarou.PushWebSocketFrame(p.Response.PayloadData)
		}
	})
}

// EnableTarouNetwork acquires CDP Network events so live battle WebSocket frames reach Tarou continuously.
func (h *Host) EnableTarouNetwork(ctx context.Context, cdp *CDPClient) {
	if h == nil || h.tarou == nil || cdp == nil {
		return
	}
	_ = cdp.AcquireNetwork(ctx)
}

// Run blocks on the native UI message loop until the window is closed or Terminate is called.
func (h *Host) Run() {
	defer func() {
		if h.tarou != nil {
			_ = h.tarou.Close()
		}
		h.wv.Destroy()
	}()
	h.wv.Run()
}

// Terminate closes the WebView2 window safely from any goroutine.
func (h *Host) Terminate() {
	if h.wv != nil {
		h.wv.Terminate()
	}
}

// Navigate navigates the WebView2 window from any goroutine.
func (h *Host) Navigate(url string) {
	if h.wv != nil {
		h.wv.Dispatch(func() {
			h.wv.Navigate(url)
		})
	}
}
