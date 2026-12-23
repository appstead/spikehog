#!/bin/sh
# Tests for update.sh (spikehog-update): whole updates against fake releases on disk, with systemctl,
# launchctl and plutil replaced by stubs and the release's programs by scripts whose health checks pass or fail.
#   sh spikehog/update_test.sh
# Runs on any POSIX sh (Linux or macOS); it changes nothing outside a temporary directory.
# The stubs' own "$1" and "$*" are written out literally (SC2016), and SC1091: shellcheck runs without -x.
# shellcheck disable=SC2016,SC1091

set -u

here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "${work:?}"' EXIT

# both are read by update.sh; the directory is never the machine's own install, which the default may be
# shellcheck disable=SC2034
SPIKEHOG_UPDATE_SOURCED=1 SPIKEHOG_UPDATE_DIR=$work/sourced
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
printf '#!/bin/sh\necho "socketfilterfw $*" >> "%s/calls"\n' "$work" > "$stub/socketfilterfw"
# cp fails for a file named in $work/full, as on a full disk
printf '#!/bin/sh\nif [ -e "%s/full" ]; then case "$*" in *"$(cat "%s/full")"*) echo "cp: no space" >&2; exit 1 ;; esac; fi\nexec /bin/cp "$@"\n' \
  "$work" "$work" > "$stub/cp"
# uname: the machine's own answers, or Linux's while $work/linux exists, so its units are tested on a Mac too
printf '#!/bin/sh\n[ "$1" != -s ] || [ ! -e "%s/linux" ] || { echo Linux; exit 0; }\nexec /usr/bin/uname "$@"\n' "$work" > "$stub/uname"
chmod 755 "$stub/socketfilterfw" "$stub/cp" "$stub/uname"

# program <version>: a release program whose health check fails while $work/broken/<version> exists, and whose
# verify-release refuses while $work/unsigned exists
program() {
  printf '#!/bin/sh\n# release %s\n[ "$1" = healthcheck ] && exec test ! -e "%s/broken/%s"\n[ "$1" = verify-release ] && exec test ! -e "%s/unsigned"\n' \
    "$1" "$work" "$1" "$work"
}

# updater <version>: that release's spikehog-update: the real script
updater() { cat "$here/update.sh"; printf '# release %s\n' "$1"; }

# release <version> [bad-sum]: a release archive and its SHA256SUMS under $work/releases
release() {
  stage=$work/stage-$1
  mkdir -p "$stage/spikehog/bin" "$stage/spikehog/systemd" "$work/releases/spikehog-v$1"
  for b in spikehog spikehog-dns spikehog-panel; do
    program "$1" > "$stage/spikehog/bin/$b"
    chmod 755 "$stage/spikehog/bin/$b"
  done
  updater "$1" > "$stage/spikehog/bin/spikehog-update"
  printf '%s\n' "$1" > "$stage/spikehog/VERSION"
  cp "$here/install.sh" "$stage/spikehog/install.sh"
  cp "$here/linux/"* "$stage/spikehog/systemd/"
  # a program the installed updater has never heard of, and a unit of this release's own
  if [ "$1" = 0.6.0 ]; then
    program "$1" > "$stage/spikehog/bin/spikehog-new"
    sed 's/^FILES=.*bin\/spikehog-update/& bin\/spikehog-new/' "$stage/spikehog/bin/spikehog-update" > "$stage/new"
    mv "$stage/new" "$stage/spikehog/bin/spikehog-update"
    printf '# 0.6.0\n' >> "$stage/spikehog/systemd/spikehog-dns.service"
  fi
  sums=$work/releases/spikehog-v$1/SHA256SUMS
  : > "$sums"
  for o in $(printf '%s\nlinux\n' "$os" | sort -u); do
    name=spikehog-$1-$o-$arch.tar.gz
    tar -czf "$work/releases/spikehog-v$1/$name" -C "$stage" spikehog
    if [ "${2:-}" = bad-sum ]; then
      printf '%064d  %s\n' 0 "$name" >> "$sums"
    elif have sha256sum; then
      (cd "$work/releases/spikehog-v$1" && sha256sum "$name" >> SHA256SUMS)
    else
      (cd "$work/releases/spikehog-v$1" && shasum -a 256 "$name" >> SHA256SUMS)
    fi
  done
}

opt=$work/opt
# installed <version>: a native install of that release
installed() {
  rm -rf "${opt:?}" "${work:?}/calls"
  mkdir -p "$opt/bin" "$opt/data/panel"
  for b in spikehog spikehog-dns spikehog-panel; do
    program "$1" > "$opt/bin/$b"
    chmod 755 "$opt/bin/$b"
  done
  updater "$1" > "$opt/bin/spikehog-update"
  printf '%s\n' "$1" > "$opt/VERSION"
}

# jobs: where run looks for units; none until a test sets it
jobs=''
run() {
  SPIKEHOG_UPDATE_DIR=$opt SPIKEHOG_UPDATE_JOBS=$jobs SPIKEHOG_UPDATE_FIREWALL=$stub/socketfilterfw \
    SPIKEHOG_UPDATE_RELEASES=file://$work/releases SPIKEHOG_UPDATE_WAIT=2 \
    SPIKEHOG_UPDATE_SETTLE=0 PATH="$stub:$PATH" sh "$here/update.sh" "$@" > "$work/out" 2>&1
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
eq "neither comes up: no endless retries" no "$([ -e "$opt/update/applying" ] && echo yes || echo no)"
rm -f "$work/broken/0.4.0" "$work/broken/0.6.0"

installed 0.3.0
printf '0.6.0' > "$opt/data/panel/update-request"
run
eq "a request without a newline" 'done' "$(state)"
contains "status names both versions" "$(cat "$opt/update/status.json")" '"version":"0.6.0","from":"0.3.0"'

eq "the new release's updater installs a file the old one does not know" 0.6.0 "$(release_of spikehog-new)"
eq "the saved installer is the release's" yes "$(cmp -s "$here/install.sh" "$opt/install.sh" && echo yes || echo no)"
eq "the saved installer is not a program" 644 "$(perm "$opt/install.sh")"
if [ "$os" = darwin ]; then
  contains "macOS: the replaced programs are given to the firewall again" "$(cat "$work/calls")" "--unblockapp $opt/bin/spikehog-panel"
fi

# ---- the signature: the installed panel decides
installed 0.3.0
: > "$work/unsigned"
printf '0.4.0\n' > "$opt/data/panel/update-request"
run
eq "a wrong signature: failed" bad_signature "$(reason)"
eq "a wrong signature: nothing changed" 0.3.0 "$(cat "$opt/VERSION")"
eq "a wrong signature: nothing restarted" "" "$(cat "$work/calls" 2> /dev/null)"
rm -f "$work/unsigned"

# ---- a full disk: nothing is replaced and the services are not touched
installed 0.3.0
printf 'spikehog-panel.new' > "$work/full"
printf '0.4.0\n' > "$opt/data/panel/update-request"
run
eq "a full disk: failed" no_space "$(reason)"
eq "a full disk: the first program is still the old one" 0.3.0 "$(release_of spikehog)"
eq "a full disk: nothing restarted" "" "$(cat "$work/calls" 2> /dev/null)"
eq "a full disk: no leftovers" "" "$(find "$opt" -name '*.new' -o -name previous -o -name applying)"
rm -f "$work/full"

# ---- a power cut between two renames: the next start puts the kept release back
installed 0.3.0
mkdir -p "$opt/update/previous/bin"
for b in spikehog spikehog-dns spikehog-panel spikehog-update; do ln "$opt/bin/$b" "$opt/update/previous/bin/$b"; done
ln "$opt/VERSION" "$opt/update/previous/VERSION"
rm -f "$opt/bin/spikehog"
program 0.4.0 > "$opt/bin/spikehog"
chmod 755 "$opt/bin/spikehog"
printf '0.4.0 0.3.0\n' > "$opt/update/applying"
run
eq "cut short: rolled back" rolled_back "$(state)"
eq "cut short: no leftovers" "" "$(find "$opt" -name '*.new')"
eq "cut short: says why" interrupted "$(reason)"
eq "cut short: the old program is back" 0.3.0 "$(release_of spikehog)"
eq "cut short: done once" no "$([ -e "$opt/update/applying" ] || [ -e "$opt/update/previous" ] && echo yes || echo no)"
grep -Eq 'systemctl restart|launchctl kickstart' "$work/calls" || fail "cut short: the services were not restarted"

# ---- units (Linux): a release's changed units are installed, and put back with it
: > "$work/linux"
jobs=$work/units
units() { rm -rf "${jobs:?}"; mkdir -p "$jobs"; cp "$here/linux/"* "$jobs/"; }
units
installed 0.4.0
printf '0.6.0\n' > "$opt/data/panel/update-request"
run
eq "units: done" 'done' "$(state)"
contains "units: the changed one is installed" "$(cat "$jobs/spikehog-dns.service")" "# 0.6.0"
contains "units: systemd reads them again" "$(cat "$work/calls")" "systemctl daemon-reload"
units
installed 0.4.0
: > "$work/broken/0.6.0"
printf '0.6.0\n' > "$opt/data/panel/update-request"
run
eq "units: rolled back" rolled_back "$(state)"
lacks "units: the old one is back" "$(cat "$jobs/spikehog-dns.service")" "# 0.6.0"
rm -f "$work/broken/0.6.0"
installed 0.3.0
printf '0.4.0\n' > "$opt/data/panel/update-request"
run
lacks "units: unchanged ones need no daemon-reload" "$(cat "$work/calls")" "daemon-reload"
# the update unit of 0.4.0 may not write there; the programs are updated all the same
installed 0.4.0
printf 'spikehog-dns.service.new' > "$work/full"
printf '0.6.0\n' > "$opt/data/panel/update-request"
run
eq "units: read-only is no failure" 'done' "$(state)"
contains "units: read-only says what to do" "$(cat "$work/out")" "run the installer once"
rm -f "$work/full"

# ---- config.yml: the release's own upgrades are made, and taken back with it
old_config() {
  mkdir -p "$opt/config"
  printf 'blocking:\n  - https://cdn.jsdelivr.net/gh/hagezi/dns-blocklists@latest/wildcard/pro-onlydomains.txt\n' > "$opt/config/config.yml"
}
installed 0.3.0
old_config
printf '0.4.0\n' > "$opt/data/panel/update-request"
run
contains "config: upgraded" "$(cat "$opt/config/config.yml")" "wildcard/pro.txt"
contains "config: the one before is kept" "$(cat "$opt/config/config.yml.bak")" "pro-onlydomains.txt"
installed 0.4.0
old_config
: > "$work/broken/0.6.0"
printf '0.6.0\n' > "$opt/data/panel/update-request"
run
contains "config: a rollback takes the upgrade back" "$(cat "$opt/config/config.yml")" "pro-onlydomains.txt"

# ---- run by an installer: the outcome is its exit code, not a message in the panel
# a subshell: in POSIX mode an assignment before a function call outlives it
as_installer() { (SPIKEHOG_UPDATE_INSTALLER=1; export SPIKEHOG_UPDATE_INSTALLER; run apply "$work/stage-0.6.0/spikehog" 0.6.0 0.4.0); }
installed 0.4.0
as_installer
eq "installer: rolled back" 10 $?
eq "installer: no status" "" "$(state)"
rm -f "$work/broken/0.6.0"
as_installer
eq "installer: done" 0 $?
eq "installer: VERSION" 0.6.0 "$(cat "$opt/VERSION")"
rm -f "$work/linux"
jobs=''

# ---- launchd (macOS's plutil is needed): the panel job keeps the user's settings, a changed job is loaded again
if [ "$os" = darwin ] && [ -x /usr/bin/plutil ]; then
  jobs=$work/daemons
  mkdir -p "$jobs" "$work/loaded" "$work/stage-0.6.0/spikehog/launchd"
  cp "$here/macos/"*.plist "$jobs/"
  cp "$here/macos/"*.plist "$work/stage-0.6.0/spikehog/launchd/"
  panel=$jobs/$PANEL_LABEL.plist
  /usr/bin/plutil -replace EnvironmentVariables.SPIKEHOG_PANEL_LISTEN -string :8081 "$panel"
  /usr/bin/plutil -replace EnvironmentVariables.SPIKEHOG_PANEL_TLS_LISTEN -string off "$panel"
  /usr/bin/plutil -replace ThrottleInterval -integer 9 "$work/stage-0.6.0/spikehog/launchd/$PANEL_LABEL.plist"
  ln -sf /usr/bin/plutil "$stub/plutil"
  # launchctl: print succeeds while the job's file is in $work/loaded
  cat > "$stub/launchctl" << EOF
#!/bin/sh
echo "launchctl \$*" >> "$work/calls"
case \$1 in
  print) [ -e "$work/loaded/\${2#system/}" ] ;;
  bootout) rm -f "$work/loaded/\${2#system/}" ;;
  bootstrap) n=\${3##*/}; : > "$work/loaded/\${n%.plist}" ;;
esac
EOF
  : > "$work/loaded/$DNS_LABEL"
  : > "$work/loaded/$PANEL_LABEL"
  installed 0.4.0
  run apply "$work/stage-0.6.0/spikehog" 0.6.0 0.4.0
  eq "launchd: done" 'done' "$(state)"
  eq "launchd: the panel's port is kept" :8081 "$(/usr/bin/plutil -extract EnvironmentVariables.SPIKEHOG_PANEL_LISTEN raw -o - "$panel")"
  eq "launchd: HTTPS stays off" off "$(/usr/bin/plutil -extract EnvironmentVariables.SPIKEHOG_PANEL_TLS_LISTEN raw -o - "$panel")"
  eq "launchd: the release's change is in" 9 "$(/usr/bin/plutil -extract ThrottleInterval raw -o - "$panel")"
  calls=$(cat "$work/calls")
  contains "launchd: the changed job is loaded again" "$calls" "launchctl bootstrap system $panel"
  contains "launchd: the unchanged one is only restarted" "$calls" "launchctl kickstart -k system/$DNS_LABEL"
  lacks "launchd: the updater's own job is left alone" "$calls" "spikehog.update"
fi

if [ "$failures" -gt 0 ]; then
  printf '%s failure(s)\n' "$failures"
  exit 1
fi
echo "update_test.sh: all passed"
