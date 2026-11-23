<div align="center">

<img src="./assets/icons/logo.png" alt="EcoPaste" width="76" height="76" />

# EcoPaste

面向 Windows 10 / 11 的轻量级本地优先剪贴板管理工具，基于纯 Rust 与 GPUI 原生构建。

[![Release](https://img.shields.io/github/v/release/haoch1/EcoPaste?style=flat-square&color=1677ff)](https://github.com/haoch1/EcoPaste/releases/latest)
[![CI](https://img.shields.io/github/actions/workflow/status/haoch1/EcoPaste/ci.yml?branch=main&style=flat-square&label=CI)](https://github.com/haoch1/EcoPaste/actions/workflows/ci.yml)
[![License](https://img.shields.io/github/license/haoch1/EcoPaste?style=flat-square)](./LICENSE)

[下载安装版](https://github.com/haoch1/EcoPaste/releases/latest) · [架构设计](./docs/ARCHITECTURE.md) · [问题反馈](https://github.com/haoch1/EcoPaste/issues)

</div>

---

## 核心特性

- **原生轻量体验**：纯 Rust + GPUI（DirectX 11 硬件加速）编译为单一本地程序，无 Electron / WebView 进程开销，常驻后台低占用。
- **瞬时中文与拼音搜索**：基于 SQLite FTS5 倒排索引，支持中文单双字、汉语全拼、拼音首字母、来源应用与备注即时检索。
- **清晰卡片与内容识别**：自动区分文本、链接、色值（HEX + RGB 色块）、图片（自适应缩略图与分辨率/体积）和文件（路径与失效提示），展示来源应用原生图标与具体本地时间。
- **无感粘贴与安全防护**：选中即写回系统剪贴板并自动交还焦点粘贴；遇到无可用纯文本或失效对象时拦截误贴并明确提示，不破坏当前系统剪贴板。
- **隐私优先与本地落盘**：自动拦截 Windows 隐私剪贴板格式与常见密码管理器（1Password / Bitwarden / KeePassXC），基于 BLAKE3 指纹自动去重并避免自写回环。
- **开箱即用与干净卸载**：安装版默认支持开机自启动（`--silent` 静默驻留托盘），托盘菜单随时切换自启或打开数据目录；卸载时自动结束进程并彻底清理程序、启动项与本地数据。

---

## 安装与使用

前往 [Releases](https://github.com/haoch1/EcoPaste/releases/latest) 下载安装程序 `EcoPaste-<version>-windows-x64-setup.exe`（附 `SHA256SUMS.txt` 校验清单），按向导完成安装即可使用。

### 快捷键

| 操作 | 快捷键 |
| :--- | :--- |
| 全局唤起 / 隐藏面板 | `Alt+Q` |
| 聚焦搜索框 | `Ctrl+F` 或 `Ctrl+K` |
| 上下切换选中记录 | `↑` / `↓` |
| 粘贴选中项 | `Enter` 或双击卡片 |
| 纯文本粘贴 | `Shift+Enter` |
| 置顶 / 取消置顶 | `Ctrl+P` |
| 收藏 / 取消收藏 | `Ctrl+D` |
| 删除选中项 | `Ctrl+Delete` |
| 清空搜索 / 隐藏面板 | `Esc`（有搜索词时先清空，再按隐藏） |

### 系统托盘

- **左键单击**：唤起或隐藏主面板。
- **右键菜单**：打开/隐藏剪贴板、切换**开机自启动**、打开本地数据目录、退出程序。

---

## 本地数据与存储

所有剪贴板记录均保存在当前用户本地目录 `%LOCALAPPDATA%\EcoPaste`：

- `ecopaste.db`：SQLite WAL 数据库，保存历史记录、FTS5 多语言检索索引与应用配置。
- `cas/`：BLAKE3 内容寻址存储，自动去重保存图片、缩略图与富文本对象。
- 复制文件仅记录本地路径，不复制原文件；新采集单条载荷与文件默认上限为 `50 MB`，历史保留条数与天数不限。
- 通过 Windows「应用与功能」卸载 EcoPaste 时，会自动停止后台进程、移除开机自启动注册表项并彻底清空本地数据目录。

---

## 仓库结构

| 路径 | 职责 |
| :--- | :--- |
| `apps/ecopaste-gpui` | GPUI Kit 原生主面板、搜索与虚拟列表、Win32 托盘 / 热键 / 开机自启动 |
| `crates/core-engine` | `ClipboardEngine` 应用门面、异步剪贴板监听与事件广播 |
| `crates/core-model` | 领域模型、HLC 逻辑时钟、错误类型与设置定义 |
| `crates/core-pipeline` | 采集热路径、隐私过滤、自写回环抑制、去重与异步缩略图/OCR 加工 |
| `crates/core-storage` | SQLite WAL 存储、BLAKE3 CAS 对象库与加密归档备份 |
| `crates/core-search` | ASCII / CJK / 拼音全拼与首字母分词分析器 |
| `crates/core-actions` | 内容转换动作（JSON 格式化、链接清洗、敏感脱敏、Base64 等） |
| `crates/core-sync` | 基于 HLC + LWW 的零知识端到端目录同步引擎 |
| `crates/platform-api` / `platform-windows` | 跨平台端口抽象与 Windows 原生剪贴板 / 前台进程 / `SendInput` 实现 |
| `installer/` | Inno Setup 安装脚本与安装向导品牌图形资源 |

---

## 本地构建与验证

在 Windows 环境使用稳定版 Rust（MSVC 工具链）运行：

```powershell
cargo fmt --all -- --check
cargo clippy --workspace --all-targets -- -D warnings
cargo test --workspace --exclude ecopaste-gpui
cargo run -p ecopaste-gpui
```

推送 `v*` 标签将自动触发 GitHub Actions 构建 Windows 安装程序与 `SHA256SUMS.txt` 并发布 Release。

---

## 致谢与许可

- 图标与品牌灵感参考 [EcoPasteHub/EcoPaste](https://github.com/EcoPasteHub/EcoPaste)，详见 [图标许可](./assets/icons/ATTRIBUTION.md)。
- 桌面界面组件基于 [GPUI Kit](https://github.com/longbridge/gpui-kit)。
- 本项目采用 [Apache-2.0](./LICENSE) 开源许可协议。
