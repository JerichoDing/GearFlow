#!/usr/bin/env bash
# Publish only a DMG whose installed contents have passed verification.
set -euo pipefail
cd "$(dirname "$0")/.."
xcrun notarytool history --keychain-profile GearFlow-Notary --output-format json >/dev/null
mkdir -p build/releases
stage=$(mktemp -d "$PWD/build/gearflow-release.XXXXXX")
mountpoint="$stage/volume"
mounted=false
cleanup() {
    if "$mounted"; then hdiutil detach "$mountpoint" >/dev/null || return; fi
    rm -rf "$stage"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

go run github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.10 build -platform darwin/universal -o "$stage"
images=("$stage"/darwin-universal/*.dmg)
[[ ${#images[@]} == 1 && -f "${images[0]}" ]]
image=${images[0]}
codesign --verify --verbose=2 "$image"
xcrun stapler validate "$image"
spctl --assess --type open --context context:primary-signature -vv "$image"

mkdir "$mountpoint" "$stage/installed"
hdiutil attach -readonly -nobrowse -mountpoint "$mountpoint" "$image" >/dev/null
mounted=true
app="$stage/installed/GearFlow.app"
ditto "$mountpoint/GearFlow.app" "$app"
hdiutil detach "$mountpoint" >/dev/null
mounted=false

lipo "$app/Contents/MacOS/GearFlow" -verify_arch x86_64 arm64
codesign --verify --deep --strict --verbose=2 "$app"
xcrun stapler validate "$app"
spctl --assess --type execute -vv "$app"
if command -v syspolicy_check >/dev/null; then syspolicy_check distribution "$app"; fi

dest="build/releases/${image##*/}"
mv -f "$image" "$dest"
echo "Verified notarized release: $dest"
