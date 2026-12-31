package main

import (
	"context"
	"flag"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"gbf-auto-runner/internal/browser"
	"gbf-auto-runner/internal/workflow"
)

func main() {
	runtime.LockOSThread()

	// Always anchor relative paths (data/, logs/, assets/) to the executable's directory
	// so desktop shortcuts, UU Accelerator launches, and portable folders always find data/.
	if exePath, err := os.Executable(); err == nil {
		if exeDir := filepath.Dir(exePath); exeDir != "" {
			_ = os.Chdir(exeDir)
		}
	}

	cfg := browser.DefaultConfig()
	flag.IntVar(&cfg.CDPPort, "port", cfg.CDPPort, "WebView2 CDP debugging port")
	flag.UintVar(&cfg.Width, "width", cfg.Width, "WebView2 window width")
	flag.UintVar(&cfg.Height, "height", cfg.Height, "WebView2 window height")
	flag.StringVar(&cfg.InitialURL, "url", cfg.InitialURL, "Initial URL to open")
	flag.StringVar(&cfg.DataDir, "data", cfg.DataDir, "Persistent WebView2 user data directory")
	flag.StringVar(&cfg.Proxy, "proxy", cfg.Proxy, "Proxy mode: empty (system), 'direct' (ignore system proxy), or proxy URL")
	flag.Parse()

	// Avoid port 9222 conflicts with Chrome/Edge/VSCode/other WebView2 instances on other machines.
	cfg.CDPPort = browser.ResolveAvailableCDPPort(cfg.CDPPort)

	_ = os.MkdirAll(filepath.Join("assets", "templates"), 0o755)
	_ = os.MkdirAll(filepath.Join("assets", "captures"), 0o755)

	host, err := browser.NewHost(cfg)
	if err != nil {
		log.Fatalf("初始化 WebView2 失败: %v", err)
	}

	rootCtx, rootCancel := context.WithCancel(context.Background())
	defer rootCancel()

	cdp := browser.NewCDPClient(cfg.CDPPort)
	host.Recorder().AttachCDP(cdp)
	host.AttachTarouCDP(cdp)

	runner := workflow.NewRunner(
		cdp,
		filepath.Join("assets", "templates"),
		filepath.Join("assets", "captures"),
		log.New(io.Discard, "", 0),
	)
	runner.SetRecorder(host.Recorder())
	planMgr, err := workflow.NewPlanManager(runner, filepath.Join("data", "plan.json"))
	if err != nil {
		log.Fatalf("初始化脚本规划管理器失败: %v", err)
	}
	planMgr.SetOnComplete(func(title, msg string) {
		host.NotifyScriptDone(title, msg)
	})
	host.AttachPlanController(planMgr)

	// Connect to WebView2 CDP endpoint in background once the window initializes.
	go func() {
		if err := cdp.WaitAndConnect(rootCtx, 20*time.Second); err == nil {
			netCtx, cancel := context.WithTimeout(rootCtx, 3*time.Second)
			host.EnableTarouNetwork(netCtx, cdp)
			cancel()
		}
	}()

	// Blocks on native Win32 UI loop until the window is closed.
	host.Run()
	planMgr.Stop()
	host.Recorder().Stop()
	rootCancel()
	_ = cdp.Close()
}
