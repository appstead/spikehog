#!/bin/sh
# spikehog-update — installs the release the web panel asked for, on a native install (Linux with systemd,
# macOS with launchd), and puts the previous one back when the new one does not come up.
#
# Runs as root, started by spikehog-update.path (systemd) or the io.github.appstead.spikehog.update job
# (launchd) when the panel writes data/panel/update-request. The panel runs as the service account, so the
# request is untrusted: only a version X.Y.Z newer than the installed one is taken from it, and only the
# project's release archive whose checksum matches the release's SHA256SUMS is installed. Nothing is written
# where the service account can write; the outcome goes to update/status.json, which the panel reads.
#
# Overrides, for tests (set in the unit, never by the panel):
#   SPIKEHOG_UPDATE_DIR       the install directory       (default /opt/spikehog)
#   SPIKEHOG_UPDATE_RELEASES  where releases are fetched  (default the project's GitHub releases, HTTPS only)
#   SPIKEHOG_UPDATE_WAIT      seconds the new release has to answer its health checks  (default 180)
#   SPIKEHOG_UPDATE_SETTLE    seconds between its two passing health checks  (default 5)

set -u

DIR=${SPIKEHOG_UPDATE_DIR:-/opt/spikehog}
RELEASES=${SPIKEHOG_UPDATE_RELEASES:-https://github.com/appstead/spikehog/releases/download}
WAIT=${SPIKEHOG_UPDATE_WAIT:-180}
# SETTLE: seconds before the first check and between the two that must pass, so a service that starts and then
# crashes is caught
SETTLE=${SPIKEHOG_UPDATE_SETTLE:-5}
# curl follows GitHub's redirect to its download host; both must be HTTPS unless a test points elsewhere
PROTO='=https'
[ -z "${SPIKEHOG_UPDATE_RELEASES:-}" ] || PROTO='=https,http,file'

REQUEST=$DIR/data/panel/update-request
STATE=$DIR/update
STATUS=$STATE/status.json
PREVIOUS=$STATE/previous
# put and keep_previous skip a file a release does not have: spikehog-dhcp is Linux only, from 0.5.0
FILES='bin/spikehog bin/spikehog-dns bin/spikehog-panel bin/spikehog-dhcp bin/spikehog-update VERSION'
UNIT_NAMES='spikehog-dns.service spikehog-panel.service'
DNS_LABEL=io.github.appstead.spikehog.dns
PANEL_LABEL=io.github.appstead.spikehog.panel
PANEL_PLIST=/Library/LaunchDaemons/$PANEL_LABEL.plist

log() { printf 'spikehog-update: %s\n' "$*"; }
have() { command -v "$1" > /dev/null 2>&1; }

# status <state> <version> <from> <reason>: what the panel shows. Every value is a checked version or one of
# this script's own words, so none needs JSON escaping.
status() {
  printf '{"state":"%s","version":"%s","from":"%s","reason":"%s","at":"%s"}\n' \
    "$1" "$2" "$3" "$4" "$(date -u +%Y-%m-%dT%H:%M:%SZ)" > "$STATUS.tmp" && mv -f "$STATUS.tmp" "$STATUS"
}

# is_version <v>: X.Y.Z, digits only.
is_version() {
  case $1 in
    '' | *[!0-9.]* | .* | *. | *..* | *[0-9][0-9][0-9][0-9][0-9][0-9][0-9]*) return 1 ;;
  esac
  [ "$(printf '%s' "$1" | tr -cd . | wc -c | tr -d ' ')" = 2 ]
}

# newer <a> <b>: a is a later version than b (both X.Y.Z).
newer() {
  IFS=. read -r a1 a2 a3 << EOF
$1
EOF
  IFS=. read -r b1 b2 b3 << EOF
$2
EOF
  [ "$a1" -gt "$b1" ] && return 0
  [ "$a1" -lt "$b1" ] && return 1
  [ "$a2" -gt "$b2" ] && return 0
  [ "$a2" -lt "$b2" ] && return 1
  [ "$a3" -gt "$b3" ]
}

# platform: "linux <arch>" or "darwin <arch>", as the release archives name them.
platform() {
  case $(uname -s) in
    Linux) os=linux ;;
    Darwin) os=darwin ;;
    *) return 1 ;;
  esac
  case $(uname -m) in
    x86_64 | amd64) arch=amd64 ;;
    aarch64 | arm64) arch=arm64 ;;
    armv7l) arch=armv7 ;;
    armv6l) arch=armv6 ;;
    *) return 1 ;;
  esac
  printf '%s %s\n' "$os" "$arch"
}

# take_request: moves the panel's request into this script's own directory, then reads it there, so the
# service account cannot swap it for a link to another file in between. Prints the version, or nothing.
take_request() {
  [ -e "$REQUEST" ] || [ -L "$REQUEST" ] || return 0
  rm -f "$STATE/request"
  mv -f "$REQUEST" "$STATE/request" 2> /dev/null || { rm -f "$REQUEST"; return 0; }
  if [ -L "$STATE/request" ] || [ ! -f "$STATE/request" ]; then
    rm -f "$STATE/request"
    return 0
  fi
  v=$(head -c 32 "$STATE/request" | tr -d '\n\r ')
  rm -f "$STATE/request"
  printf '%s\n' "$v"
}

# fetch <url> <file>
fetch() {
  curl -fsSL --proto "$PROTO" --proto-redir "$PROTO" --connect-timeout 15 --max-time 600 -o "$2" "$1"
}

# sha256_check <file name> <sums file>, in the current directory.
sha256_check() {
  line=$(awk -v n="$1" '$2 == n || $2 == "*" n' "$2")
  [ -n "$line" ] || return 1
  if have sha256sum; then
    printf '%s\n' "$line" | sha256sum -c - > /dev/null 2>&1
  else
    printf '%s\n' "$line" | shasum -a 256 -c - > /dev/null 2>&1
  fi
}

# download <version> <os> <arch>: the checked release, unpacked into $WORK/spikehog.
download() {
  name=spikehog-$1-$2-$3.tar.gz
  base=$RELEASES/spikehog-v$1
  fetch "$base/$name" "$WORK/$name" || { log "could not download $base/$name"; return 1; }
  fetch "$base/SHA256SUMS" "$WORK/SHA256SUMS" || { log "could not download $base/SHA256SUMS"; return 1; }
  (cd "$WORK" && sha256_check "$name" SHA256SUMS) || { log "$name does not match the release's SHA256SUMS"; return 2; }
  tar -xzf "$WORK/$name" -C "$WORK" || { log "could not unpack $name"; return 2; }
  for f in bin/spikehog bin/spikehog-dns bin/spikehog-panel VERSION; do
    [ -f "$WORK/spikehog/$f" ] || { log "the archive has no spikehog/$f"; return 2; }
  done
  [ "$(cat "$WORK/spikehog/VERSION")" = "$1" ] || { log "the archive is not release $1"; return 2; }
}

# put <from dir>: installs FILES found in it; each is renamed into place, so a running program keeps its file.
put() {
  for f in $FILES; do
    [ -f "$1/$f" ] || continue
    cp "$1/$f" "$DIR/$f.new" && chmod 755 "$DIR/$f.new" && mv -f "$DIR/$f.new" "$DIR/$f" || return 1
  done
  chmod 644 "$DIR/VERSION"
}

# keep_previous: the installed release, for a rollback.
keep_previous() {
  rm -rf "$PREVIOUS"
  mkdir -p "$PREVIOUS/bin" || return 1
  for f in $FILES; do
    [ ! -f "$DIR/$f" ] || cp -p "$DIR/$f" "$PREVIOUS/$f" || return 1
  done
}

restart() {
  if [ "$(uname -s)" = Darwin ]; then
    launchctl kickstart -k "system/$DNS_LABEL" && launchctl kickstart -k "system/$PANEL_LABEL"
  else
    # UNIT_NAMES is split on purpose: two unit names
    # shellcheck disable=SC2086
    systemctl restart $UNIT_NAMES
  fi
}

# panel_listen: the panel's SPIKEHOG_PANEL_LISTEN from its service, for its health check; :8080 without one.
panel_listen() {
  if [ "$(uname -s)" = Darwin ]; then
    l=$(plutil -extract EnvironmentVariables.SPIKEHOG_PANEL_LISTEN raw -o - "$PANEL_PLIST" 2> /dev/null || true)
  else
    l=$(systemctl show --property=Environment --value spikehog-panel.service 2> /dev/null \
      | tr ' ' '\n' | sed -n 's/^SPIKEHOG_PANEL_LISTEN=//p' | tail -1)
  fi
  printf '%s\n' "${l:-:8080}"
}

answers() {
  "$DIR/bin/spikehog" healthcheck > /dev/null 2>&1 \
    && SPIKEHOG_PANEL_LISTEN=$listen "$DIR/bin/spikehog-panel" healthcheck > /dev/null 2>&1
}

# healthy: both services answer within WAIT seconds, and still answer SETTLE seconds later.
healthy() {
  listen=$(panel_listen)
  sleep "$SETTLE"
  waited=0
  until answers; do
    [ "$waited" -lt "$WAIT" ] || return 1
    sleep 2
    waited=$((waited + 2))
  done
  sleep "$SETTLE"
  answers
}

# update <version>: the whole update; its outcome is in status.json.
update() {
  v=$1
  from=$(cat "$DIR/VERSION" 2> /dev/null || echo 0.0.0)
  is_version "$from" || from=0.0.0
  newer "$v" "$from" || { log "refused $v: $from is installed"; status refused "$v" "$from" not_newer; return 0; }
  p=$(platform) || { log "no release for $(uname -sm)"; status failed "$v" "$from" no_platform; return 0; }
  # "<os> <arch>", split on purpose
  # shellcheck disable=SC2086
  set -- $p
  have curl || { log "needs curl"; status failed "$v" "$from" no_curl; return 0; }

  log "updating $from to $v"
  status downloading "$v" "$from" ''
  WORK=$(mktemp -d) || { status failed "$v" "$from" no_temp; return 0; }
  trap 'rm -rf "$WORK"' EXIT
  download "$v" "$1" "$2"
  case $? in
    0) ;;
    1) status failed "$v" "$from" download; return 0 ;;
    *) status failed "$v" "$from" bad_archive; return 0 ;;
  esac

  status installing "$v" "$from" ''
  keep_previous || { log "could not keep the installed release"; status failed "$v" "$from" no_backup; return 0; }
  if put "$WORK/spikehog" && restart && healthy; then
    rm -rf "$PREVIOUS"
    log "updated to $v"
    status 'done' "$v" "$from" ''
    return 0
  fi

  log "$v did not come up; putting $from back"
  if put "$PREVIOUS" && restart && healthy; then
    rm -rf "$PREVIOUS"
    status rolled_back "$v" "$from" unhealthy
  else
    log "$from did not come up either; see the services' logs"
    status failed "$v" "$from" rollback_failed
  fi
}

main() {
  [ "$(id -u)" -eq 0 ] || [ -n "${SPIKEHOG_UPDATE_DIR:-}" ] || { log "runs as root"; exit 1; }
  umask 022
  mkdir -p "$STATE" && chmod 755 "$STATE" || exit 1
  v=$(take_request)
  [ -n "$v" ] || exit 0
  if ! is_version "$v"; then
    # the request's text is not repeated: it may be another file's, through a link the panel planted
    log "refused a request that is not a version"
    status refused '' "$(cat "$DIR/VERSION" 2> /dev/null | tr -cd '0-9.')" bad_version
    exit 0
  fi
  update "$v"
}

# update_test.sh sources this file for its functions; it sets SPIKEHOG_UPDATE_SOURCED=1.
[ "${SPIKEHOG_UPDATE_SOURCED:-0}" = 1 ] || main
