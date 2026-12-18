#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
ROOT_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
BUILD_DIR="$ROOT_DIR/dist"
APP_NAME="LLM Hub.app"
APP_BUNDLE="$BUILD_DIR/$APP_NAME"
INSTALL_PATH="/Applications/$APP_NAME"

mkdir -p "$BUILD_DIR"

echo "==> [1/5] Building lightweight Go daemon (llm-hubd)..."
(
  cd "$ROOT_DIR"
  CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$BUILD_DIR/llm-hubd" ./cmd/llm-hubd
)
ls -lh "$BUILD_DIR/llm-hubd"

echo "==> [2/5] Generating high-resolution AppIcon.icns..."
/usr/bin/swift "$SCRIPT_DIR/generate_icon.swift" "$BUILD_DIR/AppIcon.icns"

echo "==> [3/5] Compiling native macOS Swift app..."
/usr/bin/swiftc \
  -O \
  -framework AppKit \
  -framework WebKit \
  "$SCRIPT_DIR/main.swift" \
  -o "$BUILD_DIR/LLM Hub"

echo "==> [4/5] Assembling $APP_NAME bundle..."
rm -rf "$APP_BUNDLE"
mkdir -p "$APP_BUNDLE/Contents/MacOS" "$APP_BUNDLE/Contents/Resources/bin"

cp "$BUILD_DIR/LLM Hub" "$APP_BUNDLE/Contents/MacOS/LLM Hub"
cp "$BUILD_DIR/llm-hubd" "$APP_BUNDLE/Contents/MacOS/llm-hubd"
chmod +x "$APP_BUNDLE/Contents/MacOS/LLM Hub" "$APP_BUNDLE/Contents/MacOS/llm-hubd"
ln -sf "../../MacOS/llm-hubd" "$APP_BUNDLE/Contents/Resources/bin/llm-hubd"

cp "$SCRIPT_DIR/Info.plist" "$APP_BUNDLE/Contents/Info.plist"
cp "$BUILD_DIR/AppIcon.icns" "$APP_BUNDLE/Contents/Resources/AppIcon.icns"

echo "==> [5/5] Codesigning & installing to $INSTALL_PATH..."
/usr/bin/codesign --force --deep --sign - "$APP_BUNDLE"

rm -rf "$INSTALL_PATH"
cp -R "$APP_BUNDLE" "$INSTALL_PATH"
/usr/bin/codesign --verify --deep --strict "$INSTALL_PATH"

echo "✓ Installed cleanly to: $INSTALL_PATH"
du -sh "$INSTALL_PATH"
