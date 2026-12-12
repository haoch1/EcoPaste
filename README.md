<div align="center">
  <img src="cmd/ecopaste/Icon.png" alt="EcoPaste" width="72" />

# EcoPaste

Windows 原生剪贴板管理工具 · Go + NSGo · 本地存储

[构建与验证](https://github.com/haoch1/EcoPaste/actions/workflows/ci.yml) · [上游项目](https://github.com/ayangweb/EcoPaste) · [许可证](LICENSE)
</div>

## 开始使用

当前是 **2.0 Windows 开发版**。从 [GitHub Actions](https://github.com/haoch1/EcoPaste/actions/workflows/ci.yml) 最近一次成功的构建中下载适合电脑的制品。Intel 和 AMD 电脑选 `EcoPaste-windows-x64`，Windows on Arm 电脑选 `EcoPaste-windows-arm64`。解压到一个有写入权限的独立文件夹，运行 `EcoPaste.exe`。

旧版 Release 仍保留，和这一版的数据库结构不同。**请勿覆盖旧目录或把旧数据库改名后直接使用。** 本版不会自动迁移旧数据。

复制内容后，按 **Alt+Q** 唤起面板。输入关键词，选中记录后按回车粘贴。点击托盘图标也可以打开面板，右键可打开数据目录、查看关于信息或退出。

## 面板

- 左侧切换历史和收藏，右侧按文本、图片或文件筛选。再次点击当前类别取消筛选。
- 鼠标移到记录上可复制、收藏、置顶或删除。固定窗口后，切换应用时面板保持可见。
- 支持纯文本、带纯文本表示的 HTML 和 RTF、PNG、常见 DIB 位图以及本地文件列表。文本可识别链接、邮箱、路径和颜色。
- 相同内容重复复制时更新原记录，保留收藏与置顶状态。搜索使用 SQLite FTS5，一两个字也能查找。

| 操作 | 快捷键 |
| --- | --- |
| 显示或隐藏 | Alt+Q |
| 聚焦搜索框 | Ctrl+F 或 Ctrl+K |
| 切换记录 | 方向键上下、Page Up、Page Down |
| 粘贴 | Enter 或双击 |
| 粘贴为纯文本 | Shift+Enter |
| 收藏或取消收藏 | Ctrl+D |
| 置顶或取消置顶 | Ctrl+P |
| 删除选中记录 | Ctrl+Delete |
| 清空搜索词，再按隐藏 | Esc |

如果目标窗口已关闭、焦点变化或权限不允许自动粘贴，请在目标应用中手动粘贴。Windows 11 22H2 及以上使用系统支持的 Acrylic 材质，系统不支持时采用浅色背景。

## 存储与隐私

程序目录下的 `ecopaste.db` 保存记录、检索索引和来源应用图标，`images/` 保存截图原图与缩略图。SQLite 运行时可能生成 `-wal` 和 `-shm` 文件。复制文件时仅记录路径，删除记录不会删除用户原文件。备份前请从托盘退出，再一起复制数据库和图片目录。

历史条数、保存天数、图片总量默认不限。单个文件或剪贴板内容上限为 50 MiB，另有限制异常图片尺寸的保护。请留意剩余磁盘空间。

程序会跳过带排除标记的剪贴板内容、部分密码管理器和可识别的密钥。识别规则无法覆盖全部敏感内容，数据库与图片以未加密形式保存在本机。请妥善保护程序目录。

## 开发与验证

- `cmd/ecopaste` 启动入口与嵌入式图标
- `internal/app` NSGo 面板、事件和后台任务
- `internal/native` Windows 剪贴板通知、格式转换、来源图标和焦点交还
- `internal/clipboard` 采集策略、去重与图片管理
- `internal/database` SQLite 存储与检索

在 Windows 构建环境使用 Go 1.27.5 和 PowerShell 7.3 或更新版本。构建命令和验证步骤见 [CI 工作流](.github/workflows/ci.yml) 和 [打包脚本](scripts/build.ps1)。流水线产出两种架构的单文件程序，不会自动创建 Release。

本项目基于 [EcoPaste 2.0 的 NSGo 重构分支](https://github.com/ayangweb/EcoPaste/tree/7c32f6855022f6353c07a9915816aed42196a507) 移植。Windows 界面和平台适配独立实现，使用 Direct2D、DirectWrite 和 Win32，无需 WebView2。采用 Apache-2.0 许可证，第三方归属见 [NOTICE](NOTICE)。
