# EcoPaste 架构设计文档

本文档阐述 **EcoPaste（全原生重构版）** 的技术架构、模块边界、数据与同步模型以及安全设计。

---

## 1. 核心设计目标

剪贴板管理工具是一类 **24 小时常驻后台、高频快捷键唤起、强依赖系统原生能力、承载高敏感个人数据** 的桌面基础设施软件。本次重构放弃 WebView 路线，围绕以下四个第一性原理展开设计：

1. **极低常驻内存（< 40 MB）与瞬时唤起（< 50 ms）**：不内置任何浏览器内核，macOS 端使用原生 `AppKit NSPanel + SwiftUI`，Windows 端使用原生 `WinUI 3 + Mica`。
2. **六边形内核解耦（Ports & Adapters）**：将 90% 的业务逻辑、持久化、检索、加密和同步沉淀在纯 Rust Workspace 中，彻底隔离操作系统实现与 UI 表现层。
3. **非阻塞异步流水线**：保证剪贴板采集热路径在 10ms 内完成，所有重型 I/O 或计算任务（缩略图编码、OCR 识别、历史裁剪）均下沉至后台异步队列。
4. **本地优先且同步就绪（Local-First & Sync-Ready）**：数据默认全部保存在本机，同时主键、时钟与删除语义从第一天就按分布式多端收敛模型设计。

---

## 2. 分层与模块边界

### 2.1 Rust 核心层（`crates/core-*`）

| Crate | 职责与核心抽象 |
| :--- | :--- |
| `ecopaste-core-model` | 纯领域模型：`ClipboardItem`、`ClipboardItemSummary`、`BlobRef`、`SourceApp`、`ClipboardGroup`、ULID 主键、混合逻辑时钟 `HlcClock` / `HlcTimestamp`、单向事件枚举 `EngineEvent`、统一错误 `CoreError`。 |
| `ecopaste-core-search` | 多语言检索分析器与 `SearchEngine` Trait：生成 ASCII 词元、CJK 单字与双字 Bigram、滑动窗口汉语全拼及首字母，并将用户输入安全转义为 FTS5 `MATCH` 表达式。 |
| `ecopaste-core-storage` | `SqliteStore`（WAL 模式、事务同步 FTS5、LWW 合并、软删除与保留策略）、`CasStore`（BLAKE3 两级目录分片、原子写入、路径穿越校验、引用 GC）以及 `BackupService`（Argon2id + XChaCha20-Poly1305 加密 `.ecopastebak` 归档）。 |
| `ecopaste-core-pipeline` | 两段式采集管线 `CapturePipeline`：隐私与密码管理器拦截、`SelfWriteGuard` 自写回环抑制、内容分类、BLAKE3 去重提权、CAS 卸载及后台异步缩略图/OCR Worker。 |
| `ecopaste-core-actions` | 可扩展 `ClipboardAction` Trait 与 `ActionRegistry`：内置 JSON 格式化/压缩、追踪 URL 清洗、敏感信息脱敏、Base64 编解码、纯文本清洗与 OCR 文本提取。 |
| `ecopaste-core-sync` | 零知识 E2EE 增量同步引擎 `SyncCoordinator`：通过 HLC 游标拉取增量变更、客户端加密封包与 CAS 对象、按 `HlcTimestamp` 做 LWW 确定性合并，提供 `DirectorySyncTransport` 与 `InMemorySyncTransport`。 |
| `ecopaste-core-engine` | 统一应用门面 `ClipboardEngine`：组装全部核心服务、后台 Tokio 运行时、零分配 `change_count` 剪贴板监听循环与 `broadcast` 事件总线。 |
| `ecopaste-ffi` | 双出口 FFI 边界：通过官方 `uniffi` proc-macro 自动生成惯用 Swift 绑定（供 macOS 静态链接）；通过 Panic-safe `extern "C"` JSON-RPC ABI + 事件轮询接口供 `.NET 8` / WinUI 3 P/Invoke 调用。 |

### 2.2 平台抽象层（`crates/platform-*`）

- `platform-api` 定义四个核心端口 Trait：`ClipboardProvider`、`ActiveAppProvider`、`InputInjector`、`OcrProvider`，并提供确定性 `MockPlatform` 供跨平台单元测试注入。
- `platform-macos`：基于 `objc2-app-kit` / `core-graphics` / `clipboard-rs` 实现 `NSPasteboard` 隐私类型检测、`changeCount` 监听、`NSWorkspace` 前台应用识别与 `CGEvent` `Cmd+V` 注入，所有工作线程 ObjC 调用均包裹在 `autoreleasepool` 中防止内存累积。
- `platform-windows`：基于现代 `windows-rs` + `clipboard-rs` 实现 `GetClipboardSequenceNumber`、`ExcludeClipboardContentFromMonitorProcessing` 等隐私格式检测、前台进程路径查询与 `SendInput` `Ctrl+V` 注入。
- `platform-linux`：基于 `clipboard-rs` 实现，在无显示服务器的无头 CI 环境下优雅降级。

---

## 3. 关键数据流设计

### 3.1 采集热路径与异步加工

```mermaid
flowchart TD
    A["系统剪贴板变化 (change_count 递增)"] --> B{"隐私 / 大小阈值检查"}
    B -- "命中密码管理器 / ConcealedType / 超限" --> Drop1["跳过并丢弃"]
    B -- "通过" --> C{"SelfWriteGuard 回环检查"}
    C -- "命中自身写回指纹" --> Drop2["消费令牌并忽略"]
    C -- "通过" --> D{"BLAKE3 内容指纹去重"}
    D -- "已存在活跃记录" --> Bump["更新 updated_at 与 HLC"] --> EvUpd["广播 ItemUpdated"]
    D -- "新内容" --> Store["富文本/图片写入 CAS (原子落盘)<br/>SQLite 单事务写入主表与 FTS5"] --> EvCap["广播 ItemCaptured"]
    EvCap -. "若为图片 (后台 Worker 异步执行)" .-> Enrich["生成 ≤320px PNG 缩略图写入 CAS<br/>调用 OcrProvider 提取文本并刷新 FTS5"] --> EvUpd2["广播 ItemUpdated"]
```

### 3.2 多语言零 `LIKE` 检索原理

传统方案在 SQLite FTS5 `trigram` 下遇到 1–2 个汉字时只能退化为 `LIKE '%kw%'` 全表扫描。本架构在写入主表的同一事务中，通过 `core-search` 预先生成三列倒排词元写入 `clipboard_items_fts`：

- `content_tokens`：小写 ASCII 词元 + CJK 单字（Unigram）+ CJK 双字（Bigram）；
- `pinyin_tokens`：连续汉字串中从每个起始位置生成的滑动窗口全拼与首字母前缀（例如 `跨平台剪贴板工具` 会在偏移 3 处生成 `jiantiebangongju` 与 `jtbgj`）；
- `meta_tokens`：用户备注与应用来源分词。

查询时用户输入被安全转义并构造为 FTS5 `MATCH` 前缀布尔查询，单字、双字、句中拼音与首字母均可直接命中倒排索引。

### 3.3 本地优先同步与冲突收敛

- **标识符**：全部使用时间有序的 ULID，跨设备创建零主键冲突。
- **因果与全序**：每次变更推进本地 `HlcClock`，同步拉取时调用 `clock.observe(remote_hlc)`，数据库按 `(hlc_physical_ms, hlc_logical, hlc_node_id)` 全序执行 LWW（Last-Write-Wins）覆盖。
- **墓碑机制**：删除操作写入 `deleted_at_ms` 与新 HLC 而不直接物理删行，确保删除状态可可靠传播到离线设备；关联二进制对象通过 `CasStore::gc` 按活跃引用集定期回收。

---

## 4. 安全与隐私设计

1. **密码管理器零落盘**：在进入存储管线前优先检查系统隐私剪贴板标记及受保护应用列表。
2. **CAS 路径穿越防护**：所有对象哈希均经严格 64 位小写十六进制校验，杜绝任意文件读写。
3. **认证加密与内存清零**：备份文件（`.ecopastebak`）与同步信封均使用 `Argon2id` + `XChaCha20-Poly1305` 认证加密，密钥缓冲区在 `Drop` 时调用 `zeroize` 清零。
4. **FFI 边界安全**：C ABI 所有导出函数均包裹 `std::panic::catch_unwind`，严禁 Rust panic 跨越 FFI 边界引发未定义行为。
