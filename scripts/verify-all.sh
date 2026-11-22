#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

echo "==> [1/3] Checking Rust formatting"
cargo fmt --all -- --check

echo "==> [2/3] Running clippy across workspace (zero warnings)"
cargo clippy --workspace --all-targets -- -D warnings

echo "==> [3/3] Running core workspace tests"
cargo test --workspace --exclude ecopaste-gpui

echo "==> All local checks passed!"
