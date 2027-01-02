# GBF Auto Runner for Android

独立开源的 Android 客户端，基于 **Kotlin + Android 原生 WebView + `gomobile` 共享 Go 核心**，与 Windows 桌面端共享同一套自发/救援状态机、书签存储与纯本地太郎（Tarou）统计引擎。

## 核心特性
- **仿 SkyLeap 单手快捷底栏与手势**：底部集成 `◀`、`⟳`、`主页`、`未确认`、`书签`、`副屏`、`太郎`、`工具` 快捷入口，顶部状态条支持左右滑动快速前进/后退。
- **双 WebView【副屏】双开**：共享 `CookieManager` 登录态，挂机时可切到副屏逛仓库/商店，不中断主屏战斗。
- **纯本地内置太郎（Tarou）**：隐藏后台解析 WebView 实时接收 GBF Ajax / Socket.IO 战斗帧，本地保存掉落/热力图/配置数据，无需登录太郎账号。
- **免 Root / 免无障碍自动化**：通过应用内 `MotionEvent` 原生触控注入与 JS 桥接直接复用 Go 核心的 `quest_loop` / `assist_loop` 状态机。
- **防烧屏黑屏常亮挂机 + 前台保活服务**：支持一键进入纯黑极低亮度防烧屏遮罩（文字定时微移防烧屏，双击解锁）与 Android 前台常驻通知保活。

## 本地编译
依赖：Go 1.25+、`gomobile`、JDK 17、Android SDK 34 + NDK 26、Gradle 8.9+。

```powershell
# 一键编译 gbfcore.aar + APK（默认 arm64-v8a debug）
.\android\build_android.ps1
```
