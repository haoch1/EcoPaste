# EcoPaste Next

Clean-slate architectural rewrite of **EcoPaste** using **Route 1: UI-agnostic Rust Core Engine + Native Platform UI Shells (macOS SwiftUI/AppKit & Windows WinUI 3)**.

## Highlights

- **Zero WebView Overhead**: Pure Rust engine statically/dynamically linked directly into native **SwiftUI + AppKit (`NSPanel`)** on macOS and **WinUI 3 (`Mica`)** on Windows.
- **Two-Stage Async Pipeline**: Sub-10ms capture hot path with OS privacy/password-manager detection, self-write echo suppression, BLAKE3 deduplication, and background thumbnail + OCR enrichment.
- **SQLite WAL + CAS Storage**: Structured metadata in bundled SQLite (WAL) paired with a BLAKE3 two-level sharded Content-Addressable Store (`cas/aa/bb/<hash>`) with atomic writes and reference-based GC.
- **Instant Multilingual Search**: Custom Rust analyzer generates ASCII tokens + CJK unigrams/bigrams + sliding-window Hanyu Pinyin full spellings & initials into SQLite FTS5—no `LIKE` full-table scan fallback.
- **Local-first E2EE Sync & Backup**: ULID identifiers, Hybrid Logical Clocks (HLC) for deterministic LWW convergence, soft-delete tombstones, and **Argon2id + XChaCha20-Poly1305** encrypted `.ecopastebak` archives & folder/cloud sync.
- **Extensible Action Pipeline**: Built-in transforms including Format/Minify JSON, Clean Tracking URLs, Base64 Encode/Decode, Secret Redaction, Plain Text Extraction, and OCR copy.

## Repository Layout

- `crates/`: Modular Cargo Workspace (`core-model`, `core-search`, `core-storage`, `core-actions`, `core-sync`, `core-pipeline`, `core-engine`, `core-ffi`, `platform-api`, `platform-macos`, `platform-windows`, `platform-linux`).
- `apps/macos/`: Native macOS SwiftPM app (SwiftUI + AppKit non-activating `NSPanel` + Carbon `Option+V` global hotkey + UniFFI Swift bindings).
- `apps/windows/`: Native Windows `.NET 8` solution (`EcoPaste.Core` P/Invoke SDK + `EcoPaste.Core.Tests` cross-language xUnit suite + `EcoPaste.WinUI` WinUI 3 Fluent app).
- `docs/ARCHITECTURE.md`: Detailed architecture specification.

## Quick Verification

### Local (Linux / macOS)

```bash
bash scripts/verify-all.sh
```

### Build Native macOS `.app` Bundle (on macOS)

```bash
bash apps/macos/Scripts/build-macos.sh release
```

### Build Native Windows WinUI 3 App (on Windows)

```powershell
cargo build -p ecopaste-ffi --release --lib
dotnet test apps/windows/EcoPaste.Core.Tests/EcoPaste.Core.Tests.csproj
dotnet build apps/windows/EcoPaste.WinUI/EcoPaste.WinUI.csproj -c Release -p:Platform=x64 -p:RuntimeIdentifier=win-x64
```
