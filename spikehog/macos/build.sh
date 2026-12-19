#!/bin/sh
# build.sh <version> <arm64|amd64> <out-dir>: builds the macOS archive spikehog-<version>-darwin-<arch>.tar.gz.
# Run from the repository root after `npm run build` in spikehog/panel/web: the panel embeds ui/dist.

set -eu

[ $# -eq 3 ] || { echo "usage: spikehog/macos/build.sh <version> <arm64|amd64> <out-dir>" >&2; exit 2; }
version=$1
arch=$2
out=$3

case $arch in arm64 | amd64) ;; *) echo "build.sh: arch must be arm64 or amd64, not $arch" >&2; exit 2 ;; esac
[ -f spikehog/panel/ui/dist/index.html ] || { echo "build.sh: build the web UI first (spikehog/panel/web: npm run build)" >&2; exit 1; }

stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
root=$stage/spikehog
mkdir -p "$root/bin" "$root/config" "$root/launchd"

export CGO_ENABLED=0 GOOS=darwin GOARCH="$arch"
blocky=github.com/0xERR0R/blocky
go build -tags static -trimpath \
  -ldflags="-s -w -X $blocky/util.Version=$version -X $blocky/util.BuildTime=$(date -u +%Y%m%d-%H%M%S) -X $blocky/util.Architecture=$arch" \
  -o "$root/bin/spikehog" .
go build -trimpath -ldflags="-s -w -X $blocky/spikehog/panel.version=$version" \
  -o "$root/bin/spikehog-panel" ./spikehog/cmd/spikehog-panel
go build -trimpath -ldflags="-s -w" -o "$root/bin/spikehog-dns" ./spikehog/cmd/spikehog-dns

# config.yml names the image's paths; the macOS install has the same layout under /opt/spikehog
for f in config.yml allowlist.txt denylist.txt; do
  sed 's#/app/#/opt/spikehog/#g' "spikehog/config/$f" > "$root/config/$f"
done
cp spikehog/macos/io.github.appstead.spikehog.dns.plist spikehog/macos/io.github.appstead.spikehog.panel.plist "$root/launchd/"
cp spikehog/macos/install.sh "$root/install.sh"
printf '%s\n' "$version" > "$root/VERSION"

mkdir -p "$out"
tar -C "$stage" -czf "$out/spikehog-$version-darwin-$arch.tar.gz" spikehog
echo "$out/spikehog-$version-darwin-$arch.tar.gz"
