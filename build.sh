#!/bin/bash
# Build both desktop packages on an Apple silicon Mac with Command Line Tools.
set -euo pipefail
cd "$(dirname "$0")"
root="$PWD"
out="${1:-$root/dist}"
mkdir -p "$out"
out="$(cd "$out" && pwd)"
stage="$(mktemp -d)"
trap 'rm -rf "$stage"' EXIT
mac="$stage/双机快传.app"
mkdir -p "$mac/Contents"/{MacOS,Helpers,Resources}
cp packaging/Info.plist "$mac/Contents/Info.plist"
cp LICENSE "$mac/Contents/Resources/LICENSE.txt"
python3 packaging/notices.py "$stage/THIRD_PARTY.txt"
cp "$stage/THIRD_PARTY.txt" "$mac/Contents/Resources/THIRD_PARTY.txt"
swiftc -target arm64-apple-macos14 -O -file-prefix-map "$root=." \
  packaging/TwinSend.swift -o "$mac/Contents/MacOS/TwinSend"
swift packaging/icon.swift "$stage/TwinSend.iconset"
iconutil -c icns "$stage/TwinSend.iconset" -o "$mac/Contents/Resources/TwinSend.icns"
MACOSX_DEPLOYMENT_TARGET=14.0 CGO_ENABLED=1 GOOS=darwin GOARCH=arm64 go build -trimpath -buildvcs=false \
  -ldflags="-s -w" -o "$mac/Contents/Helpers/TwinSendCore" .
codesign --force --sign - "$mac/Contents/Helpers/TwinSendCore"
codesign --force --sign - "$mac"
codesign --verify --deep --strict "$mac"
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -buildvcs=false \
  -ldflags="-s -w -H=windowsgui" -o "$stage/TwinSend.exe" .
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -buildvcs=false -ldflags="-s -w" -o "$stage/TwinSend-Agent.exe" .
# ditto preserves the bundle layout and executable permissions.
ditto -c -k --keepParent --norsrc "$mac" "$stage/TwinSend-macOS-arm64.zip"
python3 - "$stage" <<'PY'
import pathlib, sys, zipfile
stage = pathlib.Path(sys.argv[1])
with zipfile.ZipFile(stage / 'TwinSend-Windows-x64.zip', 'w', zipfile.ZIP_DEFLATED) as z:
    z.write(stage / 'TwinSend.exe', 'TwinSend.exe')
    z.write(stage / 'TwinSend-Agent.exe', 'TwinSend-Agent.exe')
    z.write('LICENSE', 'LICENSE.txt')
    z.write(stage / 'THIRD_PARTY.txt', 'THIRD_PARTY.txt')
PY
cp "$stage/TwinSend-macOS-arm64.zip" "$stage/TwinSend-Windows-x64.zip" "$out/"
cd "$out"
shasum -a 256 TwinSend-macOS-arm64.zip TwinSend-Windows-x64.zip > SHA256SUMS.txt
shasum -a 256 -c SHA256SUMS.txt
