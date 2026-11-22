<div align="center">

# EcoPaste

**面向 macOS 与 Windows 的本地优先原生剪贴板管理工具**

基于 Rust 核心引擎与平台原生界面（macOS SwiftUI/AppKit、Windows WinUI 3）构建，无 WebView 运行时开销。

<br />

[![CI](https://img.shields.io/github/actions/workflow/status/haoch1/EcoPaste/ci.yml?branch=main&style=flat-square&label=CI)](https://github.com/haoch1/EcoPaste/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/haoch1/EcoPaste?include_prereleases&style=flat-square&label=Release)](https://github.com/haoch1/EcoPaste/releases)
![Rust](https://img.shields.io/badge/Rust-Workspace-000000?style=flat-square&logo=rust&logoColor=white)
![macOS](https://img.shields.io/badge/macOS-14%2B-000000?style=flat-square&logo=apple&logoColor=white)
![Windows](https://img.shields.io/badge/Windows-WinUI_3-0078D4?style=flat-square&logo=windows&logoColor=white)
[![License](https://img.shields.io/badge/License-Apache_2.0-blue?style=flat-square)](./LICENSE)

<br />

[下载安装](#下载安装) · [功能概览](#功能概览) · [系统架构](#系统架构) · [快捷键](#快捷键) · [开发与构建](#开发与构建) · [架构文档](./docs/ARCHITECTURE.md)

</div>

---

## 简介

EcoPaste 是一个开源桌面剪贴板管理工具。本项目参考 [EcoPasteHub/EcoPaste](https://github.com/EcoPasteHub/EcoPaste) 的产品定位，采用完全解耦的 **Rust 核心引擎 + 平台原生薄 UI 外壳** 架构重新实现：

- **无 WebView 开销**：macOS 端基于 SwiftUI 与 AppKit 原生非激活 `NSPanel`，Windows 端基于 WinUI 3 与 Mica 材质，常驻内存低、唤起迅速且不打断前台应用焦点。
- **核心逻辑全量下沉 Rust**：采集管线、SQLite 持久化、内容寻址存储、多语言检索、转换动作、加密备份与端到端同步均在独立 Cargo Workspace 中实现，双端 UI 仅负责视图渲染与事件订阅。
- **本地优先、同步就绪**：默认全部数据留存本地，底层数据模型内置 ULID、混合逻辑时钟（HLC）与软删除墓碑，可直接支持零知识端到端加密同步。

## 下载安装

前往 [GitHub Releases](https://github.com/haoch1/EcoPaste/releases) 下载对应平台的安装包：

| 平台 | 文件 | 说明 |
| :--- | :--- | :--- |
| **macOS (Apple Silicon)** | `EcoPaste-<version>-macos-arm64.dmg` | 打开镜像后将 `EcoPaste.app` 拖入 `Applications` 即可使用 |
| **Windows (x64 安装版)** | `EcoPaste-<version>-windows-x64-setup.exe` | 标准安装向导，支持开始菜单与桌面快捷方式 |
| **Windows (x64 便携版)** | `EcoPaste-<version>-windows-x64-portable.zip` | 免安装，解压后直接运行 `EcoPaste.WinUI.exe` |

> 发布新版本时，只需推送 `v*` 标签（如 `git tag v2.0.0 && git push origin v2.0.0`）或在 Actions 页面手动运行 Release 工作流，即可自动构建双端安装包并发布。

## 功能概览

| 能力模块 | 核心实现 |
| :--- | :--- |
| **多格式采集** | 支持纯文本、HTML、RTF、图片、文件路径、链接及色值采集，自动记录来源应用。 |
| **两段式管线** | 同步热路径完成隐私过滤、自写回环抑制、BLAKE3 去重与落盘；后台 Worker 异步生成缩略图与 OCR 索引。 |
| **混合存储** | 嵌入式 SQLite（WAL 模式）存储元数据与索引；图片与富文本进入 BLAKE3 两级分片 CAS 对象存储，支持引用 GC。 |
| **多语言检索** | 写入同事务生成 ASCII 词元、CJK 单双字与滑动窗口拼音/首字母至 SQLite FTS5，支持单字中文、拼音、首字母与备注毫秒检索。 |
| **智能动作** | 内置 `ClipboardAction` 管线：JSON 格式化/压缩、追踪链接参数清洗、敏感 Token/邮箱脱敏、Base64 编解码、纯文本提取、OCR 提取。 |
| **隐私防护** | 自动识别 macOS `ConcealedType`/`TransientType` 与 Windows 隐私剪贴板格式，内置主流密码管理器忽略规则与大小阈值限制。 |
| **加密备份与同步** | `.ecopastebak` 加密归档与目录 E2EE 同步均采用 Argon2id + XChaCha20-Poly1305，密钥释放自动清零，基于 HLC 实现 LWW 确定性收敛。 |

## 系统架构

```mermaid
flowchart TB
    subgraph UI["原生 UI 外壳层（无 WebView，零业务逻辑）"]
        direction LR
        MacUI["macOS 客户端<br/>SwiftUI + AppKit NSPanel"]
        WinUI["Windows 客户端<br/>WinUI 3 + Mica (.NET 8)"]
    end

    subgraph FFI["双出口 FFI 边界 (crates/core-ffi)"]
        direction LR
        UniFFI["UniFFI 绑定<br/>静态链接 libecopaste_ffi.a"]
        CABI["Panic-safe C ABI<br/>EcoPaste.Core P/Invoke"]
    end

    subgraph Core["Rust 核心引擎 (Cargo Workspace)"]
        direction TB
        Engine["core-engine · ClipboardEngine 应用门面与事件总线"]
        subgraph Services["核心领域服务"]
            direction LR
            Pipeline["core-pipeline<br/>采集 / 隐私 / 异步缩略图"]
            Storage["core-storage<br/>SQLite WAL + CAS + 加密备份"]
            Search["core-search<br/>CJK + 拼音 FTS5 分析器"]
            Actions["core-actions<br/>Transform 动作注册表"]
            Sync["core-sync<br/>HLC LWW + E2EE 同步"]
        end
        Model["core-model · 领域模型 / ULID / HLC / 事件与错误定义"]
    end

    subgraph Platform["操作系统抽象层 (platform-api Trait)"]
        direction LR
        PMac["platform-macos<br/>NSPasteboard / NSWorkspace / CGEvent"]
        PWin["platform-windows<br/>windows-rs Win32 / SendInput"]
        PLinux["platform-linux<br/>clipboard-rs / 无头回退"]
    end

    MacUI --> UniFFI
    WinUI --> CABI
    UniFFI --> Engine
    CABI --> Engine
    Engine --> Pipeline & Storage & Search & Actions & Sync
    Pipeline & Storage & Search & Actions & Sync --> Model
    Engine --> PMac & PWin & PLinux
```

更多关于数据流、FTS5 检索分词策略、HLC 冲突收敛与安全边界的说明，请参阅 [架构设计文档](./docs/ARCHITECTURE.md)。

## 快捷键

| 操作 | macOS | Windows | 说明 |
| :--- | :--- | :--- | :--- |
| 唤起 / 隐藏面板 | `Option + V` | `Alt + V` | 全局快捷键，非激活置顶浮窗 |
| 切换选中项 | `↑` / `↓` | `↑` / `↓` | 同步更新预览面板与可用动作 |
| 粘贴 | `Return` 或双击 | `Enter` 或双击 | 写回剪贴板并向原应用触发粘贴 |
| 纯文本粘贴 | `Shift + Return` | `Shift + Enter` | 去除富文本格式后粘贴 |
| 关闭面板 | `Esc` | `Esc` | 隐藏窗口并还原焦点 |

## 模块结构

| 路径 | 说明 |
| :--- | :--- |
| `crates/core-model` | 领域模型、ULID、混合逻辑时钟（HLC）、配置与单向事件定义 |
| `crates/core-search` | ASCII + CJK 单双字 + 滑动窗口拼音/首字母 FTS5 分词与查询构建 |
| `crates/core-storage` | SQLite WAL 仓储、BLAKE3 分片 CAS 对象存储、Argon2id/XChaCha20 加密备份 |
| `crates/core-pipeline` | 隐私过滤、自写回环抑制、去重提权、后台异步缩略图与 OCR Worker |
| `crates/core-actions` | 可扩展 `ClipboardAction` 转换动作管线 |
| `crates/core-sync` | 零知识 E2EE 增量同步引擎与目录同步适配器 |
| `crates/core-engine` | 统一应用门面 `ClipboardEngine` 与剪贴板监听调度 |
| `crates/core-ffi` | UniFFI（Swift）与 C ABI（.NET）双出口桥接层及 `uniffi-bindgen` |
| `crates/platform-*` | 平台 Trait 定义与 macOS / Windows / Linux 原生系统适配 |
| `apps/macos` | macOS 原生客户端（SwiftPM、SwiftUI、AppKit `NSPanel`、Carbon 全局热键） |
| `apps/windows` | Windows 原生客户端（.NET 8 `EcoPaste.Core`、xUnit 跨语言集成测试、`EcoPaste.WinUI`） |

## 开发与构建

### 环境要求

- **通用**：Rust 稳定版工具链（通过 `rust-toolchain.toml` 自动配置 `rustfmt` 与 `clippy`）
- **macOS**：macOS 14+、Xcode 15+（Swift 5.9+）
- **Windows**：Windows 10/11 (x64)、.NET 8 SDK、Visual Studio 2022（含 MSBuild 与 Windows App SDK）

### 本地全量验证（Linux / macOS）

运行 Clippy（零警告检查）、Rust 单元测试、Swift UniFFI 绑定生成及 `.NET 8 <-> Rust FFI` 跨语言集成测试：

```bash
bash scripts/verify-all.sh
```

### 构建 macOS 原生应用（`.app`）

```bash
bash apps/macos/Scripts/build-macos.sh release
```

构建产物位于 `apps/macos/build/EcoPaste.app`。

### 构建 Windows 原生应用（WinUI 3）

```powershell
cargo build -p ecopaste-ffi --release --lib

$env:ECOPASTE_FFI_LIB_PATH = "$PWD\target\release\ecopaste_ffi.dll"
dotnet test apps/windows/EcoPaste.Core.Tests/EcoPaste.Core.Tests.csproj

msbuild apps/windows/EcoPaste.WinUI/EcoPaste.WinUI.csproj `
  /restore `
  /p:Configuration=Release `
  /p:Platform=x64 `
  /p:RuntimeIdentifier=win-x64
```

## 后续计划

- [ ] 接入原生 OCR（macOS Apple Vision / Windows `Windows.Media.Ocr`）
- [ ] 支持原生文件与图片拖出（Native Drag Out）
- [ ] 新增 WebDAV / S3 端到端加密同步适配器
- [ ] 支持自定义 Action 插件扩展（WASM / 脚本）
- [ ] 探索 Linux 原生桌面壳实现

## 致谢与协议

- 产品理念致谢 [EcoPasteHub/EcoPaste](https://github.com/EcoPasteHub/EcoPaste)。
- 本项目基于 [Apache License 2.0](./LICENSE) 开源。
