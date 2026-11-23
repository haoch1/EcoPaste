<div align="center">

<img src="./assets/icons/logo.png" alt="EcoPaste" width="88" height="88" />

# EcoPaste

**面向 Windows 的本地优先、纯 Rust + GPUI 原生单文件剪贴板管理工具**

零 WebView、零 .NET 运行时、DirectX GPU 加速渲染，安装目录仅含单一 `EcoPaste.exe`。

<br />

[![CI](https://img.shields.io/github/actions/workflow/status/haoch1/EcoPaste/ci.yml?branch=main&style=flat-square&label=CI)](https://github.com/haoch1/EcoPaste/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/haoch1/EcoPaste?include_prereleases&style=flat-square&label=Release)](https://github.com/haoch1/EcoPaste/releases)
![Rust](https://img.shields.io/badge/Rust-GPUI-000000?style=flat-square&logo=rust&logoColor=white)
![Windows](https://img.shields.io/badge/Windows-10%20%2F%2011%20x64-0078D4?style=flat-square&logo=windows&logoColor=white)
[![License](https://img.shields.io/badge/License-Apache_2.0-blue?style=flat-square)](./LICENSE)

<br />

[下载安装](#下载安装) · [功能概览](#功能概览) · [系统架构](#系统架构) · [快捷键](#快捷键) · [开发与构建](#开发与构建) · [架构文档](./docs/ARCHITECTURE.md)

</div>

---

## 简介

EcoPaste 是一个专注 Windows 平台的开源剪贴板管理工具。本项目参考 [EcoPasteHub/EcoPaste](https://github.com/EcoPasteHub/EcoPaste) 的产品理念，采用 **纯 Rust 核心引擎 + GPUI GPU 渲染原生界面** 重新实现：

- **单一原生可执行文件**：不依赖 WebView2、Electron 或 .NET Runtime，发布编译启用 `opt-level = "z"`、`fat LTO` 与符号裁剪，安装后仅有单一 `EcoPaste.exe`，纯净 Windows 双击即开。
- **GPU 120fps 流畅渲染**：界面基于 Zed 开源的 GPUI（Windows DirectX 硬件加速），支持深浅双主题、中文输入法（IME）原生上屏、色值真实色块、图片缩略图直渲与高密度虚拟滚动列表。
- **原生桌面交互体验**：内置原版 EcoPaste 托盘与任务栏图标、系统托盘右键中文菜单、单实例防多开、`Alt+V` 全局唤起、Windows 11 DWM 圆角与粘贴前自动交还前台焦点。
- **本地优先、同步就绪**：数据全部存于本地 SQLite（WAL）+ BLAKE3 内容寻址存储（CAS），底层原生采用 ULID + 混合逻辑时钟（HLC）+ 软删除墓碑，支持零知识端到端加密目录同步。

## 下载安装

前往 [GitHub Releases](https://github.com/haoch1/EcoPaste/releases) 下载对应版本：

| 分发形式 | 文件名 | 说明 |
| :--- | :--- | :--- |
| **Windows 安装版 (x64)** | `EcoPaste-<version>-windows-x64-setup.exe` | 图形化安装向导，安装目录仅含单一 `EcoPaste.exe`，支持开始菜单与桌面快捷方式 |
| **Windows 单文件便携版 (x64)** | `EcoPaste-<version>-windows-x64-portable.exe` | 无需安装、无需解压，双击直接运行 |
| **校验清单** | `SHA256SUMS.txt` | 用于核对安装包 SHA-256 哈希 |

## 功能概览

| 能力模块 | 核心实现 |
| :--- | :--- |
| **多格式采集** | 支持纯文本、HTML、RTF、图片、文件路径、链接及色值采集，自动识别并记录来源进程。 |
| **两段式异步管线** | 同步热路径完成隐私过滤、自写回环抑制、BLAKE3 去重与落盘；后台 Worker 异步生成缩略图并刷新索引。 |
| **混合存储** | 嵌入式 SQLite（WAL 模式）存储元数据与索引；图片与富文本进入 BLAKE3 两级分片 CAS 对象存储，支持一键垃圾回收。 |
| **多语言毫秒检索** | 写入同事务生成 ASCII 词元、CJK 单双字与滑动窗口拼音/首字母至 SQLite FTS5，支持单字中文、句中拼音、首字母与备注即时检索。 |
| **智能转换动作** | 内置 `ClipboardAction` 管线：JSON 格式化/压缩、追踪链接清洗、敏感 Token/邮箱脱敏、Base64 编解码、纯文本提取、OCR 提取。 |
| **隐私防护** | 自动识别 Windows `ExcludeClipboardContentFromMonitorProcessing` 等隐私格式与密码管理器进程，支持大小阈值限制。 |
| **加密备份与 E2EE 同步** | `.ecopastebak` 加密归档与目录双向同步均采用 Argon2id + XChaCha20-Poly1305，密钥释放自动清零，基于 HLC 实现 LWW 确定性收敛。 |

## 系统架构

```mermaid
flowchart TB
    subgraph UI["Windows 原生 UI 层 (apps/ecopaste-gpui · 纯 Rust 单二进制)"]
        direction LR
        GPUI["GPUI DirectX GPU 界面<br/>深浅主题 / 中文 IME / 虚拟列表 / 预览工作台"]
        WinSys["Win32 原生集成<br/>托盘菜单 / Alt+V 热键 / DWM 圆角 / 单实例"]
    end

    subgraph Core["Rust 核心引擎 (Cargo Workspace · 零 FFI 直调)"]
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

    subgraph Platform["Windows 系统适配层 (platform-api Trait)"]
        PWin["platform-windows<br/>windows-rs 隐私格式 / 前台进程 / SendInput Ctrl+V"]
    end

    GPUI & WinSys --> Engine
    Engine --> Pipeline & Storage & Search & Actions & Sync
    Pipeline & Storage & Search & Actions & Sync --> Model
    Engine --> PWin
```

更多关于采集流水线、FTS5 检索分词策略、HLC 冲突收敛与安全边界的说明，请参阅 [架构设计文档](./docs/ARCHITECTURE.md)。

## 快捷键

| 操作 | 快捷键 | 说明 |
| :--- | :--- | :--- |
| 唤起 / 隐藏面板 | `Alt + V` | 全局快捷键，置顶浮现；隐藏时自动退入系统托盘 |
| 聚焦搜索框 | `Ctrl + F` / `Ctrl + K` | 快速输入中文、单字、拼音或首字母过滤 |
| 上下切换条目 | `↑` / `↓` | 同步更新右侧详情预览与智能转换动作 |
| 粘贴 | `Enter` 或双击 | 隐藏面板交还前台焦点后，自动写入并触发 `Ctrl+V` |
| 纯文本粘贴 | `Shift + Enter` | 粘贴记录中的纯文本。若记录没有纯文本，面板会显示提示 |
| 置顶 / 取消置顶 | `Ctrl + P` | 置顶条目受清理与保留策略保护 |
| 收藏 / 取消收藏 | `Ctrl + D` | 加入收藏并可通过顶部收藏按钮筛选 |
| 删除当前项 | `Ctrl + Delete` | 软删除并生成同步墓碑 |
| 切换设置页 | `Ctrl + ,` | 打开隐私、存储统计、加密备份与目录同步面板 |
| 关闭面板 | `Esc` | 从设置返回主面板，或隐藏主面板至系统托盘 |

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
| `crates/platform-api` | 平台 Trait 定义与确定性 `MockPlatform` |
| `crates/platform-windows` | Windows Win32 剪贴板隐私格式检测、前台进程识别与 `SendInput` 粘贴注入 |
| `apps/ecopaste-gpui` | Windows 纯 Rust + GPUI 原生桌面应用（含图标资源、托盘、热键、IME 与全套视图） |
| `installer/EcoPaste.iss` | Inno Setup 单文件安装程序打包脚本 |

## 开发与构建

### 环境要求

- Windows 10 / 11 (x64)
- Rust 稳定版工具链（已通过 `rust-toolchain.toml` 自动配置 `rustfmt` 与 `clippy`）
- MSVC 构建工具（Visual Studio Build Tools）

### 本地编译与测试

```powershell
# 运行格式检查、Clippy 零警告检查与核心单测
cargo fmt --all -- --check
cargo clippy --workspace --all-targets -- -D warnings
cargo test --workspace --exclude ecopaste-gpui

# 启动开发版
cargo run -p ecopaste-gpui

# 编译极致体积单文件 Release（产物位于 target\release\EcoPaste.exe）
cargo build -p ecopaste-gpui --release
```

### 自动发版

推送 `v*` 标签（例如 `git tag v2.0.0 && git push origin v2.0.0`）或在 Actions 页面手动运行 `Release` 工作流，即可自动编译并发布单文件便携版、Inno Setup 安装包与 `SHA256SUMS.txt`。

## 致谢与协议

- 图标与产品理念源自 [EcoPasteHub/EcoPaste](https://github.com/EcoPasteHub/EcoPaste)。
- 本项目基于 [Apache License 2.0](./LICENSE) 开源。
