# EcoPaste Next — Architecture Design

EcoPaste Next is a clean-slate architectural rewrite of EcoPaste using **Route 1: UI-agnostic Rust Core Engine + Native Platform UI Shells (macOS SwiftUI/AppKit & Windows WinUI 3)**.

## Design Principles

1. **Ultra-low resident memory (< 40 MB) & instant panel summon (< 50 ms)**: Zero embedded browser/WebView runtime. Both desktop shells use native OS frameworks (`AppKit`/`SwiftUI` on macOS, `WinUI 3`/`Mica` on Windows).
2. **Hexagonal Core (Ports & Adapters)**: 90% of logic lives in pure Rust workspace crates (`core-*`), isolated from OS details (`platform-*`) and UI shells (`apps/*`).
3. **Two-stage Capture Pipeline**:
   - **Hot path (< 10 ms)**: OS change-count gating → privacy/password-manager filtering → self-write echo suppression → content classification → BLAKE3 deduplication → CAS offload → SQLite WAL commit → broadcast `EngineEvent`.
   - **Background enrichment worker**: Image thumbnail generation (≤ 320px PNG) + native OCR extraction hook + FTS5 index refresh + retention policy pruning.
4. **Content-Addressable Storage (CAS) + SQLite WAL**:
   - SQLite stores metadata, text, HLC timestamps, tombstones, and FTS5 inverted index in a single transactional file.
   - Binary/rich payloads (images, thumbnails, HTML, RTF) live in a BLAKE3 two-level sharded CAS directory (`cas/aa/bb/<hash>`), giving automatic deduplication, atomic writes, path-traversal protection, and reference-based GC.
5. **Multilingual Search without `LIKE` fallback**:
   - Rust analyzer emits ASCII terms + CJK unigrams & bigrams + sliding-window Hanyu Pinyin full spellings & initials into SQLite FTS5 `unicode61`.
   - Single-character Chinese (`剪`), two-character Chinese (`剪贴`), mid-sentence Pinyin (`jiantieban`), initials (`jtb`), and English prefixes (`rust`) all resolve via FTS5 inverted index.
6. **Local-first E2EE Sync & Backup**:
   - Records use **ULID** identifiers, **Hybrid Logical Clocks (HLC)** for deterministic LWW convergence, and **soft-delete tombstones**.
   - Encrypted `.ecopastebak` backups and directory/cloud sync envelopes use **Argon2id + XChaCha20-Poly1305** with automatic key zeroization on `Drop`.
7. **Composable Action / Transform Pipeline**:
   - `ClipboardAction` trait powers context-aware transforms (`format_json`, `minify_json`, `clean_url`, `base64_decode`, `base64_encode`, `redact_secrets`, `plain_text`, `extract_ocr_text`).

## Dual-Export FFI Boundary (`crates/core-ffi`)

- **macOS (Swift)**: Official `uniffi` proc-macro scaffolding generates idiomatic Swift types, error enums, and push callback interface (`FfiEventListener`), statically linked via Swift Package Manager (`libecopaste_ffi.a`).
- **Windows (C# / WinUI 3)**: Panic-safe C ABI (`ecopaste_engine_new`, `ecopaste_engine_invoke`, `ecopaste_engine_poll_event`) wrapped by strongly typed `.NET 8` SDK (`EcoPaste.Core`) and verified by cross-language xUnit integration tests on Linux and Windows.

## Workspace Layout

```text
ecopaste-next/
├── crates/
│   ├── core-model/         # Domain types, ULID, HLC, Settings, EngineEvent
│   ├── core-search/        # CJK unigram/bigram + sliding-window Pinyin FTS5 analyzer
│   ├── core-storage/       # SQLite WAL + BLAKE3 CAS + Argon2id/XChaCha20Poly1305 Backup
│   ├── core-actions/       # Pluggable ClipboardAction / Transform registry
│   ├── core-sync/          # HLC LWW + E2EE incremental sync engine & transports
│   ├── core-pipeline/      # Privacy filter, self-write guard, async thumbnail/OCR worker
│   ├── core-engine/        # Application facade (ClipboardEngine)
│   ├── core-ffi/           # Dual-export UniFFI (Swift) + C ABI (.NET) + uniffi-bindgen
│   ├── platform-api/       # Cross-platform OS traits + MockPlatform
│   ├── platform-macos/     # AppKit NSPasteboard/NSWorkspace + CGEvent Cmd+V
│   ├── platform-windows/   # windows-rs Win32 privacy formats/foreground process + SendInput
│   └── platform-linux/     # Linux clipboard-rs provider with headless fallback
└── apps/
    ├── macos/              # SwiftPM + SwiftUI + AppKit non-activating NSPanel
    └── windows/            # .NET 8 EcoPaste.Core + xUnit FFI tests + WinUI 3 Mica app
```
