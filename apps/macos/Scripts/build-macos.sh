#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
PROFILE="${1:-release}"

cd "$ROOT_DIR"

echo "==> [1/4] Building Rust ecopaste-ffi staticlib ($PROFILE)"
if [[ "$PROFILE" == "release" ]]; then
  cargo build -p ecopaste-ffi --release --lib
  LIB_DIR="$ROOT_DIR/target/release"
  SWIFT_CONFIG="release"
else
  cargo build -p ecopaste-ffi --lib
  LIB_DIR="$ROOT_DIR/target/debug"
  SWIFT_CONFIG="debug"
fi

echo "==> [2/4] Generating Swift UniFFI bindings"
bash "$ROOT_DIR/scripts/generate-swift-bindings.sh" "$PROFILE"

# Isolate the static archive so macOS ld links libecopaste_ffi.a statically
# instead of dynamically binding to libecopaste_ffi.dylib.
STATIC_LIB_DIR="$ROOT_DIR/target/macos-staticlib-$PROFILE"
rm -rf "$STATIC_LIB_DIR"
mkdir -p "$STATIC_LIB_DIR"
cp "$LIB_DIR/libecopaste_ffi.a" "$STATIC_LIB_DIR/libecopaste_ffi.a"

echo "==> [3/4] Building native macOS SwiftUI/AppKit binary ($SWIFT_CONFIG)"
cd "$ROOT_DIR/apps/macos"
ECOPASTE_RUST_LIB_DIR="$STATIC_LIB_DIR" swift build -c "$SWIFT_CONFIG"

BIN_PATH="$(ECOPASTE_RUST_LIB_DIR="$STATIC_LIB_DIR" swift build -c "$SWIFT_CONFIG" --show-bin-path)/EcoPasteMacOS"

echo "==> Verifying static linkage (no external libecopaste_ffi.dylib dependency)"
otool -L "$BIN_PATH"
if otool -L "$BIN_PATH" | grep -q "ecopaste_ffi"; then
  echo "Error: EcoPasteMacOS unexpectedly linked against dynamic libecopaste_ffi.dylib!" >&2
  exit 1
fi

echo "==> [4/4] Assembling EcoPaste.app bundle"
APP_DIR="$ROOT_DIR/apps/macos/build/EcoPaste.app"
rm -rf "$APP_DIR"
mkdir -p "$APP_DIR/Contents/MacOS" "$APP_DIR/Contents/Resources"
cp "$BIN_PATH" "$APP_DIR/Contents/MacOS/EcoPasteMacOS"
cp "$ROOT_DIR/apps/macos/Resources/Info.plist" "$APP_DIR/Contents/Info.plist"

ls -lh "$APP_DIR/Contents/MacOS/EcoPasteMacOS"
echo "Built standalone macOS native bundle at: $APP_DIR"
