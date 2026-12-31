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

### 🧭 原生感无遮挡 UI（双开副界面 + 内置太郎本地统计 + Shadow DOM 隔离）
- **右侧展开三模式工作台**：零顶部遮挡，在游戏右侧竖栏底部无缝融合 **【副界面】**、**【太郎】** 与 **【工具】** 按钮，点击后自动向右延展独立窗口宽度并支持三模式秒切，完美保留游戏原生底部固定栏。
- **原生双 WebView2【副界面】双开**：
  - 复用同一登录态与 Cookie，左右独立非重叠并排渲染，左侧挂机进本触发整页重载时右侧完全不刷新、不闪屏；CDP 自动化目标永久锁定左侧主界面，彻底零干扰。
  - **书签智能路由**：展开【副界面】时书签栏自动显示 `↗ 副界面` 提示标，点击任意书签（含刷新/前进/后退）均直接作用于右侧副界面，方便左侧挂机的同时在右侧逛仓库/商店。
  - **无缝切回不丢失进度**：在【副界面】中途切换到【太郎】或【工具】时，副界面常驻内存保持当前页面与滚动位置，再次点【副界面】瞬间原地切回。
- **内置太郎（Tarou）纯本地游客统计模式**：无需登录太郎账号、不接入引继码、零云端上传，所有数据保存在本地 `data/tarou/`：
  - 主页资源/消耗/活动进度/攒井折算/素材监控/巡岛跳转、**纯本地猎金与沙漏掉落统计**（含 365 天讨伐热力图）、实时战斗伤害与特动面板、队伍编成与一键配置截图、历史战斗轴与本地配置检索、神器甄选、禁祸祛除、沙盒肉鸽地图、标记玩家与抽卡模拟。
- **独立书签侧栏**：完全重写为 Shadow DOM 独立悬浮条，与工具栏及页面缩放原子同步，兼容导入/导出 `GBF-Bookmark-Config.json`。
- **画质、舒适度与自适应窗口**：支持自由调节**页面缩放（50%–250% + Ctrl 滚轮）**与**全窗口亮度（20%–150%）**，配置自动持久化，且**每次启动自动按上次保存的缩放比例拉伸或收窄窗口**，让页面比例始终贴合美观。

### 🛡️ 稳定性、网络与安全保护
- **三重战斗心跳与后台防节流**：同时监听 HTTP 战斗包、WebSocket 实时帧与页面 `window.stage.gGameStatus` 战斗进度，默认禁用 Chromium 后台/遮挡渲染节流，切屏游玩其他全屏游戏也不停顿、不误判。
- **直连网络（友好支持 UU 加速器）**：默认通过原生 COM 接口传入 `--no-proxy-server`，绕过本地系统代理（如 Clash），完美兼容普通用户与 `Administrator` 管理员账户配合进程模式加速器使用。
- **全自动 Debug 录包与失败现场取证**：启动自发/救援时自动开启 Debug 录制（按 5 分钟自动分卷），统一记录网络收发、异常断连、脚本状态机步骤与 CDP 点击坐标；每当发生单轮失败或熔断时自动抓取现场 **PNG 截图 + 完整 DOM HTML + 弹窗与战斗内存 JSON 报告** 存入 `failures/`。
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
│   │   ├── toolbar.go             # 右侧 Shadow DOM 工具栏、三模式入口按钮与规划视图
│   │   ├── subview.go             # 右侧原生副界面双开控制器、视觉同步与书签路由
│   │   ├── bookmark_ui.go         # 独立 Shadow DOM 书签条（支持副界面路由切换）
│   │   ├── window_win.go          # Win32 启动缩放自适应、分栏展宽与图标设置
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

前往 [Releases 页面](https://github.com/UserFlour/gbf-auto-runner/releases/latest) 下载最新的 `gbf-auto-runner-v*-windows-amd64.zip`，解压到任意目录后直接双击 `gbf-auto-runner.exe` 即可运行。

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
