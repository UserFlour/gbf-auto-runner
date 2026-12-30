<div align="center">

<img src="assets/icon.png" alt="GBF Auto Runner Logo" width="112" height="112" />

# GBF Auto Runner

**基于 Go + Windows WebView2 + CDP 的碧蓝幻想（Granblue Fantasy）轻量桌面客户端与自动化工具**

[![Go Version](https://img.shields.io/badge/Go-1.25%2B-00ADD8?style=flat-square&logo=go&logoColor=white)](https://go.dev/)
[![Platform](https://img.shields.io/badge/Platform-Windows%2010%2F11-0078D6?style=flat-square&logo=windows&logoColor=white)](#环境要求)
[![CGO](https://img.shields.io/badge/CGO-Zero%20Dependency-2EA44F?style=flat-square)](#从源码编译)
[![License](https://img.shields.io/badge/License-MIT-F5A623?style=flat-square)](LICENSE)

[核心特性](#-核心特性) · [架构概览](#-架构概览) · [快速上手](#-快速上手) · [功能使用指南](#-功能使用指南) · [免责声明](#-免责声明)

</div>

---

## ✨ 核心特性

### ⚔️ 自动化工作流（DOM 定位 + CDP 后台点击）
- **不抢鼠标、抗窗口缩放**：通过 Chrome DevTools Protocol（CDP）进行 DOM 元素可见性检测与视口坐标点击，支持后台运行，缩放页面或切屏游玩其他游戏均不干扰操作。
- **自发规划（Self-Host Queue）**
  - 一键录入当前选召页面为自发任务，支持自定义轮次、重命名、删除、直达跳转。
  - 支持**多级目录分组**、目录展开/收起、目录一键全选/取消，以及**左侧句柄自由拖拽排序与跨目录移动**。
  - 结算页等待服务器接口落盘后极速直跳选召页开启下一轮，自动规避 `Processing. Please wait.` 弹窗竞态。
  - 自发多人本团灭后不误退，自动关闭提示并等待路人队友收尾，击破后自动进入结算。
  - 内置 `create_quest` HTTP 4xx/5xx 保护熔断（今日自发上限/素材不足时自动跳过并推进下一任务）。
- **救援规划（Assist Raid Finder）**
  - 监听游戏原生救援列表接口（`assist_list`），按 **Boss 剩余血量下限 / 参战人数上限 / 消耗 BP 上限** 智能筛选进房，已满/已结束房间自动加入 3 分钟冷却黑名单。
  - 三种战斗策略可选：**打完（Boss 击破或全灭）** / **指定回合退出** / **摸一下就退（Wanpan）**。
  - 完整处理 3 场同时参战上限（20~30s 随机冷却后自动刷新）与**未确认结算（Pending Battles）**上限自动清空。

### 🧭 原生感无遮挡 UI（Shadow DOM 隔离）
- **右侧展开工作台**：零顶部遮挡，在游戏右侧竖栏底部无缝融合【工具】按钮，点击后自动向右延展独立窗口宽度展示工作台，完美保留游戏原生底部固定栏。
- **独立书签侧栏**：完全重写为 Shadow DOM 独立悬浮条，与工具栏及页面缩放原子同步，兼容导入/导出 `GBF-Bookmark-Config.json`。
- **画质与舒适度**：支持自由调节**页面缩放（50%–250% + Ctrl 滚轮）**与**全窗口亮度（20%–150%）**，配置自动持久化。

### 🛡️ 稳定性、网络与安全保护
- **战斗网络心跳**：通过 CDP 监听战斗收发包判断战斗是否存活，避免超长战斗误判超时，同时能在真正断线/卡死时自动标记本轮失败并恢复下一轮。
- **直连网络（友好支持 UU 加速器）**：默认启动参数自带 `--no-proxy-server`，绕过本地系统代理（如 Clash），直接配合进程模式加速器使用。
- **Debug 全量录制**：一键开关 Debug 模式，自动记录页面跳转、DOM 点击与非静态网络抓包，并按 **5 分钟**自动分卷归档到 `logs/`。
- **脚本完成通知**：支持在脚本完成或安全暂停时按需开启 **系统提示音**、**Windows 原生通知弹窗** 与 **自动窗口置顶**，附带一键测试预览。
- **安全暂停机制**：内置人机验证 / 验证码检测，触发时立即停止自动化流程并提示手动处理。

---

## 🏗️ 架构概览

```mermaid
flowchart LR
    UI["WebView2 窗口\n(Shadow DOM 工具栏 & 书签)"] <-->|"Go Binding"| Host["browser.Host\n(窗口/缩放/亮度/配置)"]
    Host --> Plan["workflow.PlanManager\n(自发队列 / 救援状态机)"]
    Plan -->|"DOM 定位 & 后台点击\n网络心跳 & 接口监听"| CDP["Pure-Go CDP Client\n(ws://127.0.0.1:9222)"]
    CDP <--> WebView["Chromium / WebView2 渲染进程\n(game.granbluefantasy.jp)"]
    Host --> Store["本地持久化 data/\nplan.json · bookmarks.json\nassist_plan.json · ui_settings.json"]
```

### 目录结构

```text
├── cmd/runner/
│   ├── main.go                    # GUI 入口（自动锚定 exe 目录，无黑框启动）
│   ├── app.ico                    # 多分辨率应用图标
│   └── rsrc_windows_amd64.syso    # 内嵌 Windows 图标资源
├── internal/
│   ├── bookmark/                  # 书签持久化存储（兼容油猴书签 JSON）
│   ├── browser/
│   │   ├── webview.go             # WebView2 宿主、直连参数、组件装配
│   │   ├── cdp.go                 # 纯 Go CDP 客户端（事件订阅、DOM 查询、DPR 适配点击）
│   │   ├── toolbar.go             # 右侧 Shadow DOM 工具栏与各规划视图
│   │   ├── bookmark_ui.go         # 右侧 Shadow DOM 书签条
│   │   ├── window_win.go          # Win32 窗口平滑展宽与图标设置
│   │   ├── ui_settings.go         # 缩放与亮度持久化
│   │   └── recorder.go            # Debug 开关录包器（5 分钟自动分卷）
│   ├── workflow/
│   │   ├── runner.go              # 通用操作封装、随机抖动、安全检测
│   │   ├── plan_manager.go        # 任务/目录管理、执行统计与实时日志
│   │   ├── quest_loop.go          # 自发状态机（心跳、团灭等队友、极速重开）
│   │   └── assist_loop.go         # 救援状态机（筛选、黑名单、3房限制、未确认清理）
│   └── vision/                    # 可选纯 Go 模板匹配模块（Canvas 兜底）
└── assets/icon.png                # README 展示图标
```

---

## 🚀 快速上手

### 环境要求
- **操作系统**：Windows 10 / 11（64 位）
- **运行依赖**：系统内置 Microsoft Edge WebView2 Runtime（Win11 及新版 Win10 默认自带）
- **编译环境（仅从源码编译需要）**：Go `1.25+`（**纯 Go 零 CGO**，无需安装 GCC/MinGW）

### 直接下载运行（推荐）

前往 [Releases 页面](https://github.com/UserFlour/gbf-auto-runner/releases/latest) 下载最新的 `gbf-auto-runner-v1.0.0-windows-amd64.zip`，解压到任意目录后直接双击 `gbf-auto-runner.exe` 即可运行。

### 从源码编译

```powershell
# 1. 克隆仓库
git clone https://github.com/UserFlour/gbf-auto-runner.git
cd gbf-auto-runner

# 2. 运行单元测试
go test ./...

# 3. 编译无黑框 Windows GUI 可执行文件（自动内嵌图标）
go build -ldflags="-H windowsgui" -o bin/gbf-auto-runner.exe ./cmd/runner
```

直接双击运行 `bin\gbf-auto-runner.exe` 即可启动。

---

## 📖 功能使用指南

### 1. 首次启动与登录
- 启动后会自动打开独立 WebView2 窗口并进入 `https://game.granbluefantasy.jp/`。
- 登录态与缓存持久化保存在同目录 `data/webview2/` 下，下次打开免重新登录。

### 2. 自发规划与一键执行
1. 点击页面右下角侧边栏的 **【工具】** 按钮展开工作台，进入 **【自发规划】**。
2. 在游戏中打开任意副本的**选召唤页面**，点击 **【录入】** 即可将该副本加入任务列表。
3. 可创建目录并将任务拖拽至目录内管理，勾选需要执行的任务并设定轮次。
4. 返回工具主页，点击 **【开始自发】**，在下方 **当前进程** 面板实时查看执行进度与每项任务统计。

### 3. 救援规划
1. 进入 **【救援规划】**，设定目标次数、Boss 最低血量、最大人数、最大 BP 及战斗退出策略（打完 / 指定回合退出 / 摸一下就退）。
2. 返回工具主页点击 **【开始救援】**，程序会自动跳转至 `#quest/assist` 按条件刷房并处理常见弹窗与未确认结算。

### 4. 网络与便携迁移
- **配合 UU 加速器**：程序已默认禁用系统代理直连，直接在 UU 加速器中自定义添加 `gbf-auto-runner.exe` 即可享受加速。
- **跨设备迁移**：将 `gbf-auto-runner.exe` 与同目录下的 `data/` 文件夹（可排除体积较大的 `data/webview2/` 缓存）打包拷贝至新电脑，解压双击即可保留所有书签与任务配置。

---

## ⚠️ 免责声明

- 本项目仅供个人学习 **Go / Windows WebView2 / Chrome DevTools Protocol (CDP)** 技术研究与交流使用。
- 使用任何自动化工具操作网页游戏均可能违反游戏运营商的服务条款（ToS），请自行评估并承担相应风险。
- 本项目不提供任何绕过人机验证（CAPTCHA）或修改游戏客户端数据的功能。

---

<div align="center">
Made with Go & WebView2 · Licensed under <a href="LICENSE">MIT</a>
</div>
