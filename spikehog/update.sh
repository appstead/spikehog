#!/bin/sh
# spikehog-update — installs the release the web panel asked for, on a native install (Linux with systemd,
# macOS with launchd), and puts the previous one back when the new one does not come up.
#
# Runs as root, started by spikehog-update.path (systemd) or the io.github.appstead.spikehog.update job
# (launchd) when the panel writes data/panel/update-request. The panel runs as the service account, so the
# request is untrusted: only a version X.Y.Z newer than the installed one is taken from it, and only the
# project's release archive whose checksum matches the release's SHA256SUMS, signed with the key built into the
# installed panel, is installed. Nothing is written where the service account can write; the outcome goes to
# update/status.json, which the panel reads.
#
# The downloaded release's own copy of this script does the installing, so an older updater cannot miss a file
# it does not know. The installers do the same on a reinstall; both rely on this line:
# Interface: spikehog-update apply <unpacked release> <version> <installed version>
#
# Overrides, for tests and the installers (never set by the panel):
#   SPIKEHOG_UPDATE_DIR       the install directory       (default /opt/spikehog)
#   SPIKEHOG_UPDATE_RELEASES  where releases are fetched  (default the project's GitHub releases, HTTPS only)
#   SPIKEHOG_UPDATE_WAIT      seconds the new release has to answer its health checks  (default 180)
#   SPIKEHOG_UPDATE_SETTLE    seconds between its two passing health checks  (default 5)
#   SPIKEHOG_UPDATE_JOBS      where the systemd units or launchd jobs are  (default the system's own directory,
#                             and none when SPIKEHOG_UPDATE_DIR names another install)
#   SPIKEHOG_UPDATE_FIREWALL  macOS's socketfilterfw  (the same default)
#   SPIKEHOG_UPDATE_INSTALLER=1  run by an installer: the job files are complete as given, no status.json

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
# APPLYING exists from the first replaced file to the end of the update: found at start, the update was cut short
APPLYING=$STATE/applying
# a file a release does not have is skipped: spikehog-dhcp is Linux only, from 0.5.0
FILES='bin/spikehog bin/spikehog-dns bin/spikehog-panel bin/spikehog-dhcp bin/spikehog-update install.sh VERSION'
UNIT_NAMES='spikehog-dns.service spikehog-panel.service'
DNS_LABEL=io.github.appstead.spikehog.dns
PANEL_LABEL=io.github.appstead.spikehog.panel
INSTALLER=${SPIKEHOG_UPDATE_INSTALLER:-0}
OS=$(uname -s)
JOBS=${SPIKEHOG_UPDATE_JOBS:-}
FIREWALL=${SPIKEHOG_UPDATE_FIREWALL:-}
if [ "$DIR" = /opt/spikehog ]; then
  case $OS in
    Darwin) JOBS=${JOBS:-/Library/LaunchDaemons} FIREWALL=${FIREWALL:-/usr/libexec/ApplicationFirewall/socketfilterfw} ;;
    *) JOBS=${JOBS:-/etc/systemd/system} ;;
  esac
fi
# JOB_FILES: where a release archive keeps the job files
case $OS in Darwin) JOB_FILES=launchd ;; *) JOB_FILES=systemd ;; esac
# CHANGED: the job files install_jobs replaced
CHANGED=''
# apply's exit codes, for the script that called it
ROLLED_BACK=10 ROLLBACK_FAILED=11 UNCHANGED=12

log() { printf 'spikehog-update: %s\n' "$*"; }
have() { command -v "$1" > /dev/null 2>&1; }

# status <state> <version> <from> <reason>: what the panel shows. Every value is a checked version or one of
# this script's own words, so none needs JSON escaping.
status() {
  [ "$INSTALLER" != 1 ] || return 0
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
  case $OS in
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
  # the installed panel checks the signature, not the one just downloaded; it also decides about a missing one
  fetch "$base/SHA256SUMS.sig" "$WORK/SHA256SUMS.sig" 2> /dev/null || log "the release has no SHA256SUMS.sig"
  "$DIR/bin/spikehog-panel" verify-release "$WORK/SHA256SUMS" "$WORK/SHA256SUMS.sig" \
    || { log "the release's SHA256SUMS is not signed with spikehog's key"; return 3; }
  (cd "$WORK" && sha256_check "$name" SHA256SUMS) || { log "$name does not match the release's SHA256SUMS"; return 2; }
  tar -xzf "$WORK/$name" -C "$WORK" || { log "could not unpack $name"; return 2; }
  for f in bin/spikehog bin/spikehog-dns bin/spikehog-panel VERSION; do
    [ -f "$WORK/spikehog/$f" ] || { log "the archive has no spikehog/$f"; return 2; }
  done
  [ "$(cat "$WORK/spikehog/VERSION")" = "$1" ] || { log "the archive is not release $1"; return 2; }
}

# stage <from dir> [link]: puts FILES found there next to the installed ones, as <file>.new. A full disk stops
# here, with nothing replaced. link: hard links, which need no space, for the copy keep_previous made. A file
# that was not replaced is left out: GNU mv refuses to rename a file onto a hard link of itself.
stage() {
  unstage
  mkdir -p "$DIR/bin" || return 1
  for f in $FILES; do
    [ -f "$1/$f" ] || continue
    if [ "${2:-}" = link ] && cmp -s "$1/$f" "$DIR/$f"; then continue; fi
    if [ "${2:-}" != link ] || ! ln "$1/$f" "$DIR/$f.new" 2> /dev/null; then
      cp "$1/$f" "$DIR/$f.new" || return 1
    fi
    case $f in bin/*) mode=755 ;; *) mode=644 ;; esac
    chmod "$mode" "$DIR/$f.new" || return 1
  done
}

unstage() {
  for f in $FILES; do rm -f "${DIR:?}/${f:?}.new"; done
}

# commit: each staged file is renamed into place, so a running program keeps its file.
commit() {
  for f in $FILES; do
    [ ! -f "$DIR/$f.new" ] || mv -f "$DIR/$f.new" "$DIR/$f" || return 1
  done
}

# keep <file> <copy>: a hard link when it can be: every file here is replaced by a rename, never written to.
keep() {
  [ ! -f "$1" ] || ln "$1" "$2" 2> /dev/null || cp -p "$1" "$2"
}

# drop_previous: removes the kept release, complete or not.
drop_previous() {
  rm -rf "${PREVIOUS:?}" "${PREVIOUS:?}.new"
}

# keep_previous: the installed release, for a rollback. previous/ appears only once it is complete.
keep_previous() {
  drop_previous
  mkdir -p "$PREVIOUS.new/bin" "$PREVIOUS.new/jobs" || return 1
  for f in $FILES; do
    keep "$DIR/$f" "$PREVIOUS.new/$f" || return 1
  done
  keep "$DIR/config/config.yml" "$PREVIOUS.new/config.yml" || return 1
  if [ -n "$JOBS" ]; then
    for f in "$JOBS"/spikehog-*.service "$JOBS"/spikehog-*.path "$JOBS"/io.github.appstead.spikehog.*.plist; do
      [ ! -f "$f" ] || cp -p "$f" "$PREVIOUS.new/jobs/${f##*/}" || return 1
    done
  fi
  mv "$PREVIOUS.new" "$PREVIOUS"
}

# same_job <a> <b>: the two job files say the same; plutil and an editor write the same job differently.
same_job() {
  if [ "$OS" = Darwin ]; then
    a=$(plutil -convert xml1 -o - "$1" 2> /dev/null) && b=$(plutil -convert xml1 -o - "$2" 2> /dev/null) && [ "$a" = "$b" ]
  else
    cmp -s "$1" "$2"
  fi
}

# keep_panel_env <installed job> <new job>: the panel's port, host names and HTTPS address are the user's.
keep_panel_env() {
  e=$(plutil -extract EnvironmentVariables xml1 -o - "$1" 2> /dev/null) || return 0
  plutil -replace EnvironmentVariables -xml "$e" "$2"
}

# install_jobs <dir> [complete]: installs the units or launchd jobs there that differ from the installed ones.
# complete: the files are final, so the installed panel job's settings are not carried over.
install_jobs() {
  CHANGED=''
  [ -n "$JOBS" ] && [ -d "$1" ] || return 0
  for f in "$1"/*; do
    [ -f "$f" ] || continue
    n=${f##*/}
    cp "$f" "$STATE/job" && chmod 644 "$STATE/job" || return 1
    if [ "$n" = "$PANEL_LABEL.plist" ] && [ "${2:-}" != complete ] && [ -f "$JOBS/$n" ]; then
      keep_panel_env "$JOBS/$n" "$STATE/job" || return 1
    fi
    if [ -f "$JOBS/$n" ] && same_job "$STATE/job" "$JOBS/$n"; then continue; fi
    if ! cp "$STATE/job" "$JOBS/$n.new" 2> /dev/null; then
      # before 0.5.0 the update unit could not write here; the services run on with the definitions they have
      log "could not write $JOBS/$n: run the installer once to update the services' definitions"
      [ -z "$CHANGED" ] && break
      return 1
    fi
    chmod 644 "$JOBS/$n.new" && mv -f "$JOBS/$n.new" "$JOBS/$n" || return 1
    CHANGED="$CHANGED $n"
  done
  rm -f "${STATE:?}/job"
}

# upgrade_config <release dir>: the changes an older config.yml needs, made by that release's own installer.
upgrade_config() {
  [ "$INSTALLER" != 1 ] && [ -f "$1/install.sh" ] && [ -f "$DIR/config/config.yml" ] || return 0
  (
    # both are read by install.sh, which defines upgrade_lists and upgrade_doh
    # shellcheck disable=SC2034
    SPIKEHOG_INSTALL_SOURCED=1 SPIKEHOG_DIR=$DIR
    # shellcheck source=/dev/null
    . "$1/install.sh"
    # shellcheck disable=SC2034
    SUDO=''
    upgrade_lists "$DIR/config/config.yml" && upgrade_doh "$DIR/config/config.yml"
  ) > /dev/null 2>&1 || log "config/config.yml was not checked for this release's changes"
}

# reload_job <label>: starts a launchd job again, from its file when that changed or the job is not loaded.
reload_job() {
  if launchctl print "system/$1" > /dev/null 2>&1; then
    case $CHANGED in
      *"$1.plist"*) ;;
      *) launchctl kickstart -k "system/$1"; return ;;
    esac
    launchctl bootout "system/$1"
    # bootout returns before the job has ended, and bootstrap fails until it has
    n=0
    while launchctl print "system/$1" > /dev/null 2>&1; do
      [ "$n" -lt 30 ] || return 1
      sleep 1
      n=$((n + 1))
    done
  fi
  launchctl enable "system/$1"
  launchctl bootstrap system "$JOBS/$1.plist"
}

# restart: the DNS server and the panel. The update job, which may be running this script, is left alone.
restart() {
  if [ "$OS" = Darwin ]; then
    reload_job "$DNS_LABEL" && reload_job "$PANEL_LABEL"
  else
    [ -z "$CHANGED" ] || systemctl daemon-reload || return 1
    # UNIT_NAMES is split on purpose: two unit names
    # shellcheck disable=SC2086
    systemctl restart $UNIT_NAMES
  fi
}

# open_firewall: macOS's application firewall may tie its permission to the program that was replaced. Whether
# it does is not confirmed; adding the programs again changes nothing otherwise.
open_firewall() {
  [ "$OS" = Darwin ] && [ -n "$FIREWALL" ] || return 0
  for f in spikehog spikehog-panel; do
    if ! "$FIREWALL" --add "$DIR/bin/$f" > /dev/null 2>&1 || ! "$FIREWALL" --unblockapp "$DIR/bin/$f" > /dev/null 2>&1; then
      log "could not add bin/$f to the macOS firewall's list"
    fi
  done
}

# panel_listen: the panel's SPIKEHOG_PANEL_LISTEN from its service, for its health check; :8080 without one.
panel_listen() {
  if [ "$OS" = Darwin ]; then
    # a failed plutil prints its error on stdout
    l=$(plutil -extract EnvironmentVariables.SPIKEHOG_PANEL_LISTEN raw -o - "$JOBS/$PANEL_LABEL.plist" 2> /dev/null) || l=''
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

# roll_back <version> <from> <reason>: puts the kept release back.
roll_back() {
  if stage "$PREVIOUS" link && commit && restore_config && install_jobs "$PREVIOUS/jobs" complete && open_firewall \
    && restart && healthy; then
    end_update
    drop_previous
    status rolled_back "$1" "$2" "$3"
    return "$ROLLED_BACK"
  fi
  # previous/ stays for a hand; without the marker the next start does not try again by itself
  end_update
  log "$2 did not come up either; see the services' logs"
  status failed "$1" "$2" rollback_failed
  return "$ROLLBACK_FAILED"
}

end_update() { rm -f "${APPLYING:?}"; }

# restore_config: a failure is not one of the rollback: the upgraded config.yml works with the older release too.
restore_config() {
  [ -f "$PREVIOUS/config.yml" ] || return 0
  cmp -s "$PREVIOUS/config.yml" "$DIR/config/config.yml" && return 0
  if ! cp "$PREVIOUS/config.yml" "$DIR/config/config.yml.new" \
    || ! mv -f "$DIR/config/config.yml.new" "$DIR/config/config.yml"; then
    log "could not put config/config.yml back; the upgraded one stays"
  fi
}

# apply_release <release dir> <version> <from>: installs an unpacked, checked release, or puts the installed one
# back. The services run until everything is in place, then restart once.
apply_release() {
  # a marker left here means previous/ is the last whole release: what is installed now may be a mix
  if [ ! -f "$APPLYING" ] && ! keep_previous; then
    log "could not keep the installed release"
    status failed "$2" "$3" no_backup
    return "$UNCHANGED"
  fi
  status installing "$2" "$3" ''
  if ! stage "$1"; then
    unstage
    log "could not copy $2 into $DIR (is the disk full?); nothing was changed"
    status failed "$2" "$3" no_space
    [ -f "$APPLYING" ] || drop_previous
    return "$UNCHANGED"
  fi
  if ! printf '%s %s\n' "$2" "$3" > "$APPLYING"; then
    unstage
    end_update
    status failed "$2" "$3" no_space
    return "$UNCHANGED"
  fi
  # a power cut must not leave a renamed file without its contents
  sync
  complete=''
  [ "$INSTALLER" != 1 ] || complete=complete
  upgrade_config "$1"
  if commit && install_jobs "$1/$JOB_FILES" "$complete" && open_firewall && restart && healthy; then
    sync
    end_update
    drop_previous
    log "$2 is installed and running"
    status 'done' "$2" "$3" ''
    return 0
  fi

  log "$2 did not come up; putting $3 back"
  roll_back "$2" "$3" unhealthy
}

# recover: an update that was cut short (a power cut) left a mix of two releases; put the kept one back.
recover() {
  [ -f "$APPLYING" ] || return 0
  read -r v from < "$APPLYING" || true
  if ! is_version "${v:-}" || ! is_version "${from:-}"; then v=0.0.0 from=0.0.0; fi
  if [ ! -f "$PREVIOUS/VERSION" ]; then
    end_update
    return 0
  fi
  log "the update to $v was cut short; putting $from back"
  roll_back "$v" "$from" interrupted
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
    3) status failed "$v" "$from" bad_signature; return 0 ;;
    *) status failed "$v" "$from" bad_archive; return 0 ;;
  esac

  sh "$WORK/spikehog/bin/spikehog-update" apply "$WORK/spikehog" "$v" "$from"
  case $? in
    0 | "$ROLLED_BACK" | "$ROLLBACK_FAILED" | "$UNCHANGED") return 0 ;;
  esac
  log "the updater of $v stopped with an error"
  if [ -f "$APPLYING" ]; then
    recover
  else
    status failed "$v" "$from" bad_archive
  fi
}

main() {
  [ "$(id -u)" -eq 0 ] || [ -n "${SPIKEHOG_UPDATE_DIR:-}" ] || { log "runs as root"; exit 1; }
  umask 022
  mkdir -p "$STATE" && chmod 755 "$STATE" || exit 1
  if [ "${1:-}" = apply ]; then
    [ $# -eq 4 ] && [ -f "$2/VERSION" ] || { log "usage: spikehog-update apply <release> <version> <from>"; exit 2; }
    apply_release "$2" "$3" "$4"
    exit
  fi
  recover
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
[ "${SPIKEHOG_UPDATE_SOURCED:-0}" = 1 ] || main "$@"
