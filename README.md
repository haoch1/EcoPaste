<div align="center">
  <img src="cmd/ecopaste/Icon.png" width="80" height="80" alt="" />
  <h1>EcoPaste</h1>
  <p>Windows 原生剪贴板管理器，支持本地全文检索、分组收藏和快捷粘贴。</p>
  <p>
    <a href="https://github.com/haoch1/EcoPaste/actions/workflows/ci.yml?query=branch%3Amain"><img src="https://github.com/haoch1/EcoPaste/actions/workflows/ci.yml/badge.svg?branch=main" alt="Windows 构建与验证" /></a>
  </p>
  <p>
    <a href="https://github.com/haoch1/EcoPaste/releases">版本下载</a> ·
    <a href="#快捷键">快捷键</a> ·
    <a href="#数据与隐私">数据与隐私</a> ·
    <a href="#从源码构建">从源码构建</a>
  </p>
  <img src=".github/screenshots/panel.png" width="42%" alt="主面板中的分组、图片、链接、文件和颜色记录" />
  <img src=".github/screenshots/settings-clipboard.png" width="47%" alt="剪贴板设置中的采集优先级和历史保留策略" />
</div>

## 功能

- **采集**　支持纯文本、HTML、RTF、图片和文件列表。记录来源应用，合并重复内容。
- **检索**　支持中文短词、全文搜索和匹配高亮，可按类型、收藏或自定义分组筛选。
- **整理**　支持置顶、备注和分组。历史记录可按最近使用时间、创建时间或使用次数排序。
- **粘贴**　支持原格式与纯文本粘贴。预览随选中项更新，可直接打开链接、定位文件或另存图片。
- **隐私**　支持按应用排除采集、遮盖敏感内容和加密备份。历史记录保存在本机。

## 下载

[EcoPaste 2.0.0-dev](https://github.com/haoch1/EcoPaste/releases/tag/v2.0.0-dev) 适用于 Windows 10 和 Windows 11。下载对应架构的单文件程序，放入固定目录后直接运行，无需安装。

| 平台 | 下载 | 验证范围 |
| --- | --- | --- |
| Windows x64 | [EcoPaste-windows-x64.exe](https://github.com/haoch1/EcoPaste/releases/download/v2.0.0-dev/EcoPaste-windows-x64.exe) | 程序启动、剪贴板采集与窗口交互 |
| Windows ARM64 | [EcoPaste-windows-arm64.exe](https://github.com/haoch1/EcoPaste/releases/download/v2.0.0-dev/EcoPaste-windows-arm64.exe) | 交叉构建与可执行文件架构校验 |

当前为未签名的开发版。可使用 PowerShell 的 `Get-FileHash` 将文件的 SHA-256 与[校验清单](https://github.com/haoch1/EcoPaste/releases/download/v2.0.0-dev/SHA256SUMS.txt)进行比对。[全部版本](https://github.com/haoch1/EcoPaste/releases)提供各版说明及下载文件。

> [!IMPORTANT]
> 2.0 使用独立的数据目录，暂不支持自动迁移旧版数据库。升级前请保留原始数据，避免覆盖新库。

## 快捷键

全局快捷键可在「设置 → 通用」中修改。面板内按 <kbd>Ctrl</kbd> + <kbd>K</kbd> 查看快捷键列表。

| 快捷键 | 操作 |
| --- | --- |
| `Alt+C` / `Alt+X` | 打开剪贴板 / 打开设置 |
| `Ctrl+F` / `Ctrl+K` | 聚焦搜索框 / 查看快捷键 |
| `↑` / `↓` / `Page Up` / `Page Down` | 切换选中项 |
| `Space` / `Ctrl+Space` | 切换预览。搜索词非空时使用 `Ctrl+Space` |
| `Enter` / `Shift+Enter` | 原格式粘贴 / 纯文本粘贴 |
| `Ctrl+1` 至 `Ctrl+0` | 按顺序粘贴当前可见的前 10 条记录 |
| `Ctrl+C` | 搜索框为空时复制所选记录 |
| `Ctrl+D` / `Ctrl+T` | 收藏记录 / 置顶记录 |
| `Ctrl+P` | 固定窗口 |
| `Ctrl+M` / `Ctrl+N` | 编辑备注 / 新建分组 |
| `Ctrl+O` | 打开链接或定位文件 |
| `Ctrl+Delete` | 删除记录，已收藏或置顶的记录受保护 |
| `Esc` | 关闭弹层或预览、清空搜索、隐藏面板 |

<details>
<summary>采集与粘贴限制</summary>

- 连续复制时，剪贴板在读取前已被覆盖的内容无法补录。
- 富文本预览显示纯文本，原格式粘贴保留已采集的 HTML 或 RTF。
- 自动粘贴依赖目标窗口与系统权限。焦点变更或目标窗口关闭时，已写入剪贴板的内容仍可手动粘贴。

</details>

## 数据与隐私

数据目录为 `%LOCALAPPDATA%\EcoPaste\2.0\`，可从「设置 → 数据」打开。

| 路径 | 内容 |
| --- | --- |
| `ecopaste.db` | SQLite 历史记录、分组、备注、来源应用与全文索引 |
| `images\` | 剪贴板图片及缩略图 |
| `settings.json` | 偏好设置与快捷键 |
| `window.json` | 启用位置记忆后保存的窗口位置 |

- **文件引用**　复制文件仅保存路径和检索信息。原文件移动或删除后，历史记录无法恢复其内容。清理历史不会删除原文件。
- **保留策略**　默认不限制历史条数与保留时间。自动清理和手动清空均保留收藏及置顶项。单条文本和图片的默认上限分别为 4 MiB 和 100 MiB。底层读取另有 128 MiB 上限和图像像素限制。
- **敏感内容**　本地历史以明文保存。默认遮盖识别出的部分密钥，遮盖仅作用于显示。可将敏感内容处理方式设为「不记录」，或排除指定应用。同名可执行文件共用规则。
- **备份与恢复**　Windows 版使用 `.ecopastebak` 格式。设置密码后加密导出，密码留空则生成明文备份。导入合并缺失记录、分组和图片，保留当前设置及应用规则。备份不包含路径指向的文件原件。

## 从源码构建

Windows 构建环境需要 Go 1.27.4 或更高版本及 PowerShell 7.3 或更高版本。界面基于 [NSGo](https://github.com/nsgo-dev/nsgo) 与 Win32，全文检索采用 SQLite FTS5。

```powershell
$env:CGO_ENABLED = '0'
go mod verify
go vet ./...
go test ./...
./scripts/build.ps1
```

[构建脚本](scripts/build.ps1) 在 `dist/x64/` 和 `dist/arm64/` 生成可执行文件。[Windows 工作流](.github/workflows/ci.yml) 另行验证系统剪贴板、实际窗口渲染、重复启动和数据持久化。

发布时，在已通过验证的 `main` 最新提交上推送与程序版本一致的 `v` 前缀附注标签。工作流重新验证两种架构，生成包含两个可执行文件和 SHA-256 校验清单的 Release 草稿。核对说明与文件后发布。若草稿生成失败，可在该工作流选择 `main`，填写原附注标签 `release_tag` 重试。

## 许可与致谢

本项目采用 [Apache License 2.0](LICENSE)，移植自 [ayangweb/EcoPaste 的 NSGo 重构分支](https://github.com/ayangweb/EcoPaste/tree/7c32f6855022f6353c07a9915816aed42196a507)。上游代码、应用图标和第三方资源的署名见 [NOTICE](NOTICE)。
