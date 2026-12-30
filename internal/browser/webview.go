package browser

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"gbf-auto-runner/internal/bookmark"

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
	LogDir         string
	CDPPort        int
	Proxy          string // "", "direct" (--no-proxy-server), or proxy URL like "http://127.0.0.1:7897"
	Debug          bool
}

// DefaultConfig returns a mobile-friendly WebView2 configuration suitable for GBF.
func DefaultConfig() Config {
	return Config{
		Title:          "GBF Auto Runner (WebView2)",
		Width:          496,
		Height:         960,
		InitialURL:     "https://game.granbluefantasy.jp/",
		DataDir:        filepath.Join("data", "webview2"),
		BookmarkFile:   filepath.Join("data", "bookmarks.json"),
		UISettingsFile: filepath.Join("data", "ui_settings.json"),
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
	recorder      *DebugRecorder
	planCtrl      PlanController
	drawerMu      sync.Mutex
	drawerOpen    bool
	drawerDeltaPx int32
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

	wv := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:                      cfg.Debug,
		AutoFocus:                  true,
		DataPath:                   absDataDir,
		AdditionalBrowserArguments: joinedArgs,
		WindowOptions: webview2.WindowOptions{
			Title:  cfg.Title,
			Width:  cfg.Width,
			Height: cfg.Height,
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

	var uiStore *UISettingsStore
	if cfg.UISettingsFile != "" {
		uiStore, err = NewUISettingsStore(cfg.UISettingsFile)
		if err != nil {
			wv.Destroy()
			return nil, fmt.Errorf("init ui settings store: %w", err)
		}
	}

	h := &Host{
		cfg:        cfg,
		wv:         wv,
		bookmarks:  bmStore,
		uiSettings: uiStore,
		recorder:   NewDebugRecorder(cfg.LogDir),
	}
	h.applyWindowIcon()
	if err := h.installDebugToolbar(); err != nil {
		wv.Destroy()
		return nil, err
	}
	if err := h.installBookmarks(bmStore); err != nil {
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

// Run blocks on the native UI message loop until the window is closed or Terminate is called.
func (h *Host) Run() {
	defer h.wv.Destroy()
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
