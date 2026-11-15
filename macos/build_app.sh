#!/bin/sh
set -eu

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
APP_DIR="$ROOT/dist/Nook.app"

cd "$ROOT"
go build -o "$ROOT/bin/nook" ./cmd/nook

cd "$ROOT/macos/NookApp"
swift build -c release

rm -rf "$APP_DIR"
mkdir -p "$APP_DIR/Contents/MacOS" "$APP_DIR/Contents/Resources"
cp "$ROOT/macos/NookApp/.build/release/NookApp" "$APP_DIR/Contents/MacOS/NookApp"

cp "$ROOT/bin/nook" "$APP_DIR/Contents/MacOS/nook"
cp "$ROOT/Dockerfile" "$ROOT/entrypoint.sh" "$APP_DIR/Contents/Resources/"
cp -R "$ROOT/vm" "$APP_DIR/Contents/Resources/vm"

cat > "$APP_DIR/Contents/Info.plist" <<'EOF'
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
