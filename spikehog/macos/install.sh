#!/bin/sh
# spikehog macOS installer — runs spikehog natively (no Docker) on a Mac that stays on in your home
# network (Mac mini, iMac, Mac Studio). spikehog/install.sh hands over to it on macOS.
#
#   curl -fsSL https://raw.githubusercontent.com/appstead/spikehog/main/spikehog/install.sh | sh
#   sh /opt/spikehog/install.sh uninstall [--purge]
#
# Environment overrides:
#   SPIKEHOG_VERSION     release to install (set by spikehog/install.sh)
#   SPIKEHOG_ARCHIVE     a local spikehog-<version>-darwin-<arch>.tar.gz to install instead of downloading
#   SPIKEHOG_PANEL_PORT  the web panel's port (default: the installed panel's, else 8080)
#   SPIKEHOG_YES=1       answer "yes" to every question (non-interactive)
#   SPIKEHOG_ALLOW_PUBLIC=1  install even when this Mac's address is not a home-network one

set -eu

SPIKEHOG_VERSION=${SPIKEHOG_VERSION:-}
SPIKEHOG_ARCHIVE=${SPIKEHOG_ARCHIVE:-}
SPIKEHOG_PANEL_PORT=${SPIKEHOG_PANEL_PORT:-}
SPIKEHOG_YES=${SPIKEHOG_YES:-0}
SPIKEHOG_ALLOW_PUBLIC=${SPIKEHOG_ALLOW_PUBLIC:-0}

# The binaries look for their files here (spikehog/layout), and the launchd jobs name these paths.
DIR=/opt/spikehog
LOGS=/Library/Logs/spikehog
DAEMONS=/Library/LaunchDaemons
DNS_LABEL=io.github.appstead.spikehog.dns
PANEL_LABEL=io.github.appstead.spikehog.panel
# the updater the panel starts (spikehog/update.sh): it runs as root, so its state and log live outside data/
UPDATE_LABEL=io.github.appstead.spikehog.update
SERVICE_USER=_spikehog
FIREWALL=/usr/libexec/ApplicationFirewall/socketfilterfw
RELEASES=https://github.com/appstead/spikehog/releases/download

# ---------- output helpers

if [ -t 1 ]; then
  B=$(printf '\033[1m'); G=$(printf '\033[32m'); Y=$(printf '\033[33m'); R=$(printf '\033[31m'); N=$(printf '\033[0m')
else
  B=''; G=''; Y=''; R=''; N=''
fi
info() { printf '%s==>%s %s\n' "$B" "$N" "$*"; }
ok()   { printf '%s ✓%s %s\n' "$G" "$N" "$*"; }
warn() { printf '%s !%s %s\n' "$Y" "$N" "$*" >&2; }
die()  { printf '%s ✗%s %s\n' "$R" "$N" "$*" >&2; exit 1; }

have_tty() { ( : < /dev/tty ) 2> /dev/null; }

# ask_tty "question" -> 0 for yes. Reads from the terminal, so it works under `curl | sh`.
ask_tty() {
  have_tty || return 1
  printf '%s?%s %s [y/N] ' "$B" "$N" "$1" > /dev/tty
  read -r answer < /dev/tty || return 1
  case $answer in [yY]|[yY][eE][sS]) return 0 ;; *) return 1 ;; esac
}

# ask "question" -> 0 for yes; SPIKEHOG_YES=1 answers yes.
ask() {
  [ "$SPIKEHOG_YES" = 1 ] && return 0
  if ! have_tty; then
    warn "$1 — no terminal to ask on; rerun with SPIKEHOG_YES=1 to accept"
    return 1
  fi
  ask_tty "$1"
}

SUDO=''
[ "$(id -u)" -eq 0 ] || SUDO=sudo

# ---------- pure helpers (install_test.sh covers them)

# mac_arch <uname -m>: the release archive's architecture.
mac_arch() {
  case $1 in
    arm64) echo arm64 ;;
    x86_64) echo amd64 ;;
    *) return 1 ;;
  esac
}

# default_route: reads `route -n get default`, prints "<gateway> <interface>" ("-" for a missing part).
default_route() {
  awk '$1 == "gateway:" { g = $2 } $1 == "interface:" { d = $2 }
    END { if (g != "" || d != "") print (g == "" ? "-" : g), (d == "" ? "-" : d) }'
}

# RFC 1918 and the IPv6 unique-local range fc00::/7: addresses a home router hands out.
is_private_ip() {
  case $1 in
    10.*|192.168.*|172.1[6-9].*|172.2[0-9].*|172.3[01].*) return 0 ;;
    [fF][cCdD][0-9a-fA-F][0-9a-fA-F]:*) return 0 ;;
  esac
  return 1
}

# holders <port>: reads `lsof -F cn` output, prints the name of each process serving that local port once,
# spikehog's own left out (a reinstall). lsof also lists clients of another machine's port ("a:51234->b:53").
holders() {
  awk -v port=":$1" '/^c/ { name = substr($0, 2) }
    /^n/ && !/->/ && substr($0, length($0) - length(port) + 1) == port && name !~ /^spikehog/ { print name }' | sort -u
}

# ac_value <key>: reads `pmset -g custom`, prints the key's value in the "AC Power" section.
ac_value() {
  awk -v key="$1" '/^[A-Za-z].*:$/ { ac = ($0 ~ /^AC Power/) } ac && $1 == key { print $2; exit }'
}

# free_id: reads `dscl . -list /Users UniqueID` and `/Groups PrimaryGroupID` output, prints the first id
# from 300 to 499 that neither a user nor a group has; macOS keeps that range for hidden service accounts.
free_id() {
  awk '{ used[$2] = 1 } END { for (i = 300; i < 500; i++) if (!(i in used)) { print i; exit } exit 1 }'
}

# ---------- checks

ARCH=''
check_platform() {
  [ "$(uname -s)" = Darwin ] || die "this installer is for macOS; on Linux run spikehog/install.sh"
  ARCH=$(mac_arch "$(uname -m)") || die "architecture $(uname -m) is not supported (Apple silicon and Intel are)"
  major=$(sw_vers -productVersion | cut -d. -f1)
  [ "$major" -ge 12 ] 2> /dev/null || die "macOS $(sw_vers -productVersion) is too old: spikehog needs macOS 12 or newer"
  ok "macOS $(sw_vers -productVersion), $ARCH"
}

need_sudo() {
  [ -z "$SUDO" ] && return 0
  info "spikehog installs system services, so it asks for your password once"
  sudo -v || die "could not get administrator rights"
}

LAN_IP=''
GATEWAY=''
detect_network() {
  route=$(route -n get default 2> /dev/null | default_route)
  gw=${route% *}
  dev=${route#* }
  case $gw in -|'') ;; *[!0-9.]*) ;; *) GATEWAY=$gw ;; esac
  [ -n "$route" ] && [ "$dev" != - ] && LAN_IP=$(ipconfig getifaddr "$dev" 2> /dev/null || true)
  if [ -z "$LAN_IP" ]; then
    warn "could not detect this Mac's LAN address"
    return 0
  fi
  ok "this Mac's address: $LAN_IP ($dev)"
  case $dev in
    utun*|ppp*|ipsec*) warn "the default route goes through $dev (a VPN?): give the router this Mac's home-network address instead" ;;
  esac
  is_private_ip "$LAN_IP" || confirm_public
}

confirm_public() {
  warn "$LAN_IP is not a home-network address (10.x, 172.16-31.x, 192.168.x, fc00::/7)."
  echo "   On a public address, anyone on the internet could use this Mac's DNS (port 53) and reach the" >&2
  echo "   panel before its password is set. spikehog is meant for a home network behind a router." >&2
  if [ "$SPIKEHOG_ALLOW_PUBLIC" = 1 ]; then
    warn "continuing on a public address (SPIKEHOG_ALLOW_PUBLIC=1)"
    return 0
  fi
  have_tty || die "stopped: rerun with SPIKEHOG_ALLOW_PUBLIC=1 only if this Mac is not reachable from the internet"
  ask_tty "Install on this address anyway?" || die "stopped; nothing was changed"
}

# A laptop leaves home and closes its lid; the whole network loses DNS with it.
check_laptop() {
  pmset -g batt 2> /dev/null | grep -q InternalBattery || return 0
  warn "this Mac has a battery: while it sleeps or is away from home, no device on the network can resolve names."
  echo "   spikehog is meant for a Mac that stays on at home (Mac mini, iMac, Mac Studio)." >&2
  ask "Install on this laptop anyway?" || die "stopped; nothing was changed"
}

check_ports() {
  dns=$($SUDO lsof -nP -F cn -iUDP:53 -iTCP:53 -sTCP:LISTEN 2> /dev/null | holders 53 || true)
  if [ -n "$dns" ]; then
    die "port 53 is already in use by: $(echo "$dns" | tr '\n' ' ')— spikehog must answer DNS on it.
   Internet Sharing (System Settings → General → Sharing), dnsmasq or Docker Desktop are the usual holders; stop it and rerun."
  fi
  panel=$($SUDO lsof -nP -F cn -iTCP:"$SPIKEHOG_PANEL_PORT" -sTCP:LISTEN 2> /dev/null | holders "$SPIKEHOG_PANEL_PORT" || true)
  if [ -n "$panel" ]; then
    die "port $SPIKEHOG_PANEL_PORT is already in use by: $(echo "$panel" | tr '\n' ' ')— rerun with SPIKEHOG_PANEL_PORT=8081 (or another free port) for the panel."
  fi
  ok "ports 53 and $SPIKEHOG_PANEL_PORT are free"
}

# ---------- the release archive

WORK=''
cleanup() { [ -z "$WORK" ] || rm -rf "${WORK:?}"; }

# get_archive: unpacks the release into $WORK/spikehog, checked against the release's SHA256SUMS.
get_archive() {
  WORK=$(mktemp -d)
  trap cleanup EXIT
  if [ -n "$SPIKEHOG_ARCHIVE" ]; then
    [ -f "$SPIKEHOG_ARCHIVE" ] || die "SPIKEHOG_ARCHIVE: no file $SPIKEHOG_ARCHIVE"
    cp "$SPIKEHOG_ARCHIVE" "$WORK/spikehog.tar.gz"
    ok "using $SPIKEHOG_ARCHIVE"
  else
    case $SPIKEHOG_VERSION in
      '') die "SPIKEHOG_VERSION is not set: install through spikehog/install.sh, which sets it" ;;
      *[!0-9A-Za-z.-]*) die "SPIKEHOG_VERSION '$SPIKEHOG_VERSION' is not a version (like 0.3.0)" ;;
    esac
    name=spikehog-$SPIKEHOG_VERSION-darwin-$ARCH.tar.gz
    base=$RELEASES/spikehog-v$SPIKEHOG_VERSION
    info "downloading spikehog $SPIKEHOG_VERSION for macOS ($ARCH)"
    curl -fsSL --connect-timeout 15 --max-time 600 -o "$WORK/$name" "$base/$name" || die "could not download $base/$name"
    curl -fsSL --connect-timeout 15 --max-time 60 -o "$WORK/SHA256SUMS" "$base/SHA256SUMS" || die "could not download $base/SHA256SUMS"
    (cd "$WORK" && grep " $name\$" SHA256SUMS | shasum -a 256 -c - > /dev/null) || die "$name does not match the release's SHA256SUMS"
    ok "checksum verified"
    mv "$WORK/$name" "$WORK/spikehog.tar.gz"
  fi
  tar -xzf "$WORK/spikehog.tar.gz" -C "$WORK" || die "could not unpack the archive"
  [ -x "$WORK/spikehog/bin/spikehog-dns" ] || die "the archive has no spikehog/bin/spikehog-dns"
  # a file a browser downloaded carries the quarantine flag, and Gatekeeper would stop launchd from running it
  xattr -dr com.apple.quarantine "$WORK/spikehog" 2> /dev/null || true
}

# ---------- the service account

ensure_user() {
  if dscl . -read "/Users/$SERVICE_USER" > /dev/null 2>&1; then
    ok "service account $SERVICE_USER exists"
    return 0
  fi
  id=$( { dscl . -list /Users UniqueID; dscl . -list /Groups PrimaryGroupID; } | free_id) \
    || die "no free id from 300 to 499 for the service account"
  info "creating the hidden service account $SERVICE_USER ($id)"
  if ! dscl . -read "/Groups/$SERVICE_USER" > /dev/null 2>&1; then
    $SUDO dscl . -create "/Groups/$SERVICE_USER" PrimaryGroupID "$id"
    $SUDO dscl . -create "/Groups/$SERVICE_USER" RealName "spikehog"
    $SUDO dscl . -create "/Groups/$SERVICE_USER" Password '*'
  fi
  gid=$(dscl . -read "/Groups/$SERVICE_USER" PrimaryGroupID | awk '{print $2}')
  $SUDO dscl . -create "/Users/$SERVICE_USER" UniqueID "$id"
  $SUDO dscl . -create "/Users/$SERVICE_USER" PrimaryGroupID "$gid"
  $SUDO dscl . -create "/Users/$SERVICE_USER" RealName "spikehog"
  $SUDO dscl . -create "/Users/$SERVICE_USER" UserShell /usr/bin/false
  $SUDO dscl . -create "/Users/$SERVICE_USER" NFSHomeDirectory /var/empty
  $SUDO dscl . -create "/Users/$SERVICE_USER" Password '*'
  $SUDO dscl . -create "/Users/$SERVICE_USER" IsHidden 1
}

# ---------- services

loaded() { $SUDO launchctl print "system/$1" > /dev/null 2>&1; }

# unload <label>: stops a job and waits until it is gone: bootout returns earlier, and bootstrap fails until then.
unload() {
  loaded "$1" || return 0
  info "stopping $1"
  $SUDO launchctl bootout "system/$1" || warn "launchctl could not stop $1 at once"
  i=0
  while loaded "$1"; do
    [ $i -lt 30 ] || return 1
    sleep 1; i=$((i + 1))
  done
}

stop_services() {
  for label in $UPDATE_LABEL $PANEL_LABEL $DNS_LABEL; do
    unload "$label" || warn "could not stop $label"
  done
}

# stop_updater: the panel's updater must not start while this script replaces the same files.
stop_updater() {
  if $SUDO launchctl print "system/$UPDATE_LABEL" 2> /dev/null | grep -q 'state = running'; then
    die "an update from the panel is running; wait until it has finished (Settings → Updates) and rerun"
  fi
  unload "$UPDATE_LABEL" || die "could not stop $UPDATE_LABEL; rerun in a minute"
}

# choose_panel_port <plist>: SPIKEHOG_PANEL_PORT as given, else the installed job's port, else 8080.
choose_panel_port() {
  if [ -z "$SPIKEHOG_PANEL_PORT" ] && [ -f "$1" ]; then
    listen=$(plutil -extract EnvironmentVariables.SPIKEHOG_PANEL_LISTEN raw -o - "$1" 2> /dev/null) || listen=''
    SPIKEHOG_PANEL_PORT=${listen##*:}
  fi
  SPIKEHOG_PANEL_PORT=${SPIKEHOG_PANEL_PORT:-8080}
  case $SPIKEHOG_PANEL_PORT in
    *[!0-9]* | 0* | ??????*) die "SPIKEHOG_PANEL_PORT '$SPIKEHOG_PANEL_PORT' is not a port number" ;;
  esac
  [ "$SPIKEHOG_PANEL_PORT" -le 65535 ] || die "SPIKEHOG_PANEL_PORT $SPIKEHOG_PANEL_PORT is not a port number"
}

# panel_job <installed plist> <new plist> <port>: gives the new job the installed one's environment
# (SPIKEHOG_PANEL_HOSTS, SPIKEHOG_PANEL_TLS_LISTEN and the user's other lines) and the panel's port. plutil takes
# each value as one argument, so no quoting can break it.
panel_job() {
  if [ -f "$1" ] && env=$(plutil -extract EnvironmentVariables xml1 -o - "$1" 2> /dev/null); then
    plutil -replace EnvironmentVariables -xml "$env" "$2" || return 1
  fi
  plutil -replace EnvironmentVariables.SPIKEHOG_PANEL_LISTEN -string ":$3" "$2"
}

# save_config <config.yml> <text>: replaces the file whole, so a full disk cannot cut it short; the one before
# stays as config.yml.bak.
save_config() {
  if printf '%s\n' "$2" | $SUDO tee "$1.new" > /dev/null && printf '%s\n' "$2" | cmp -s - "$1.new" &&
    $SUDO chmod 644 "$1.new" && $SUDO cp -p "$1" "$1.bak" && $SUDO mv -f "$1.new" "$1"; then
    return 0
  fi
  $SUDO rm -f "${1:?}.new"
  return 1
}

# upgrade_lists <config.yml>: an older config.yml named HaGeZi's domains-only lists, whose entries Blocky
# blocks without their subdomains; point it at the "*.domain" lists instead. Other lines are the user's.
upgrade_lists() {
  grep -Eq 'dns-blocklists@latest/wildcard/[a-z0-9.-]+-onlydomains\.txt' "$1" || return 0
  new=$(sed -E 's#(dns-blocklists@latest/wildcard/[a-z0-9.-]+)-onlydomains\.txt#\1.txt#g' "$1") || return 1
  save_config "$1" "$new" || return 1
  ok "config/config.yml: the HaGeZi lists now block subdomains too"
}

# upgrade_doh <config.yml>: a config.yml from before 0.4 has no doh list group (encrypted DNS servers a device
# could go around spikehog with). Add it and give it to kids devices where the file still has the stock lines.
upgrade_doh() {
  grep -q '^    doh:' "$1" && return 0
  if ! grep -q '^      - https://cdn.jsdelivr.net/gh/hagezi/dns-blocklists@latest/wildcard/nsfw.txt$' "$1" ||
    ! grep -q '^    spikehog-kids:$' "$1"; then
    warn "config/config.yml: no doh list group, so kids devices can use encrypted DNS of their own (README: Bypass protection)"
    return 0
  fi
  new=$(awk '
    kids && !/^      - / { print "      - doh"; kids = 0 }
    { print }
    /^    spikehog-kids:$/ { kids = 1 }
    /^      - https:\/\/cdn\.jsdelivr\.net\/gh\/hagezi\/dns-blocklists@latest\/wildcard\/nsfw\.txt$/ && !added {
      print "    # encrypted DNS servers (DoH, DoT) a device could use to go around spikehog; kids devices always,"
      print "    # everyone else when the panel'"'"'s setting \"Блокувати обхід DNS\" is on"
      print "    doh:"
      print "      - https://cdn.jsdelivr.net/gh/hagezi/dns-blocklists@latest/wildcard/doh.txt"
      added = 1
    }
    END { if (kids) print "      - doh" }
  ' "$1") || return 1
  save_config "$1" "$new" || return 1
  ok "config/config.yml: kids devices are now blocked from encrypted DNS servers (doh list)"
}

# place <file in the archive> <mode> <destination>: copies next to the destination; commit_files renames everything
# placed at once, so a running program keeps its file and a full disk leaves the old release whole.
PLACED=''
place() {
  PLACED="$PLACED $3"
  $SUDO install -m "$2" -o root -g wheel "$WORK/spikehog/$1" "$3.new" && return 0
  # PLACED is split on purpose: the destinations have no spaces
  for d in $PLACED; do $SUDO rm -f "${d:?}.new"; done
  die "could not install $3 (is the disk full?); spikehog's services were not touched"
}

commit_files() {
  for d in $PLACED; do $SUDO mv -f "$d.new" "$d" || die "could not replace $d"; done
  PLACED=''
}

# prepare_files: directories, config, the saved installer and the panel's job (still in $WORK); the running
# services are not touched.
prepare_files() {
  version=$(cat "$WORK/spikehog/VERSION" 2> /dev/null || echo "$SPIKEHOG_VERSION")
  info "installing spikehog $version into $DIR"
  $SUDO mkdir -p "$DIR/bin" "$DIR/config" "$DIR/data" "$LOGS"

  # never overwrite the user's own config on a reinstall
  for f in config.yml allowlist.txt denylist.txt; do
    if [ -e "$DIR/config/$f" ]; then
      ok "kept existing config/$f"
      if [ "$f" = config.yml ]; then
        upgrade_lists "$DIR/config/$f" || die "could not update the lists in config/$f"
        upgrade_doh "$DIR/config/$f" || die "could not add the doh list to config/$f"
      fi
      continue
    fi
    place "config/$f" 644 "$DIR/config/$f"
    commit_files
    # Ask the router for device names (reverse DNS), so the log shows names, not just IPs.
    if [ "$f" = config.yml ] && [ -n "$GATEWAY" ]; then
      printf '\n# device names: asked from the router by reverse DNS\nclientLookup:\n  upstream: %s\n' "$GATEWAY" \
        | $SUDO tee -a "$DIR/config/config.yml" > /dev/null
      ok "device names will be looked up at the router ($GATEWAY)"
    fi
  done

  # the services read the config and own their data; nothing else of theirs is writable
  $SUDO chown root:wheel "$DIR" "$DIR/bin" "$DIR/config"
  $SUDO chmod 755 "$DIR" "$DIR/bin" "$DIR/config"
  $SUDO chown -R "$SERVICE_USER:$SERVICE_USER" "$DIR/data" "$LOGS"
  $SUDO chmod 750 "$DIR/data"
  $SUDO chmod 755 "$LOGS"
  if [ -f "$WORK/spikehog/bin/spikehog-update" ]; then
    $SUDO mkdir -p "$DIR/update"
    $SUDO chown root:wheel "$DIR/update"
    $SUDO chmod 755 "$DIR/update"
  fi
  place install.sh 644 "$DIR/install.sh"
  commit_files
  panel_job "$DAEMONS/$PANEL_LABEL.plist" "$WORK/spikehog/launchd/$PANEL_LABEL.plist" "$SPIKEHOG_PANEL_PORT" \
    || die "could not set the panel's port in its launchd job"
}

# can_roll_back: a whole release is installed here, and the new one's updater can put it back.
can_roll_back() {
  [ -x "$DIR/bin/spikehog-dns" ] && [ -f "$DIR/VERSION" ] && [ -f "$DAEMONS/$DNS_LABEL.plist" ] &&
    grep -q '^# Interface: spikehog-update apply ' "$WORK/spikehog/bin/spikehog-update" 2> /dev/null
}

# replace_release: a reinstall, by the new release's own updater: it swaps the files while the services run,
# restarts them once, and puts the old release back when the new one does not come up.
replace_release() {
  from=$(cat "$DIR/VERSION")
  info "replacing spikehog $from; if $version does not come up, $from is put back"
  rc=0
  $SUDO env SPIKEHOG_UPDATE_DIR="$DIR" SPIKEHOG_UPDATE_JOBS="$DAEMONS" SPIKEHOG_UPDATE_FIREWALL="$FIREWALL" \
    SPIKEHOG_UPDATE_INSTALLER=1 \
    sh "$WORK/spikehog/bin/spikehog-update" apply "$WORK/spikehog" "$version" "$from" || rc=$?
  [ "$rc" = 0 ] || start_updater
  case $rc in
    0) ok "spikehog $version is up" ;;
    10) die "spikehog $version did not come up; $from is back and running" ;;
    12) die "nothing was changed; spikehog $from still runs" ;;
    *) die "neither $version nor $from came up; see $LOGS (the old programs are in $DIR/update/previous)" ;;
  esac
}

# install_files: a first install, or a release from before 0.5.0, whose updater cannot do it.
install_files() {
  for f in spikehog spikehog-dns spikehog-panel; do
    place "bin/$f" 755 "$DIR/bin/$f"
  done
  # an archive without the updater (an older release) leaves the panel showing the installer command
  if [ -f "$WORK/spikehog/bin/spikehog-update" ] && [ -f "$WORK/spikehog/launchd/$UPDATE_LABEL.plist" ]; then
    place bin/spikehog-update 755 "$DIR/bin/spikehog-update"
    place "launchd/$UPDATE_LABEL.plist" 644 "$DAEMONS/$UPDATE_LABEL.plist"
  fi
  printf '%s\n' "$version" > "$WORK/spikehog/VERSION"
  place VERSION 644 "$DIR/VERSION"
  for label in $DNS_LABEL $PANEL_LABEL; do
    place "launchd/$label.plist" 644 "$DAEMONS/$label.plist"
  done
  commit_files
}

start_services() {
  info "starting spikehog"
  for label in $DNS_LABEL $PANEL_LABEL; do
    $SUDO launchctl enable "system/$label"
    $SUDO launchctl bootstrap system "$DAEMONS/$label.plist" || die "launchd did not start $label; see $LOGS"
  done
}

start_updater() {
  [ -f "$DAEMONS/$UPDATE_LABEL.plist" ] || return 0
  $SUDO launchctl enable "system/$UPDATE_LABEL"
  $SUDO launchctl bootstrap system "$DAEMONS/$UPDATE_LABEL.plist" \
    || warn "updates from the panel are off: launchd did not load $UPDATE_LABEL"
}

# The application firewall asks about, or blocks, unsigned programs that accept connections.
open_firewall() {
  $FIREWALL --getglobalstate 2> /dev/null | grep -q 'enabled' || return 0
  info "letting the DNS server and the panel through the macOS firewall"
  for f in spikehog spikehog-panel; do
    $SUDO $FIREWALL --add "$DIR/bin/$f" > /dev/null
    $SUDO $FIREWALL --unblockapp "$DIR/bin/$f" > /dev/null
  done
  if $FIREWALL --getblockall 2> /dev/null | grep -q 'enabled'; then
    warn "the firewall blocks all incoming connections: turn that off, or no device can use spikehog"
  fi
}

# A sleeping Mac answers no DNS. The previous values are kept for uninstall.
keep_awake() {
  sleep_ac=$(pmset -g custom 2> /dev/null | ac_value sleep)
  restart=$(pmset -g custom 2> /dev/null | ac_value autorestart)
  [ "$sleep_ac" = 0 ] && [ "${restart:-1}" = 1 ] && { ok "the Mac does not sleep on power and restarts after a power cut"; return 0; }
  if ! ask "Keep this Mac awake while on power, and start it again after a power cut? (DNS stops while it sleeps)"; then
    warn "the Mac may sleep: devices lose DNS until it wakes. System Settings → Energy → Prevent automatic sleeping"
    return 0
  fi
  [ -e "$DIR/.pmset-backup" ] || printf 'sleep=%s\nautorestart=%s\n' "$sleep_ac" "$restart" | $SUDO tee "$DIR/.pmset-backup" > /dev/null
  $SUDO pmset -c sleep 0
  [ -z "$restart" ] || $SUDO pmset -a autorestart 1
  ok "the Mac stays awake on power"
}

# wait_healthy: up to 3 minutes for DNS (the first start downloads ~1M blocked domains) and the panel.
wait_healthy() {
  info "waiting for spikehog to answer (the first start downloads ~1M blocked domains)"
  i=0
  until "$DIR/bin/spikehog" healthcheck > /dev/null 2>&1; do
    i=$((i + 1))
    [ $i -lt 60 ] || { warn "the DNS server did not answer. Last log lines:"; tail -20 "$LOGS/dns.log" >&2 || true; exit 1; }
    sleep 3
  done
  ok "DNS server is up"
  i=0
  until SPIKEHOG_PANEL_LISTEN=":$SPIKEHOG_PANEL_PORT" "$DIR/bin/spikehog-panel" healthcheck > /dev/null 2>&1; do
    i=$((i + 1))
    [ $i -lt 20 ] || { warn "the web panel did not answer. Last log lines:"; tail -20 "$LOGS/panel.log" >&2 || true; exit 1; }
    sleep 3
  done
  ok "web panel is up"
}

# The panel prints a one-time setup code until a password is set, and fails once one is (a reinstall).
SETUP_CODE=''
read_setup_code() {
  code=$(sudo -u "$SERVICE_USER" "$DIR/bin/spikehog-panel" setup-code 2> /dev/null | tr -d ' \r\n') || code=''
  case $code in
    '' | *[!A-Za-z0-9-]*) SETUP_CODE='' ;;
    *) SETUP_CODE=$code ;;
  esac
}

# CA_FINGERPRINT: the SHA-256 of the panel's own CA, to check when a device is told to trust it; empty when
# HTTPS is off or the panel has not made it yet
CA_FINGERPRINT=''
read_ca_fingerprint() {
  fp=$(sudo -u "$SERVICE_USER" "$DIR/bin/spikehog-panel" ca-fingerprint 2> /dev/null | tr -d ' \r\n') || fp=''
  case $fp in
    '' | *[!0-9A-F:]*) CA_FINGERPRINT='' ;;
    *) if [ ${#fp} -eq 95 ]; then CA_FINGERPRINT=$fp; else CA_FINGERPRINT=''; fi ;;
  esac
}

next_steps() {
  ip=${LAN_IP:-"<this Mac's IP>"}
  cat <<EOF

${G}${B}spikehog is running.${N}

${B}Point your network at it${N} — in the router's DHCP settings set:
    Primary DNS:    ${B}${ip}${N}
    Secondary DNS:  leave empty (devices would use it at random and skip the blocking)
  Also reserve ${ip} for this Mac in the router (DHCP address reservation), so its address never changes.
  Devices pick up the new DNS when they reconnect to Wi-Fi.

${B}Check it${N} from any device on the network:
    nslookup ad.ar.doubleclick.net ${ip}     → 0.0.0.0 means blocked

EOF
  if [ -n "$SETUP_CODE" ]; then
    cat <<EOF
${B}Open the panel${N} and set its password:
    http://${ip}:${SPIKEHOG_PANEL_PORT}
  It asks first for this one-time setup code:  ${B}${SETUP_CODE}${N}
  (it proves you can reach this Mac; it stops working once the password is set)

EOF
  else
    cat <<EOF
${B}Open the panel${N}:
    http://${ip}:${SPIKEHOG_PANEL_PORT}

EOF
  fi
  if [ -n "$CA_FINGERPRINT" ]; then
    cat <<EOF
${B}Safer over HTTPS${N}: https://${ip}:8443
  spikehog signs it with a certificate of its own; Settings → HTTPS in the panel shows how to trust it on each
  device. Install it only if its SHA-256 fingerprint is:
    ${CA_FINGERPRINT}

EOF
  fi
  cat <<EOF
${B}Manage${N}:
    ${DIR}/config/allowlist.txt, denylist.txt, config.yml (sudo to edit) — then:
      sudo launchctl kickstart -k system/${DNS_LABEL}
    tail -f ${LOGS}/dns.log        live log
    sudo -u ${SERVICE_USER} ${DIR}/bin/spikehog-panel reset-password    forgot the panel password
    sh ${DIR}/install.sh uninstall    remove (keeps config and data; --purge removes them too)
EOF
}

# ---------- uninstall

uninstall() {
  purge=${1:-}
  need_sudo
  stop_services
  for label in $DNS_LABEL $PANEL_LABEL $UPDATE_LABEL; do
    $SUDO rm -f "$DAEMONS/$label.plist"
  done
  if $FIREWALL --getglobalstate 2> /dev/null | grep -q 'enabled'; then
    for f in spikehog spikehog-panel; do
      $SUDO $FIREWALL --remove "$DIR/bin/$f" > /dev/null 2>&1 || true
    done
  fi
  if [ -f "$DIR/.pmset-backup" ]; then
    sleep_ac=$(sed -n 's/^sleep=//p' "$DIR/.pmset-backup")
    restart=$(sed -n 's/^autorestart=//p' "$DIR/.pmset-backup")
    [ -z "$sleep_ac" ] || $SUDO pmset -c sleep "$sleep_ac"
    [ -z "$restart" ] || $SUDO pmset -a autorestart "$restart"
    $SUDO rm -f "$DIR/.pmset-backup"
    ok "restored the Mac's sleep settings"
  fi
  $SUDO rm -rf "${DIR:?}/bin" "${DIR:?}/update"
  if [ "$purge" = --purge ]; then
    $SUDO rm -rf "${DIR:?}" "${LOGS:?}"
    dscl . -read "/Users/$SERVICE_USER" > /dev/null 2>&1 && $SUDO dscl . -delete "/Users/$SERVICE_USER"
    dscl . -read "/Groups/$SERVICE_USER" > /dev/null 2>&1 && $SUDO dscl . -delete "/Groups/$SERVICE_USER"
    ok "removed $DIR, $LOGS and the $SERVICE_USER account"
  else
    ok "spikehog removed; config and data kept in $DIR"
  fi
  warn "remember to set the router's DHCP DNS back to automatic"
}

# ---------- main

# install_test.sh sources this file for its functions; it sets SPIKEHOG_INSTALL_SOURCED=1.
if [ "${SPIKEHOG_INSTALL_SOURCED:-0}" != 1 ]; then
  case ${1:-install} in
    install)
      check_platform
      choose_panel_port "$DAEMONS/$PANEL_LABEL.plist"
      need_sudo
      detect_network
      check_laptop
      check_ports
      get_archive
      ensure_user
      prepare_files
      stop_updater
      if can_roll_back; then
        replace_release
        open_firewall
        keep_awake
      else
        install_files
        stop_services
        start_services
        open_firewall
        keep_awake
        wait_healthy
      fi
      start_updater
      read_setup_code
      read_ca_fingerprint
      next_steps
      ;;
    uninstall) uninstall "${2:-}" ;;
    *) die "usage: install.sh [install | uninstall [--purge]]" ;;
  esac
fi
