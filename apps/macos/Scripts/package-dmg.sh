#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
VERSION="${1:-2.0.0-alpha.1}"
ARCH="$(uname -m)"

bash "$ROOT_DIR/apps/macos/Scripts/build-macos.sh" release

APP_DIR="$ROOT_DIR/apps/macos/build/EcoPaste.app"
OUT_DIR="$ROOT_DIR/apps/macos/build/dist"
STAGE_DIR="$ROOT_DIR/apps/macos/build/dmg-stage"
DMG_NAME="EcoPaste-${VERSION}-macos-${ARCH}.dmg"
DMG_PATH="$OUT_DIR/$DMG_NAME"

# Ad-hoc code sign so Apple Silicon macOS launches the native binary cleanly.
echo "==> Applying ad-hoc signature to EcoPaste.app"
codesign --force --deep --sign - "$APP_DIR"

rm -rf "$STAGE_DIR" "$OUT_DIR"
mkdir -p "$STAGE_DIR" "$OUT_DIR"

cp -R "$APP_DIR" "$STAGE_DIR/EcoPaste.app"
ln -s /Applications "$STAGE_DIR/Applications"

echo "==> Creating macOS DMG image: $DMG_NAME"
hdiutil create \
  -volname "EcoPaste ${VERSION}" \
  -srcfolder "$STAGE_DIR" \
  -ov \
  -format UDZO \
  "$DMG_PATH"

rm -rf "$STAGE_DIR"
ls -lh "$DMG_PATH"
echo "Packaged macOS installer DMG at: $DMG_PATH"
