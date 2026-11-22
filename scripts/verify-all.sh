#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

echo "==> [1/4] Rust clippy & tests"
cargo clippy --workspace --all-targets -- -D warnings
cargo test --workspace

echo "==> [2/4] Build ecopaste-ffi & generate Swift UniFFI bindings"
bash "$ROOT_DIR/scripts/generate-swift-bindings.sh" debug

echo "==> [3/4] Run .NET 8 <-> Rust FFI cross-language integration tests"
if [[ -f "$ROOT_DIR/target/debug/libecopaste_ffi.so" ]]; then
  export ECOPASTE_FFI_LIB_PATH="$ROOT_DIR/target/debug/libecopaste_ffi.so"
elif [[ -f "$ROOT_DIR/target/debug/libecopaste_ffi.dylib" ]]; then
  export ECOPASTE_FFI_LIB_PATH="$ROOT_DIR/target/debug/libecopaste_ffi.dylib"
fi
dotnet test "$ROOT_DIR/apps/windows/EcoPaste.Core.Tests/EcoPaste.Core.Tests.csproj" --verbosity normal

echo "==> [4/4] All local checks passed!"
