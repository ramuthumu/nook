#!/bin/sh
set -eu

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
APP_DIR="$ROOT/dist/Nook.app"

case "$#:${1:-}" in
    0:|1:--cli-only) ;;
    *) echo "Usage: $0 [--cli-only]" >&2; exit 2 ;;
esac

cd "$ROOT"
go build -o "$ROOT/bin/nook" ./cmd/nook
if [ "${1:-}" = "--cli-only" ]; then
    echo "Built $ROOT/bin/nook"
    exit 0
fi

cd "$ROOT/macos/NookApp"
swift build -c release

rm -rf "$APP_DIR"
mkdir -p "$APP_DIR/Contents/MacOS" "$APP_DIR/Contents/Resources"
cp "$ROOT/macos/NookApp/.build/release/NookApp" "$APP_DIR/Contents/MacOS/NookApp"

cp "$ROOT/bin/nook" "$APP_DIR/Contents/MacOS/nook"
cp "$ROOT/Dockerfile" "$ROOT/.dockerignore" "$ROOT/entrypoint.sh" "$APP_DIR/Contents/Resources/"
cp -R "$ROOT/vm" "$APP_DIR/Contents/Resources/vm"

ICON_PLIST=""
if [ -f "$ROOT/assets/logo.png" ] && command -v sips >/dev/null 2>&1 && command -v iconutil >/dev/null 2>&1; then
    ICONSET_DIR="$(mktemp -d "${TMPDIR:-/tmp}/nook-iconset.XXXXXX")/AppIcon.iconset"
    mkdir -p "$ICONSET_DIR"
    sips -z 16 16     "$ROOT/assets/logo.png" --out "$ICONSET_DIR/icon_16x16.png"      >/dev/null
    sips -z 32 32     "$ROOT/assets/logo.png" --out "$ICONSET_DIR/icon_16x16@2x.png"   >/dev/null
    sips -z 32 32     "$ROOT/assets/logo.png" --out "$ICONSET_DIR/icon_32x32.png"      >/dev/null
    sips -z 64 64     "$ROOT/assets/logo.png" --out "$ICONSET_DIR/icon_32x32@2x.png"   >/dev/null
    sips -z 128 128   "$ROOT/assets/logo.png" --out "$ICONSET_DIR/icon_128x128.png"    >/dev/null
    sips -z 256 256   "$ROOT/assets/logo.png" --out "$ICONSET_DIR/icon_128x128@2x.png" >/dev/null
    sips -z 256 256   "$ROOT/assets/logo.png" --out "$ICONSET_DIR/icon_256x256.png"    >/dev/null
    sips -z 512 512   "$ROOT/assets/logo.png" --out "$ICONSET_DIR/icon_256x256@2x.png" >/dev/null
    sips -z 512 512   "$ROOT/assets/logo.png" --out "$ICONSET_DIR/icon_512x512.png"    >/dev/null
    cp "$ROOT/assets/logo.png"                      "$ICONSET_DIR/icon_512x512@2x.png"
    iconutil -c icns "$ICONSET_DIR" -o "$APP_DIR/Contents/Resources/AppIcon.icns"
    rm -rf "$(dirname "$ICONSET_DIR")"
    ICON_PLIST="    <key>CFBundleIconFile</key>
    <string>AppIcon</string>"
fi

cat > "$APP_DIR/Contents/Info.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>CFBundleExecutable</key>
    <string>NookApp</string>
    <key>CFBundleIdentifier</key>
    <string>dev.nook.app</string>
    <key>CFBundleName</key>
    <string>Nook</string>
    <key>CFBundleDisplayName</key>
    <string>Nook</string>
${ICON_PLIST}
    <key>CFBundlePackageType</key>
    <string>APPL</string>
    <key>CFBundleShortVersionString</key>
    <string>1.0.0</string>
    <key>CFBundleVersion</key>
    <string>1</string>
    <key>LSMinimumSystemVersion</key>
    <string>26.0</string>
    <key>NSHighResolutionCapable</key>
    <true/>
</dict>
</plist>
EOF

codesign --force --deep --sign - "$APP_DIR"
echo "Built $APP_DIR"

if [ -f "$HOME/.local/bin/nook" ] && [ ! -L "$HOME/.local/bin/nook" ]; then
    cp "$ROOT/bin/nook" "$HOME/.local/bin/nook"
    echo "Updated $HOME/.local/bin/nook"
fi

if [ -d "/Applications/Nook.app" ] && [ -w "/Applications" ] && [ -w "/Applications/Nook.app" ]; then
    rm -rf "/Applications/Nook.app"
    cp -R "$APP_DIR" "/Applications/Nook.app"
    echo "Updated /Applications/Nook.app"
fi
