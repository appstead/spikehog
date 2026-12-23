#!/bin/sh
# build-archive.sh <version> <os> <arch> <out-dir>: builds spikehog-<version>-<os>-<arch>.tar.gz for a native install,
#   os darwin: arm64 | amd64        os linux: amd64 | arm64 | armv7 | armv6
# Run from the repository root after `npm run build` in spikehog/panel/web: the panel embeds ui/dist.

set -eu

usage="usage: spikehog/build-archive.sh <version> <darwin|linux> <arch> <out-dir>"
[ $# -eq 4 ] || { echo "$usage" >&2; exit 2; }
version=$1
os=$2
arch=$3
out=$4

goarm=''
case $os/$arch in
  darwin/arm64 | darwin/amd64 | linux/amd64 | linux/arm64) goarch=$arch ;;
  linux/armv7) goarch=arm goarm=7 ;;
  linux/armv6) goarch=arm goarm=6 ;;
  *) echo "build-archive.sh: no $os/$arch build. $usage" >&2; exit 2 ;;
esac
case $version in
  '' | *[!0-9A-Za-z.-]*) echo "build-archive.sh: '$version' is not a version" >&2; exit 2 ;;
esac
[ -f spikehog/panel/ui/dist/index.html ] || { echo "build-archive.sh: build the web UI first (spikehog/panel/web: npm run build)" >&2; exit 1; }

stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
root=$stage/spikehog
mkdir -p "$root/bin" "$root/config"

# the native tag gives Linux builds the /opt/spikehog layout; macOS builds have it anyway (spikehog/layout)
export CGO_ENABLED=0 GOOS="$os" GOARCH="$goarch" GOARM="$goarm"
blocky=github.com/0xERR0R/blocky
go build -tags 'static native' -trimpath \
  -ldflags="-s -w -X $blocky/util.Version=$version -X $blocky/util.BuildTime=$(date -u +%Y%m%d-%H%M%S) -X $blocky/util.Architecture=$arch" \
  -o "$root/bin/spikehog" .
go build -tags native -trimpath -ldflags="-s -w -X $blocky/spikehog/panel.version=$version" \
  -o "$root/bin/spikehog-panel" ./spikehog/cmd/spikehog-panel
go build -tags native -trimpath -ldflags="-s -w" -o "$root/bin/spikehog-dns" ./spikehog/cmd/spikehog-dns
# the updater the panel's "Оновити" starts, as root (spikehog-update.path, or the launchd update job)
install -m 755 spikehog/update.sh "$root/bin/spikehog-update"

# config.yml names the image's paths; a native install has the same layout under /opt/spikehog
for f in config.yml allowlist.txt denylist.txt; do
  sed 's#/app/#/opt/spikehog/#g' "spikehog/config/$f" > "$root/config/$f"
done
case $os in
  darwin)
    mkdir -p "$root/launchd"
    cp spikehog/macos/io.github.appstead.spikehog.dns.plist spikehog/macos/io.github.appstead.spikehog.panel.plist \
      spikehog/macos/io.github.appstead.spikehog.update.plist "$root/launchd/"
    cp spikehog/macos/install.sh "$root/install.sh"
    ;;
  linux)
    # the DHCP server, Linux only (spikehog-dns starts it once the panel sets it up)
    go build -tags native -trimpath -ldflags="-s -w" -o "$root/bin/spikehog-dhcp" ./spikehog/cmd/spikehog-dhcp
    mkdir -p "$root/systemd"
    cp spikehog/linux/spikehog-dns.service spikehog/linux/spikehog-panel.service spikehog/linux/spikehog-update.path \
      spikehog/linux/spikehog-update.service "$root/systemd/"
    cp spikehog/install.sh "$root/install.sh"
    ;;
esac
printf '%s\n' "$version" > "$root/VERSION"

mkdir -p "$out"
# no extended attributes: macOS adds its own (com.apple.provenance), and GNU tar warns about each one
COPYFILE_DISABLE=1 tar --no-xattrs -C "$stage" -czf "$out/spikehog-$version-$os-$arch.tar.gz" spikehog
echo "$out/spikehog-$version-$os-$arch.tar.gz"
