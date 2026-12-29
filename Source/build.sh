#!/bin/bash
set -eu
cd "$(dirname "$0")"
root="$PWD"
build="${BUILD_DIR:-$root/.build}"
mkdir -p "$build"
export CLANG_MODULE_CACHE_PATH="$build/cache"
bundle=$(mktemp -d "$build/stage.XXXXXXXX")/SwitchTap.app
app="$bundle/Contents"
mkdir -p "$app/MacOS" "$app/Resources"
clang -target arm64-apple-macosx14.0 -fmodules -I m1ddc/headers m1ddc/sources/*.m -framework CoreDisplay -o "$app/MacOS/m1ddc"
cp m1ddc/LICENSE "$app/Resources/m1ddc-LICENSE.txt"
cp SwitchTap.icns "$app/Resources/"
cp Info.plist "$app/"
swiftc -target arm64-apple-macosx14.0 -O -module-cache-path "$build/swift" main.swift Discovery.swift Mouse.swift AboutWindow.swift StatusPlacement.swift SwitchMark.swift -o "$app/MacOS/SwitchTap"
codesign --force --sign - "$app/MacOS/m1ddc"
codesign --force --sign - "${app%/Contents}"
codesign --verify --deep --strict "$bundle"
for binary in "$app/MacOS/"*; do
    codesign -dv "$binary" 2>&1 | grep -qx 'Signature=adhoc' || exit 1
done
printf '%s\n' "$bundle"
