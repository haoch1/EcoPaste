# EcoPaste 架构设计文档

EcoPaste 是面向 Windows 10 / 11 的本地优先原生剪贴板管理工具，基于纯 Rust 与 GPUI Kit 构建，提供单一图形化安装程序分发，安装后为单个原生可执行文件 `EcoPaste.exe`。

---

## 1. 核心设计目标

剪贴板管理工具是一类 **全天常驻后台、高频快捷键唤起、强依赖系统原生能力、承载高敏感数据** 的桌面工具。架构围绕四个核心目标展开：

1. **纯净原生分发**：Rust 与 GPUI 编译为单一原生 `EcoPaste.exe`，通过 Inno Setup 图形化安装版提供开机静默自启动与彻底卸载清理。
2. **GPU 加速与低资源占用**：GPUI 通过 DirectX 11 硬件加速渲染虚拟列表、来源应用图标与图片缩略图，零浏览器进程开销。
3. **两段式采集与防回环**：热路径同步完成隐私过滤、流式预览构建、去重和落盘；后台 Worker 异步生成缩略图并刷新索引；`SelfWriteGuard` 同时支持内容指纹与系统剪贴板序号抑制，杜绝自写回环。
4. **本地优先与安全边界**：全部数据留存本地 `%LOCALAPPDATA%\EcoPaste`，底层模型内置 ULID、混合逻辑时钟（HLC）与软删除墓碑，支持零知识端到端加密备份与目录同步。

---

## 2. 模块分层

| Crate | 职责与核心抽象 |
| :--- | :--- |
| `ecopaste-core-model` | 领域模型：`ClipboardItem`、`ClipboardItemSummary`、`BlobRef`、`SourceApp`、ULID、`HlcClock`、`EngineEvent` 与 `CoreError`。 |
| `ecopaste-core-search` | 多语言检索分析器：零额外拷贝流式生成 ASCII 词元、CJK 单双字、滑动窗口汉语全拼及首字母，构造安全转义的 SQLite FTS5 `MATCH` 查询。 |
| `ecopaste-core-storage` | `SqliteStore`（WAL 模式、缓存预编译语句、局部收藏索引、事务同步 FTS5、LWW 合并与保留策略）、`CasStore`（BLAKE3 两级分片、进程内无竞争原子写入、路径校验与 GC）及 `BackupService`（Argon2id + XChaCha20-Poly1305 加密归档）。 |
| `ecopaste-core-pipeline` | `CapturePipeline`：隐私拦截、`SelfWriteGuard`（指纹 + 序号双层回环抑制）、类型识别、流式预览截断、BLAKE3 去重提权、CAS 卸载及后台异步缩略图/OCR Worker。 |
| `ecopaste-core-actions` | `ClipboardAction` Trait 与 `ActionRegistry`：JSON 格式化/压缩、追踪链接清洗、敏感 Token/邮箱脱敏、Base64 编解码、纯文本与 OCR 提取。 |
| `ecopaste-core-sync` | 零知识 E2EE 增量同步 `SyncCoordinator`：按 HLC 游标同步加密信封与 CAS 对象，LWW 确定性收敛。 |
| `ecopaste-platform-api` | 平台端口 Trait（`ClipboardProvider`、`ActiveAppProvider`、`InputInjector`、`OcrProvider`）与确定性 `MockPlatform`。 |
| `ecopaste-platform-windows` | Windows 原生实现：`GetClipboardSequenceNumber`、剪贴板锁冲突重试、隐私剪贴板格式检测、前台进程查询、`SendInput` `Ctrl+V` 粘贴注入。 |
| `ecopaste-core-engine` | 应用门面 `ClipboardEngine`：统一编排服务、后台 Tokio 运行时、零分配变化检测循环、防误贴写回校验与广播事件总线。 |
| `ecopaste-gpui` | GPUI Kit 主面板，直接调用 `ClipboardEngine`，包含 Win32 托盘、`Alt+Q` 全局热键、开机静默自启动（`--silent`）、单实例、中文输入与浅蓝磨砂界面。 |

---

## 3. 采集与检索数据流

### 3.1 采集热路径与异步加工

```mermaid
flowchart TD
    A["Windows 剪贴板序号变化 (GetClipboardSequenceNumber)"] --> G{"SelfWriteGuard 序号检查"}
    G -- "命中自身写回序号" --> Drop0["直接跳过，避免重读"]
    G -- "外部新剪贴板" --> B{"隐私 / 大小阈值检查"}
    B -- "命中密码管理器 / 隐私格式 / 超限" --> Drop1["跳过并丢弃"]
    B -- "通过" --> C{"SelfWriteGuard 指纹检查"}
    C -- "命中自身写回指纹" --> Drop2["消费令牌并忽略"]
    C -- "通过" --> D{"BLAKE3 内容指纹去重"}
    D -- "已存在活跃记录" --> Bump["更新 updated_at 与 HLC"] --> EvUpd["广播 ItemUpdated"]
    D -- "新内容" --> Store["富文本/图片原子写入 CAS<br/>SQLite 单事务写入主表与 FTS5"] --> EvCap["广播 ItemCaptured"]
    EvCap -. "若为图片 (后台 Worker 异步执行)" .-> Enrich["生成 ≤320px PNG 缩略图写入 CAS<br/>调用 OcrProvider 并刷新 FTS5"] --> EvUpd2["广播 ItemUpdated"]
```

### 3.2 多语言零 `LIKE` 检索原理

写入主表的同一 SQLite 事务中，由 `core-search` 预计算三列词元写入 `clipboard_items_fts`：

- `content_tokens`：小写 ASCII 词元 + CJK 单字（Unigram）+ CJK 双字（Bigram）；
- `pinyin_tokens`：连续汉字串中从每个起始偏移生成的滑动窗口全拼与首字母前缀；
- `meta_tokens`：备注文本与应用来源分词。

用户输入安全转义为 FTS5 `MATCH` 前缀查询，单字中文、句中拼音与首字母均直接走倒排索引。

---

## 4. Windows 原生集成与安全边界

1. **安全写回与焦点无感还回粘贴**：用户按 `Enter`、`Shift+Enter` 或双击条目时，先校验并写入系统剪贴板；若条目无纯文本或内容缺失则立即在面板提示错误且不隐藏窗口、不触发 `Ctrl+V`。写回成功后隐藏浮窗，待焦点交还前一个前台窗口后注入 `Ctrl+V`。
2. **独立消息线程托管托盘、热键与自启动**：使用 `HWND_MESSAGE` 托管 `Shell_NotifyIconW` 托盘菜单与 `RegisterHotKey(Alt+Q)`，通过 `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` 托管 `--silent` 开机静默自启动。
3. **干净安装与彻底卸载**：Inno Setup 安装程序在升级或卸载前自动结束运行中的进程；卸载时强制删除启动项注册表键并清空 `%LOCALAPPDATA%\EcoPaste` 与安装目录，确保零残留。
4. **中文输入法（IME）**：搜索框基于 GPUI Kit 输入状态，完整支持 Windows 中文输入法组合与编辑。
5. **安全与加密**：隐私格式零落盘；CAS 严格校验 64 位小写十六进制哈希杜绝路径穿越；备份与同步均使用 `Argon2id` + `XChaCha20-Poly1305` 认证加密并在密钥 `Drop` 时执行 `zeroize`。
