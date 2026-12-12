<div align="center">
  <img src="cmd/ecopaste/Icon.png" width="72" alt="EcoPaste" />

# EcoPaste for Windows

在当前应用旁检索、预览和粘贴复制过的内容。

[Windows 构建](https://github.com/haoch1/EcoPaste/actions/workflows/ci.yml?query=branch%3Amain) · [上游 2.0 源码](https://github.com/ayangweb/EcoPaste/tree/7c32f6855022f6353c07a9915816aed42196a507) · [许可证](LICENSE)
</div>

<p align="center">
  <img src=".github/screenshots/panel.png" width="42%" alt="Windows 主面板，按分组查看图文和文件" />
  <img src=".github/screenshots/settings-clipboard.png" width="47%" alt="剪贴板设置，调整格式优先级和保留策略" />
</p>

## 开始使用

当前为 **2.0 Windows 开发版**。在 [GitHub Actions](https://github.com/haoch1/EcoPaste/actions/workflows/ci.yml?query=branch%3Amain) 中打开最近一次成功的 `main` 构建，在 Artifacts 下载对应架构的压缩包。Intel 或 AMD 电脑选 `EcoPaste-windows-x64`，Windows on Arm 选 `EcoPaste-windows-arm64`。解压后运行 `EcoPaste.exe`。程序未签名。

1. 像平常一样复制几段文字、图片或本地文件。
2. 在目标应用中按 **Alt+C**。输入关键词，或在顶部切换全部、收藏和自建分组。漏斗按钮可以在当前范围内继续按类型筛选。
3. 用方向键选择记录，按 **Enter** 或双击粘贴。右键可以复制、加备注、置顶、移动到分组或删除。
4. 按 **Alt+X** 打开设置。可以更改快捷键、显示密度、采集优先级、来源应用规则及历史保留策略。

连续复制时，读取和保存分开执行。若 EcoPaste 还没读到内容，剪贴板就被再次覆盖，中间内容仍可能无法记录。

如果目标窗口已经关闭、焦点变化或 Windows 拒绝模拟粘贴，请在目标窗口手动粘贴。托盘菜单可以暂停采集、读取当前剪贴板或退出。再次运行打包程序会唤回已有窗口。

## 常用操作

| 快捷键 | 功能 |
| --- | --- |
| Alt+C / Alt+X | 唤起剪贴板 / 打开设置 |
| Ctrl+F / Ctrl+K | 聚焦搜索 / 查看快捷键 |
| ↑、↓、Page Up、Page Down | 移动选中项 |
| 空格 / Ctrl+空格 | 切换预览。输入搜索词后，普通空格用于分词 |
| Enter / Shift+Enter | 原格式粘贴 / 纯文本粘贴 |
| Ctrl+1 至 Ctrl+0 | 按当前可见顺序粘贴第 1 至第 10 条 |
| Ctrl+C / Ctrl+O | 搜索框为空时复制记录 / 打开链接或定位文件 |
| Ctrl+D / Ctrl+T | 收藏记录 / 置顶记录 |
| Ctrl+P | 固定窗口 |
| Ctrl+M / Ctrl+N | 编辑备注 / 新建分组 |
| Ctrl+Delete | 删除记录。请先取消收藏或置顶 |
| Esc | 依次关闭弹层或预览、清空搜索、隐藏面板 |

## 数据与隐私

数据保存在当前用户的 `%LOCALAPPDATA%\EcoPaste\2.0\`。可在「设置 → 数据」打开目录。升级时先退出再替换程序。**旧版数据库不会自动迁移，请保留旧数据，勿用旧数据库覆盖新目录。**

- `ecopaste.db` 保存历史、分组、来源、备注和检索索引。SQLite 在运行时可能创建 WAL 和共享内存文件。
- `images\` 保存剪贴板图片和缩略图。复制文件时只记录本地路径和检索信息。原文件被移动或删除后，历史无法还原其内容。删除历史不会删除原文件。
- `settings.json` 保存偏好设置。选择记住窗口位置后，位置另存于 `window.json`。
- 默认按文件、图片、HTML、RTF、纯文本的优先级采集。文本默认上限 4 MiB，图片默认上限 100 MiB。单次读取另有 128 MiB 上限和图片像素限制。历史默认不限条数和时长，可在「设置 → 剪贴板」调整。清除历史和定期清理都会保留收藏与置顶项。
- 本地历史未加密。默认遮盖检测到的部分密钥，遮盖仅改变显示。需要减少留存时，请把「敏感内容处理」设为「不记录」，并按需限制来源应用。同名 EXE 共用一条规则。识别可能遗漏，请勿依赖它拦截所有敏感内容。
- 「设置 → 数据」可导出 Windows 版 `.ecopastebak`。设置密码可加密备份，留空则生成明文备份。导入只合并缺少的记录、分组和图片，保留当前设置与来源规则。备份不含文件原件。请妥善保管备份和密码。

## 实现与验证

以 [ayangweb/EcoPaste 的 NSGo 重写分支](https://github.com/ayangweb/EcoPaste/commit/7c32f6855022f6353c07a9915816aed42196a507) 为移植基准。Windows 客户端用 Go、NSGo、Win32 和 SQLite FTS5，使用系统窗口、菜单、托盘与剪贴板事件。材质和阴影由 Windows 版本与桌面设置决定。富文本在预览中显示文字，粘贴时保留已采集的格式。备份格式限定本 Windows 版使用。

| 目录 | 职责 |
| --- | --- |
| `cmd/ecopaste` | 程序入口与图标 |
| `internal/app`、`internal/presentation` | 窗口、交互、预览与显示模型 |
| `internal/native` | 剪贴板、窗口区域、焦点、文件定位和登录启动 |
| `internal/clipboard`、`internal/capture`、`internal/sourceapp` | 内容解析、采集顺序、图片管理和应用策略 |
| `internal/database`、`internal/backup` | 搜索、去重、清理与备份合并 |
| `internal/settings`、`internal/i18n` | 偏好与中英文界面 |

[Windows 工作流](.github/workflows/ci.yml) 使用 GitHub 托管的 Windows runner，执行格式及依赖检查、静态分析、测试和[打包脚本](scripts/build.ps1)。窗口截图使用临时数据库和样例内容，保存在 `EcoPaste-panel` 制品中。x64 成品会实际启动并验证重启，ARM64 仅交叉构建和检查 PE 信息。

基于 Apache-2.0 发布。上游及第三方署名见 [NOTICE](NOTICE)。
