#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
ROOT_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
VERSION="${VERSION:-v1.1.0}"
RELEASE_DIR="$ROOT_DIR/release"
BUILD_DIR="$ROOT_DIR/dist"
APP_NAME="LLM Hub.app"
APP_BUNDLE="$RELEASE_DIR/$APP_NAME"
DMG_STAGING="$BUILD_DIR/dmg-staging"
DMG_PATH="$RELEASE_DIR/LLM-Hub-${VERSION}-macos-arm64.dmg"

rm -rf "$RELEASE_DIR" "$BUILD_DIR"
mkdir -p "$RELEASE_DIR" "$BUILD_DIR"

echo "==> [1/6] Building llm-hubd (darwin/arm64, windows/amd64, linux/amd64)..."
(
  cd "$ROOT_DIR"
  CGO_ENABLED=0 GOOS=darwin  GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o "$BUILD_DIR/llm-hubd-darwin-arm64"  ./cmd/llm-hubd
  CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o "$BUILD_DIR/llm-hub-windows-amd64.exe" ./cmd/llm-hubd
  CGO_ENABLED=0 GOOS=linux   GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o "$BUILD_DIR/llm-hubd-linux-amd64"   ./cmd/llm-hubd
)

echo "==> [2/6] Generating AppIcon.icns..."
/usr/bin/swift "$SCRIPT_DIR/generate_icon.swift" "$BUILD_DIR/AppIcon.icns"

echo "==> [3/6] Compiling native macOS Swift app (arm64)..."
/usr/bin/swiftc \
  -O \
  -target arm64-apple-macos13.0 \
  -framework AppKit \
  -framework WebKit \
  "$SCRIPT_DIR/main.swift" \
  -o "$BUILD_DIR/LLM Hub"

echo "==> [4/6] Assembling & codesigning $APP_NAME..."
mkdir -p "$APP_BUNDLE/Contents/MacOS" "$APP_BUNDLE/Contents/Resources/bin"
cp "$BUILD_DIR/LLM Hub" "$APP_BUNDLE/Contents/MacOS/LLM Hub"
cp "$BUILD_DIR/llm-hubd-darwin-arm64" "$APP_BUNDLE/Contents/MacOS/llm-hubd"
chmod +x "$APP_BUNDLE/Contents/MacOS/LLM Hub" "$APP_BUNDLE/Contents/MacOS/llm-hubd"
ln -sf "../../MacOS/llm-hubd" "$APP_BUNDLE/Contents/Resources/bin/llm-hubd"
cp "$SCRIPT_DIR/Info.plist" "$APP_BUNDLE/Contents/Info.plist"
cp "$BUILD_DIR/AppIcon.icns" "$APP_BUNDLE/Contents/Resources/AppIcon.icns"

/usr/bin/codesign --force --deep --sign - "$APP_BUNDLE"
/usr/bin/codesign --verify --deep --strict "$APP_BUNDLE"

echo "==> [5/6] Packaging macOS DMG installer ($DMG_PATH)..."
mkdir -p "$DMG_STAGING"
cp -R "$APP_BUNDLE" "$DMG_STAGING/$APP_NAME"
ln -s /Applications "$DMG_STAGING/Applications"
cat > "$DMG_STAGING/首次打开说明.txt" <<'TXT'
LLM Hub 安装说明
================
1. 将「LLM Hub.app」拖拽到旁边的「Applications（应用程序）」文件夹中。
2. 由于本开源版本使用本地 Ad-hoc 签名（未购买 Apple 开发者公证），首次打开若提示无法验证开发者，请：
   - 右键点击「LLM Hub.app」→ 选择「打开」；或
   - 在终端执行：xattr -cr "/Applications/LLM Hub.app"
3. 关闭窗口时后台网关会继续运行，可点击顶部菜单栏「¥ Hub」随时唤出控制台或彻底退出。
TXT

hdiutil create \
  -volname "LLM Hub ${VERSION}" \
  -srcfolder "$DMG_STAGING" \
  -ov \
  -format UDZO \
  -imagekey zlib-level=9 \
  "$DMG_PATH"

hdiutil verify "$DMG_PATH"

echo "==> [6/6] Packaging Windows ZIP, cross-platform headless daemon tarballs & SHA256SUMS..."
mkdir -p "$BUILD_DIR/pkg-darwin" "$BUILD_DIR/pkg-linux" "$BUILD_DIR/pkg-windows"

cp "$BUILD_DIR/llm-hub-windows-amd64.exe" "$BUILD_DIR/pkg-windows/llm-hub.exe"
cp "$ROOT_DIR/README.md" "$ROOT_DIR/LICENSE" "$BUILD_DIR/pkg-windows/"
cat > "$BUILD_DIR/pkg-windows/Start-LLM-Hub.bat" <<'BAT'
@echo off
chcp 65001 >nul
title LLM Hub - Local Free LLM Gateway
echo ====================================================
echo   LLM Hub - Starting Local Free LLM Gateway...
echo   Press Ctrl+C to stop the gateway cleanly.
echo ====================================================
"%~dp0llm-hub.exe" --open
pause
BAT
cat > "$BUILD_DIR/pkg-windows/Start-LLM-Hub-Silent.vbs" <<'VBS'
Set WshShell = CreateObject("WScript.Shell")
strPath = CreateObject("Scripting.FileSystemObject").GetParentFolderName(WScript.ScriptFullName)
WshShell.Run """" & strPath & "\llm-hub.exe"" --open", 0, False
VBS
cat > "$BUILD_DIR/pkg-windows/README-Windows.txt" <<'TXT'
LLM Hub (Windows x64) 使用说明
==============================
1. 双击「Start-LLM-Hub.bat」即可启动本地网关并自动在浏览器打开马里奥街机控制台（默认 http://127.0.0.1:8790）。
2. 如希望无黑框后台常驻运行，可双击「Start-LLM-Hub-Silent.vbs」（需要退出时在任务管理器结束 llm-hub.exe）。
3. 系统会自动读取 Windows 系统代理（IE/Clash/v2rayN 等），数据保存在 %APPDATA%\LLMHub\state.json。
4. 首次运行如 Windows SmartScreen 弹出未签名提示，点「更多信息」→「仍要运行」即可。
TXT
(cd "$BUILD_DIR/pkg-windows" && zip -q -r "$RELEASE_DIR/LLM-Hub-${VERSION}-windows-amd64.zip" .)

cp "$BUILD_DIR/llm-hubd-darwin-arm64" "$BUILD_DIR/pkg-darwin/llm-hubd"
cp "$ROOT_DIR/README.md" "$ROOT_DIR/LICENSE" "$BUILD_DIR/pkg-darwin/"
chmod +x "$BUILD_DIR/pkg-darwin/llm-hubd"
tar -czf "$RELEASE_DIR/llm-hubd-${VERSION}-macos-arm64.tar.gz" -C "$BUILD_DIR/pkg-darwin" .

cp "$BUILD_DIR/llm-hubd-linux-amd64" "$BUILD_DIR/pkg-linux/llm-hubd"
cp "$ROOT_DIR/README.md" "$ROOT_DIR/LICENSE" "$BUILD_DIR/pkg-linux/"
chmod +x "$BUILD_DIR/pkg-linux/llm-hubd"
tar -czf "$RELEASE_DIR/llm-hubd-${VERSION}-linux-amd64.tar.gz" -C "$BUILD_DIR/pkg-linux" .

(
  cd "$RELEASE_DIR"
  shasum -a 256 \
    "LLM-Hub-${VERSION}-macos-arm64.dmg" \
    "LLM-Hub-${VERSION}-windows-amd64.zip" \
    "llm-hubd-${VERSION}-macos-arm64.tar.gz" \
    "llm-hubd-${VERSION}-linux-amd64.tar.gz" > SHA256SUMS.txt
)

rm -rf "$BUILD_DIR"
echo "✓ Release artifacts ready in $RELEASE_DIR:"
ls -lh "$RELEASE_DIR"
cat "$RELEASE_DIR/SHA256SUMS.txt"
