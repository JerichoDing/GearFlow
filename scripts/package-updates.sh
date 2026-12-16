#!/usr/bin/env bash
# Build one release target on CI, or both on a Mac. Never publish from here.
set -euo pipefail
cd "$(dirname "$0")/.."
version=${1:?usage: package-updates.sh X.Y.Z [darwin/universal|windows/amd64]}
platform=${2:-darwin/universal,windows/amd64}
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]] || exit 2
if [[ -z "${MYGO_UPDATER_PRIVATE_KEY:-}" && -z "${CI:-}" ]]; then
    MYGO_UPDATER_PRIVATE_KEY=$(cat "$HOME/Library/Application Support/GearFlow/update-keys/mygo-update.key")
fi
: "${MYGO_UPDATER_PRIVATE_KEY:?Set the update signing key before packaging}"
export MYGO_UPDATER_PRIVATE_KEY

mkdir -p build
stage=$(mktemp -d "$PWD/build/gearflow-updates.XXXXXX")
trap 'rm -rf "$stage"' EXIT
out="$PWD/build/releases/$version"
mkdir -p build/releases
[[ ! -e "$out" ]] || { echo "Output already exists: $out" >&2; exit 1; }
# Collect in a clean directory, so an old delta is never shipped on a rerun.
packages="$stage/packages"
mkdir "$packages"
if [[ ! -f CHANGELOG.md ]]; then
    # CI assigns the next patch version at build time.
    printf '## %s\n\n' "$version" > "$stage/notes.md"
    git log -1 --format='- %s' >> "$stage/notes.md"
    ln "$stage/notes.md" CHANGELOG.md
    trap 'if [[ CHANGELOG.md -ef "$stage/notes.md" ]]; then rm CHANGELOG.md; fi; rm -rf "$stage"' EXIT
fi

go run github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.10 build \
    -platform "$platform" -version "$version" -skip-installer -o "$stage"
unset MYGO_UPDATER_PRIVATE_KEY
shopt -s nullglob
for target in "${stage}"/darwin-universal "${stage}"/windows-amd64; do
    [[ -d "$target" ]] || continue
    if [[ "$target" == */darwin-universal ]]; then
        image=("$target"/*.dmg)
        hdiutil verify "${image[0]}"
        ./scripts/release-macos.sh --verify "${image[0]}"
        cp "${image[0]}" "$packages/GearFlow-$version-macos-universal.dmg"
    else
        cp "$target/GearFlow.exe" "$packages/GearFlow.exe"
    fi
    cp "$target/update-${target##*/}.json" "$target"/*.tar.gz "$target"/*.delta "$packages/"
done
if [[ "$platform" == *,* ]]; then
    go run ./cmd/verifyupdates "$version" "$packages"
    (cd "$packages" && shasum -a 256 ./* > SHA256SUMS.txt)
fi
mv "$packages" "$out"
echo "Release files: $out"
