# EcoPaste 架构设计文档

本文档阐述 **EcoPaste（Windows 纯 Rust + GPUI 全原生单文件版）** 的技术架构、模块边界、数据与同步模型以及体积与安全设计。

---

## 1. 核心设计目标

剪贴板管理工具是一类 **全天常驻后台、高频快捷键唤起、强依赖系统原生能力、承载高敏感数据** 的桌面工具。架构围绕四个核心目标展开：

1. **极致单文件体积与零运行时依赖**：抛弃 WebView2 / Electron 与 .NET / WinUI 运行时，基于纯 Rust + GPUI 编译为单一 `EcoPaste.exe`，安装目录零外部 DLL 与子文件夹，纯净 Windows 10/11 双击即开。
2. **GPU 加速与低资源占用**：GPUI 通过 DirectX 11 硬件加速渲染高密度虚拟列表与图片缩略图，零浏览器进程开销。
3. **非阻塞两段式采集管线**：同步热路径在 10ms 内完成隐私过滤、去重与落盘；缩略图生成与 OCR 索引全部交由后台 Worker 异步完成。
4. **本地优先且同步就绪**：默认全部数据留存本地，底层数据模型内置 ULID、混合逻辑时钟（HLC）与软删除墓碑，天然支持零知识端到端加密同步。

---

## 2. 模块分层

| Crate | 职责与核心抽象 |
| :--- | :--- |
| `ecopaste-core-model` | 领域模型：`ClipboardItem`、`ClipboardItemSummary`、`BlobRef`、`SourceApp`、ULID、混合逻辑时钟 `HlcClock`、`EngineEvent` 与 `CoreError`。 |
| `ecopaste-core-search` | 多语言检索分析器：生成 ASCII 词元、CJK 单双字、滑动窗口汉语全拼及首字母，构造安全转义的 SQLite FTS5 `MATCH` 查询。 |
| `ecopaste-core-storage` | `SqliteStore`（WAL 模式、事务同步 FTS5、LWW 合并、软删除与保留策略）、`CasStore`（BLAKE3 两级分片、原子写入、路径校验、GC）及 `BackupService`（Argon2id + XChaCha20-Poly1305 加密归档）。 |
| `ecopaste-core-pipeline` | `CapturePipeline`：隐私拦截、`SelfWriteGuard` 自写回环抑制、类型识别、BLAKE3 去重提权、CAS 卸载及后台异步缩略图/OCR Worker。 |
| `ecopaste-core-actions` | `ClipboardAction` Trait 与 `ActionRegistry`：JSON 格式化/压缩、追踪链接清洗、敏感 Token/邮箱脱敏、Base64 编解码、纯文本与 OCR 提取。 |
| `ecopaste-core-sync` | 零知识 E2EE 增量同步 `SyncCoordinator`：按 HLC 游标同步加密信封与 CAS 对象，LWW 确定性收敛。 |
| `ecopaste-platform-api` | 平台端口 Trait（`ClipboardProvider`、`ActiveAppProvider`、`InputInjector`、`OcrProvider`）与确定性 `MockPlatform`。 |
| `ecopaste-platform-windows` | Windows 原生实现：`GetClipboardSequenceNumber`、隐私剪贴板格式检测、前台进程查询、`SendInput` `Ctrl+V` 粘贴注入。 |
| `ecopaste-core-engine` | 应用门面 `ClipboardEngine`：统一编排服务、后台 Tokio 运行时、零分配变化检测循环与广播事件总线。 |
| `ecopaste-gpui` | Windows 原生 GPUI 桌面应用：零 FFI 直调 `Arc<ClipboardEngine>`，内置原版 ICO/PNG 图标资源、系统托盘、`Alt+V` 热键、单实例保护、原生中文 IME 输入组件、深浅主题与全套界面视图。 |

---

## 3. 采集与检索数据流

### 3.1 采集热路径与异步加工

```mermaid
flowchart TD
    A["Windows 剪贴板序号变化 (GetClipboardSequenceNumber)"] --> B{"隐私 / 大小阈值检查"}
    B -- "命中密码管理器 / 隐私格式 / 超限" --> Drop1["跳过并丢弃"]
    B -- "通过" --> C{"SelfWriteGuard 回环检查"}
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

1. **焦点无感还回粘贴**：用户按 `Enter` 或双击条目时，先调用 Win32 `ShowWindow(hwnd, SW_HIDE)` 隐藏浮窗，待系统将键盘焦点交还前一个前台窗口后，再写入系统剪贴板并注入 `Ctrl+V`。
2. **独立消息线程托管托盘与热键**：使用独立 `HWND_MESSAGE` 隐藏窗口线程托管 `Shell_NotifyIconW` 托盘菜单与 `RegisterHotKey(Alt+V)`，避免与 GPUI 主线程消息泵耦合。
3. **中文输入法（IME）原生支持**：`TextInput` 完整实现 GPUI `EntityInputHandler`（UTF-16 选区与 `marked_text_range` 组合态），使微软拼音、搜狗等中文输入法候选框精准定位上屏。
4. **安全与加密**：隐私格式零落盘；CAS 严格校验 64 位小写十六进制哈希杜绝路径穿越；备份与同步均使用 `Argon2id` + `XChaCha20-Poly1305` 认证加密并在密钥 `Drop` 时执行 `zeroize`。
