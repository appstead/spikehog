#!/bin/sh
# Tests for update.sh (spikehog-update): whole updates against fake releases on disk, with systemctl,
# launchctl and plutil replaced by stubs and the release's programs by scripts whose health checks pass or fail.
#   sh spikehog/update_test.sh
# Runs on any POSIX sh (Linux or macOS); it changes nothing outside a temporary directory.

set -u

here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

SPIKEHOG_UPDATE_SOURCED=1
# shellcheck source-path=SCRIPTDIR source=update.sh
. "$here/update.sh"

failures=0
fail() { failures=$((failures + 1)); printf 'FAIL: %s\n' "$*"; }
eq() { # eq <name> <want> <got>
  [ "$2" = "$3" ] || fail "$1: want [$2], got [$3]"
}
contains() { # contains <name> <haystack> <needle>
  case $2 in *"$3"*) ;; *) fail "$1: [$3] not in [$2]" ;; esac
}
lacks() { # lacks <name> <haystack> <needle>
  case $2 in *"$3"*) fail "$1: [$3] should not be in [$2]" ;; *) ;; esac
}

# ---- is_version: X.Y.Z, digits only
for v in 0.3.0 1.10.200 10.0.1; do
  is_version "$v" || fail "is_version $v: want yes"
done
for v in '' 1.2 1.2.3.4 1.2.3456789 99999999999999999999.0.0 1.2.x v1.2.3 1..2 .1.2 1.2. '1.2.3 ' '1.2.3;id' ../../x; do
  is_version "$v" && fail "is_version [$v]: want no"
done

# ---- newer: numeric, field by field
newer 0.4.0 0.3.9 || fail "0.4.0 > 0.3.9"
newer 0.10.0 0.9.0 || fail "0.10.0 > 0.9.0"
newer 1.0.0 0.99.99 || fail "1.0.0 > 0.99.99"
newer 0.3.1 0.3.0 || fail "0.3.1 > 0.3.0"
newer 0.3.0 0.3.0 && fail "0.3.0 is not newer than itself"
newer 0.2.9 0.3.0 && fail "0.2.9 is not newer than 0.3.0"

# ---- whole updates
p=$(platform) || { echo "update_test.sh: no release platform for $(uname -sm)"; exit 1; }
os=${p% *}
arch=${p#* }

stub=$work/stub
mkdir -p "$stub" "$work/broken"
for cmd in systemctl launchctl plutil; do
  printf '#!/bin/sh\necho "%s $*" >> "%s/calls"\n[ "$1" != show ] && [ "$1" != -extract ] || exit 1\n' "$cmd" "$work" > "$stub/$cmd"
  chmod 755 "$stub/$cmd"
done

# program <version>: a release program whose health check fails while $work/broken/<version> exists
program() {
  printf '#!/bin/sh\n# release %s\n[ "$1" = healthcheck ] && exec test ! -e "%s/broken/%s"\n' "$1" "$work" "$1"
}

# release <version> [bad-sum]: a release archive and its SHA256SUMS under $work/releases
release() {
  stage=$work/stage-$1
  mkdir -p "$stage/spikehog/bin" "$work/releases/spikehog-v$1"
  for b in spikehog spikehog-dns spikehog-panel spikehog-update; do
    program "$1" > "$stage/spikehog/bin/$b"
    chmod 755 "$stage/spikehog/bin/$b"
  done
  printf '%s\n' "$1" > "$stage/spikehog/VERSION"
  name=spikehog-$1-$os-$arch.tar.gz
  tar -czf "$work/releases/spikehog-v$1/$name" -C "$stage" spikehog
  if [ "${2:-}" = bad-sum ]; then
    printf '%064d  %s\n' 0 "$name" > "$work/releases/spikehog-v$1/SHA256SUMS"
  elif have sha256sum; then
    (cd "$work/releases/spikehog-v$1" && sha256sum "$name" > SHA256SUMS)
  else
    (cd "$work/releases/spikehog-v$1" && shasum -a 256 "$name" > SHA256SUMS)
  fi
}

opt=$work/opt
# installed <version>: a native install of that release
installed() {
  rm -rf "$opt" "$work/calls"
  mkdir -p "$opt/bin" "$opt/data/panel"
  for b in spikehog spikehog-dns spikehog-panel spikehog-update; do
    program "$1" > "$opt/bin/$b"
    chmod 755 "$opt/bin/$b"
  done
  printf '%s\n' "$1" > "$opt/VERSION"
}

run() {
  SPIKEHOG_UPDATE_DIR=$opt SPIKEHOG_UPDATE_RELEASES=file://$work/releases SPIKEHOG_UPDATE_WAIT=2 \
    SPIKEHOG_UPDATE_SETTLE=0 PATH="$stub:$PATH" sh "$here/update.sh" > "$work/out" 2>&1
}
state() { sed -n 's/.*"state":"\([^"]*\)".*/\1/p' "$opt/update/status.json" 2> /dev/null; }
reason() { sed -n 's/.*"reason":"\([^"]*\)".*/\1/p' "$opt/update/status.json" 2> /dev/null; }
perm() { stat -c %a "$1" 2> /dev/null || stat -f %Lp "$1"; }
release_of() { sed -n 's/^# release //p' "$opt/bin/$1"; }

release 0.4.0
release 0.5.0 bad-sum
release 0.6.0

installed 0.3.0
run
eq "no request: exit" 0 $?
eq "no request: no status" "" "$(state)"
eq "no request: nothing restarted" "" "$(cat "$work/calls" 2> /dev/null)"

installed 0.3.0
printf '0.4.0\n' > "$opt/data/panel/update-request"
run
eq "update: done" 'done' "$(state)"
eq "update: VERSION" 0.4.0 "$(cat "$opt/VERSION")"
for b in spikehog spikehog-dns spikehog-panel spikehog-update; do
  eq "update: bin/$b is the new release's" 0.4.0 "$(release_of "$b")"
done
grep -Eq 'systemctl restart|launchctl kickstart' "$work/calls" || fail "update: the services were not restarted"
eq "update: the request is gone" no "$([ -e "$opt/data/panel/update-request" ] && echo yes || echo no)"
eq "update: the previous release is not kept" no "$([ -e "$opt/update/previous" ] && echo yes || echo no)"
eq "update: VERSION is readable by all" 644 "$(perm "$opt/VERSION")"

printf '0.4.0\n' > "$opt/data/panel/update-request"
run
eq "the same version again: refused" refused "$(state)"
eq "the same version again: not newer" not_newer "$(reason)"
printf '0.2.0\n' > "$opt/data/panel/update-request"
run
eq "an older version: refused" not_newer "$(reason)"
eq "an older version: nothing changed" 0.4.0 "$(cat "$opt/VERSION")"

printf '../../etc/passwd' > "$opt/data/panel/update-request"
run
eq "not a version: refused" bad_version "$(reason)"
lacks "not a version: its text is not repeated" "$(cat "$opt/update/status.json" "$work/out")" "passwd"

printf '9.9.9\n' > "$work/secret"
ln -s "$work/secret" "$opt/data/panel/update-request"
rm -f "$opt/update/status.json"
run
eq "a link: nothing done" "" "$(state)"
eq "a link: removed" no "$([ -e "$opt/data/panel/update-request" ] || [ -L "$opt/data/panel/update-request" ] && echo yes || echo no)"
eq "a link: its target is left alone" 9.9.9 "$(cat "$work/secret")"
eq "a link: nothing changed" 0.4.0 "$(cat "$opt/VERSION")"

printf '0.5.0\n' > "$opt/data/panel/update-request"
run
eq "a wrong checksum: failed" failed "$(state)"
eq "a wrong checksum: bad archive" bad_archive "$(reason)"
eq "a wrong checksum: nothing changed" 0.4.0 "$(release_of spikehog)"

printf '0.7.0\n' > "$opt/data/panel/update-request"
run
eq "no such release: download" download "$(reason)"

: > "$work/broken/0.6.0"
printf '0.6.0\n' > "$opt/data/panel/update-request"
run
eq "a release that does not come up: rolled back" rolled_back "$(state)"
eq "rolled back: VERSION" 0.4.0 "$(cat "$opt/VERSION")"
for b in spikehog spikehog-dns spikehog-panel spikehog-update; do
  eq "rolled back: bin/$b" 0.4.0 "$(release_of "$b")"
done
contains "rolled back: says why" "$(cat "$work/out")" "did not come up"
eq "rolled back: the copy is not kept" no "$([ -e "$opt/update/previous" ] && echo yes || echo no)"

: > "$work/broken/0.4.0"
printf '0.6.0\n' > "$opt/data/panel/update-request"
run
eq "neither comes up: failed" rollback_failed "$(reason)"
eq "neither comes up: the copy is kept for a hand" yes "$([ -f "$opt/update/previous/bin/spikehog" ] && echo yes || echo no)"
rm -f "$work/broken/0.4.0" "$work/broken/0.6.0"

installed 0.3.0
printf '0.6.0' > "$opt/data/panel/update-request"
run
eq "a request without a newline" 'done' "$(state)"
contains "status names both versions" "$(cat "$opt/update/status.json")" '"version":"0.6.0","from":"0.3.0"'

if [ "$failures" -gt 0 ]; then
  printf '%s failure(s)\n' "$failures"
  exit 1
fi
echo "update_test.sh: all passed"
