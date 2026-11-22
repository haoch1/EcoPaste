#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PROFILE="${1:-debug}"

cd "$ROOT_DIR"

if [[ "$PROFILE" == "release" ]]; then
  cargo build -p ecopaste-ffi --release --lib
  TARGET_DIR="$ROOT_DIR/target/release"
else
  cargo build -p ecopaste-ffi --lib
  TARGET_DIR="$ROOT_DIR/target/debug"
fi

if [[ -f "$TARGET_DIR/libecopaste_ffi.dylib" ]]; then
  LIB_PATH="$TARGET_DIR/libecopaste_ffi.dylib"
elif [[ -f "$TARGET_DIR/libecopaste_ffi.so" ]]; then
  LIB_PATH="$TARGET_DIR/libecopaste_ffi.so"
elif [[ -f "$TARGET_DIR/libecopaste_ffi.a" ]]; then
  LIB_PATH="$TARGET_DIR/libecopaste_ffi.a"
else
  echo "Error: compiled ecopaste_ffi library not found in $TARGET_DIR" >&2
  exit 1
fi

TMP_OUT="$ROOT_DIR/target/uniffi-swift"
rm -rf "$TMP_OUT"
mkdir -p "$TMP_OUT"

cargo run -p ecopaste-ffi --bin uniffi-bindgen -- generate \
  --library "$LIB_PATH" \
  --language swift \
  --out-dir "$TMP_OUT"

SWIFT_GEN_DIR="$ROOT_DIR/apps/macos/Sources/EcoPasteMacOS/Bridge/Generated"
C_HEADER_DIR="$ROOT_DIR/apps/macos/Sources/ecopaste_ffiFFI/include"
mkdir -p "$SWIFT_GEN_DIR" "$C_HEADER_DIR"

cp "$TMP_OUT/ecopaste_ffi.swift" "$SWIFT_GEN_DIR/ecopaste_ffi.swift"
cp "$TMP_OUT/ecopaste_ffiFFI.h" "$C_HEADER_DIR/ecopaste_ffiFFI.h"
cp "$TMP_OUT/ecopaste_ffiFFI.modulemap" "$C_HEADER_DIR/module.modulemap"

echo "Generated Swift UniFFI bindings from $LIB_PATH"
