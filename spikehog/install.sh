#!/bin/sh
# spikehog installer — runs spikehog on a Linux machine in your home network (Raspberry Pi, mini-PC,
# old laptop, NAS): in Docker, or natively as two systemd services where there is no Docker.
# On macOS it hands over to macos/install.sh, which runs spikehog natively.
#
#   curl -fsSL https://raw.githubusercontent.com/appstead/spikehog/main/spikehog/install.sh | sh
#   sh /opt/spikehog/install.sh uninstall [--purge]
#
# Environment overrides:
#   SPIKEHOG_VERSION  release to install: its files and its image  (default 0.5.0)
#   SPIKEHOG_DIR    install directory              (default /opt/spikehog; for the copy an install keeps, its own)
#   SPIKEHOG_IMAGE  container image                (default ghcr.io/appstead/spikehog:$SPIKEHOG_VERSION)
#   SPIKEHOG_NATIVE=1  install natively (systemd services, no Docker); 0: Docker. Default: the way spikehog
#                      is installed here already, else Docker when it is installed, else native (it asks)
#   SPIKEHOG_ARCHIVE   native install from this local release archive instead of downloading it
#   SPIKEHOG_REF    git ref to fetch files from    (default spikehog-v$SPIKEHOG_VERSION)
#   SPIKEHOG_SRC    local spikehog/ folder to copy files from instead of downloading
#   SPIKEHOG_YES=1  answer "yes" to every question (non-interactive)
#   SPIKEHOG_ALLOW_PUBLIC=1  install even when this machine's address is not a home-network one
#   SPIKEHOG_FORCE=1  skip the "Linux only" check and use Docker on macOS too (testing only)

set -eu

SPIKEHOG_VERSION=${SPIKEHOG_VERSION:-0.5.0}

# own_dir <script>: the directory of the copy save_installer left in a Docker install, so it acts on that install
# and not on /opt/spikehog. The .env line tells it from a source checkout.
own_dir() {
  [ -f "$1" ] || return 0
  own=$(cd "$(dirname "$1")" 2> /dev/null && pwd) || return 0
  if [ -f "$own/install.sh" ] && grep -q '^SPIKEHOG_IMAGE=' "$own/.env" 2> /dev/null; then echo "$own"; fi
}
[ -n "${SPIKEHOG_DIR:-}" ] || SPIKEHOG_DIR=$(own_dir "$0")
SPIKEHOG_DIR=${SPIKEHOG_DIR:-/opt/spikehog}
SPIKEHOG_IMAGE=${SPIKEHOG_IMAGE:-ghcr.io/appstead/spikehog:$SPIKEHOG_VERSION}
SPIKEHOG_REF=${SPIKEHOG_REF:-spikehog-v$SPIKEHOG_VERSION}
SPIKEHOG_SRC=${SPIKEHOG_SRC:-}
SPIKEHOG_YES=${SPIKEHOG_YES:-0}
SPIKEHOG_ALLOW_PUBLIC=${SPIKEHOG_ALLOW_PUBLIC:-0}
SPIKEHOG_FORCE=${SPIKEHOG_FORCE:-0}
SPIKEHOG_NATIVE=${SPIKEHOG_NATIVE:-}
SPIKEHOG_ARCHIVE=${SPIKEHOG_ARCHIVE:-}
RAW_BASE="https://raw.githubusercontent.com/appstead/spikehog/${SPIKEHOG_REF}/spikehog"
RELEASES=https://github.com/appstead/spikehog/releases/download
# what uninstall renames docker-compose.yml to: the install is gone, and --purge can still find the data volume
REMOVED_COMPOSE=docker-compose.yml.removed
RESOLVED_DROPIN=/etc/systemd/resolved.conf.d/spikehog.conf
# The native install: the binaries' and the units' paths (spikehog/layout, spikehog/linux) are fixed.
NATIVE_DIR=/opt/spikehog
SERVICE_USER=spikehog
UNITS=/etc/systemd/system
UNIT_NAMES='spikehog-dns.service spikehog-panel.service'
# the updater the panel starts (spikehog/update.sh): it runs as root, so its state lives outside data/
UPDATE_UNITS='spikehog-update.path spikehog-update.service'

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

# /dev/tty can exist without a terminal behind it (ssh without -t), so try to open it.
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

have() { command -v "$1" > /dev/null 2>&1; }

case $SPIKEHOG_VERSION in
  '' | *[!0-9A-Za-z.-]*) die "SPIKEHOG_VERSION '$SPIKEHOG_VERSION' is not a version (like 0.2.0)" ;;
esac

# ---------- privileges

# ROOT: for system changes (systemd-resolved). SUDO: for docker and the install
# directory — left empty when the user can already use docker and write there.
ROOT=''
if [ "$(id -u)" -ne 0 ]; then
  have sudo && ROOT='sudo'
fi
SUDO=$ROOT
if [ -n "$ROOT" ] && docker info > /dev/null 2>&1; then
  parent=$SPIKEHOG_DIR
  while [ ! -e "$parent" ]; do parent=$(dirname "$parent"); done
  [ -w "$parent" ] && SUDO=''
fi
need_root() {
  [ "$(id -u)" -eq 0 ] || [ -n "$ROOT" ] || die "$1 needs root: rerun as root, or install sudo"
}

# ---------- checks

check_platform() {
  os=$(uname -s)
  if [ "$os" != Linux ]; then
    if [ "$SPIKEHOG_FORCE" = 1 ]; then
      warn "$os is not supported for real use: Docker runs in a VM there, so every device shows up as one IP. Continuing (SPIKEHOG_FORCE=1)."
    else
      die "spikehog runs on a Linux host (Raspberry Pi, mini-PC, NAS, server) or on macOS. On $os Docker runs inside a VM, which hides each device's IP; use SPIKEHOG_FORCE=1 only to try it out."
    fi
  fi

  arch=$(uname -m)
  case $arch in
    x86_64|amd64|aarch64|arm64|armv7l|armv6l) ok "architecture $arch" ;;
    *) die "architecture $arch is not supported (amd64, arm64, armv7 and armv6 are)" ;;
  esac
}

# compose_v1_too_old <version>: docker-compose v1 before 1.27 rejects a compose file without "version:".
compose_v1_too_old() {
  major=${1%%.*}
  rest=${1#*.}
  minor=${rest%%.*}
  case $major$minor in '' | *[!0-9]*) return 1 ;; esac
  [ "$major" -eq 1 ] && [ "$minor" -lt 27 ]
}

COMPOSE=''
# docker_usable: Docker is installed and its daemon answers.
docker_usable() { have docker && $SUDO docker info > /dev/null 2>&1; }

# find_compose: sets COMPOSE to the v2 plugin or a docker-compose binary; returns 1 when there is none.
find_compose() {
  if $SUDO docker compose version > /dev/null 2>&1; then
    COMPOSE="${SUDO:+$SUDO }docker compose"
  elif have docker-compose; then
    COMPOSE="${SUDO:+$SUDO }docker-compose"
  else
    return 1
  fi
}

check_docker() {
  have docker || die "Docker is not installed. Install it with:  curl -fsSL https://get.docker.com | sh   then rerun this script."
  docker_usable || die "Docker is installed but not running (try: $SUDO systemctl start docker)"
  find_compose || die "Docker Compose is missing. Install the compose plugin (package docker-compose-plugin) and rerun."
  case $COMPOSE in
    *docker-compose)
      v=$(docker-compose version --short 2> /dev/null || true)
      if compose_v1_too_old "$v"; then
        die "docker-compose $v is too old for spikehog (1.27 or newer is needed). Install the compose plugin (package docker-compose-plugin) and rerun."
      fi
      [ -n "$v" ] || warn "could not read docker-compose's version; spikehog needs 1.27 or newer"
      ;;
  esac
  ok "Docker $($SUDO docker version --format '{{.Server.Version}}' 2>/dev/null || echo '?') with $(echo "$COMPOSE" | sed 's/^sudo //')"
}

# listeners <port>: "process-name address" lines of the programs listening on the port. The name is
# "unknown" when it cannot be read (ss/netstat need root to show other users' processes).
# Returns 2 when there is no ss or netstat, or it failed, so nothing could be checked.
listeners() {
  if have ss; then
    out=$($ROOT ss -Hlnptu "sport = :$1" 2> /dev/null) || out=$(ss -Hlnptu "sport = :$1" 2> /dev/null) || return 2
    printf '%s\n' "$out" | awk 'NF {
      proc=$0; sub(/.*users:\(\("/, "", proc); sub(/".*/, "", proc);
      if (proc == $0) proc="unknown"; print proc, $5 }' | sort -u
  elif have netstat; then
    out=$($ROOT netstat -lnptu 2> /dev/null) || out=$(netstat -lnptu 2> /dev/null) || return 2
    printf '%s\n' "$out" | awk -v p=":$1" 'substr($4, length($4) - length(p) + 1) == p {
      n=split($NF, a, "/"); print (n > 1 ? a[2] : "unknown"), $4 }' | sort -u
  else
    return 2
  fi
}

# systemd-resolved's stubs listen on 127.0.0.53 and 127.0.0.54 — recognisable
# by address even when the process name is hidden.
is_resolved_stub() { # is_resolved_stub "<name> <address>"
  case $1 in
    systemd-resolve*) return 0 ;;
    *' 127.0.0.53:53'|*' 127.0.0.53%'*|*' 127.0.0.54:53'|*' 127.0.0.54%'*) return 0 ;;
  esac
  return 1
}

container_running() { $SUDO docker ps --format '{{.Names}}' 2> /dev/null | grep -qx "$1"; }

# service_running <container>: spikehog's DNS (spikehog) or panel (spikehog-panel) runs, in either mode.
service_running() {
  if [ "$MODE" = native ]; then
    case $1 in spikehog) unit=spikehog-dns ;; *) unit=$1 ;; esac
    systemctl is-active --quiet "$unit.service" 2> /dev/null
  else
    container_running "$1"
  fi
}

NEED_RESOLVED=0
# check_port <port> <container> <label>: dies naming the holder when a program other than spikehog
# holds the port. An owner the tools cannot see counts as spikehog's while <container> runs.
check_port() {
  if ! found=$(listeners "$1"); then
    warn "could not check port $1 (no working ss or netstat); if another program holds it, the $3 will not start"
    return 0
  fi
  others=''; unknown=''; ours=0
  while IFS= read -r l; do
    [ -n "$l" ] || continue
    case $l in spikehog*|blocky*) ours=1; continue ;; esac
    if [ "$1" = 53 ] && is_resolved_stub "$l"; then NEED_RESOLVED=1; continue; fi
    case $l in
      'unknown '*)
        if service_running "$2"; then ours=1; continue; fi
        unknown="$unknown${unknown:+, }${l#unknown }" ;;
      *) others="$others${others:+, }$l" ;;
    esac
  done <<EOF
$found
EOF
  [ -z "$others" ] || die "port $1 is in use by: $others — the $3 needs it. Stop that program and rerun."
  [ -z "$unknown" ] || die "port $1 is in use ($unknown), owner unknown — the $3 needs it. Find the program with:  sudo ss -lnptu 'sport = :$1'   stop it and rerun."
  if [ "$NEED_RESOLVED" = 1 ] && [ "$1" = 53 ]; then return 0; fi
  if [ "$ours" = 1 ]; then ok "port $1 is spikehog's own (reinstall)"; else ok "port $1 is free"; fi
}

check_ports() {
  check_port 53 spikehog "DNS server"
  # a native panel can be moved (systemctl edit spikehog-panel); under Docker it listens on 8080
  if [ "$MODE" = native ]; then
    check_port "$(panel_port)" spikehog-panel "web panel"
  else
    check_port 8080 spikehog-panel "web panel"
  fi
  [ "$NEED_RESOLVED" = 1 ] || return 0
  info "systemd-resolved holds port 53 with its local stub (127.0.0.53)."
  echo "   spikehog needs that port. The fix: turn the stub off and point this machine's"
  echo "   own DNS at the upstream servers systemd-resolved already knows (uninstalling spikehog undoes it)."
  ask "Turn off the systemd-resolved stub listener?" || die "port 53 is busy; free it and rerun"
  need_root "changing systemd-resolved"
}

# Runs only after the image is pulled, so a failed pull leaves the host's DNS untouched.
free_port53_from_resolved() {
  $ROOT mkdir -p "$(dirname "$RESOLVED_DROPIN")"
  printf '# added by spikehog install.sh\n[Resolve]\nDNSStubListener=no\n' | $ROOT tee "$RESOLVED_DROPIN" > /dev/null
  if [ -L /etc/resolv.conf ] || [ -f /etc/resolv.conf ]; then
    $ROOT cp -P /etc/resolv.conf /etc/resolv.conf.spikehog-backup 2>/dev/null || true
  fi
  $ROOT ln -sf /run/systemd/resolve/resolv.conf /etc/resolv.conf
  $ROOT systemctl restart systemd-resolved
  ok "systemd-resolved stub turned off"
}

# ---------- network facts

# default_route: reads `ip -4 route show default`, prints "<gateway> <interface>" of the first
# route with a next hop ("-" for a missing part). Handles "default via", "default dev" and multipath.
default_route() {
  awk '{ g = ""; d = ""
    for (i = 1; i < NF; i++) { if ($i == "via" && g == "") g = $(i + 1); if ($i == "dev" && d == "") d = $(i + 1) }
    if (g != "" || d != "") { print (g == "" ? "-" : g), (d == "" ? "-" : d); exit } }'
}

# pick_lan_ip <gateway>: reads `ip -4 -o addr show dev <if>`, prints "<address> same|other|nogw":
# the interface's address on the gateway's subnet when there is one, else its first address.
pick_lan_ip() {
  awk -v gw="$1" '
    function num(a,  p) { split(a, p, "."); return ((p[1] * 256 + p[2]) * 256 + p[3]) * 256 + p[4] }
    { ip = ""; for (i = 1; i < NF; i++) if ($i == "inet") { split($(i + 1), c, "/"); ip = c[1]; len = c[2]; break }
      if (ip == "") next
      if (gw != "" && len != "") { s = 2 ^ (32 - len); if (int(num(ip) / s) == int(num(gw) / s)) { print ip, "same"; found = 1; exit } }
      if (first == "") first = ip }
    END { if (!found && first != "") print first, (gw == "" ? "nogw" : "other") }'
}

# RFC 1918 and the IPv6 unique-local range fc00::/7: addresses a home router hands out.
is_private_ip() {
  case $1 in
    10.*|192.168.*|172.1[6-9].*|172.2[0-9].*|172.3[01].*) return 0 ;;
    [fF][cCdD][0-9a-fA-F][0-9a-fA-F]:*) return 0 ;;
  esac
  return 1
}

LAN_IP=''
GATEWAY=''
detect_network() {
  subnet=''
  if have ip; then
    route=$(ip -4 route show default 2> /dev/null | default_route)
    gw=${route% *}; dev=${route#* }
    case $gw in -|'') ;; *[!0-9.]*) ;; *) GATEWAY=$gw ;; esac
    if [ -n "$route" ] && [ "$dev" != - ]; then
      picked=$(ip -4 -o addr show dev "$dev" scope global 2> /dev/null | pick_lan_ip "$GATEWAY")
      LAN_IP=${picked% *}; subnet=${picked#* }
    fi
    if [ -z "$LAN_IP" ]; then
      LAN_IP=$(ip -4 route get 1.1.1.1 2>/dev/null | awk '{for (i=1;i<NF;i++) if ($i=="src") {print $(i+1); exit}}')
    fi
  fi
  if [ -z "$LAN_IP" ] && have hostname; then
    LAN_IP=$(hostname -I 2>/dev/null | awk '{print $1}') || true
  fi
  if [ -z "$LAN_IP" ]; then
    warn "could not detect this machine's LAN address"
    return 0
  fi
  ok "this machine's address: $LAN_IP"
  case $subnet in
    other) warn "$LAN_IP is not on the router's subnet ($GATEWAY). If this machine uses a VPN, give the router this machine's address in the home network instead." ;;
    nogw) warn "the default route has no gateway (a VPN?): check that $LAN_IP is this machine's address in the home network." ;;
  esac
  is_private_ip "$LAN_IP" || confirm_public
}

confirm_public() {
  warn "$LAN_IP is not a home-network address (10.x, 172.16-31.x, 192.168.x, fc00::/7)."
  echo "   On a public address, anyone on the internet could use this machine's DNS (port 53) and reach the" >&2
  echo "   panel (port 8080) before its password is set. spikehog is meant for a home network behind a router." >&2
  if [ "$SPIKEHOG_ALLOW_PUBLIC" = 1 ]; then
    warn "continuing on a public address (SPIKEHOG_ALLOW_PUBLIC=1); firewall ports 53 and 8080 yourself"
    return 0
  fi
  have_tty || die "stopped: rerun with SPIKEHOG_ALLOW_PUBLIC=1 only if this machine is not reachable from the internet"
  ask_tty "Install on this address anyway?" || die "stopped; nothing was changed"
}

# ---------- files

# fetch <relative path> <destination>: the download goes to a temporary file first, so a failed or
# empty one never replaces or creates the destination.
fetch() {
  if [ -n "$SPIKEHOG_SRC" ]; then
    $SUDO cp "$SPIKEHOG_SRC/$1" "$2" || die "could not copy $SPIKEHOG_SRC/$1"
    return 0
  fi
  url="$RAW_BASE/$1"
  tmp=$($SUDO mktemp "$SPIKEHOG_DIR/.download.XXXXXX") || die "could not create a temporary file in $SPIKEHOG_DIR"
  if have curl; then
    $SUDO curl -fsSL --connect-timeout 15 --max-time 300 -o "$tmp" "$url" || { $SUDO rm -f "$tmp"; die "could not download $url"; }
  elif have wget; then
    $SUDO wget -q -T 30 -O "$tmp" "$url" || { $SUDO rm -f "$tmp"; die "could not download $url"; }
  else
    $SUDO rm -f "$tmp"
    die "need curl or wget to download files"
  fi
  $SUDO test -s "$tmp" || { $SUDO rm -f "$tmp"; die "downloaded an empty file from $url"; }
  $SUDO chmod 644 "$tmp"
  $SUDO mv -f "$tmp" "$2"
}

install_files() {
  info "installing spikehog $SPIKEHOG_VERSION into $SPIKEHOG_DIR"
  $SUDO mkdir -p "$SPIKEHOG_DIR/config"
  fetch docker-compose.yml "$SPIKEHOG_DIR/docker-compose.yml"
  $SUDO rm -f "${SPIKEHOG_DIR:?}/$REMOVED_COMPOSE"
  install_config
  save_installer

  tz=$(cat /etc/timezone 2>/dev/null || readlink /etc/localtime 2>/dev/null | sed 's|.*/zoneinfo/||' || true)
  write_env "${tz:-UTC}"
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

# switch_layout <config.yml>: a config kept from the other kind of install (Docker or native) names its paths:
# /app/... in the image, /opt/spikehog/... natively. Only a path is changed, never the end of a URL.
switch_layout() {
  if [ "$MODE" = native ]; then theirs=/app ours=$NATIVE_DIR; else theirs=$NATIVE_DIR ours=/app; fi
  path="(^|[[:space:]\"'=[,])$theirs/(config|data)(/|[[:space:]\"',]|\$|])"
  grep -Eq "$path" "$1" || return 0
  new=$(sed -E "s#$path#\1$ours/\2\3#g" "$1") || return 1
  save_config "$1" "$new" || return 1
  ok "config/config.yml: paths changed from $theirs to $ours"
}

# install_config: config.yml and the lists, never over the user's own on a reinstall.
install_config() {
  for f in config.yml allowlist.txt denylist.txt; do
    if [ -e "$SPIKEHOG_DIR/config/$f" ]; then
      ok "kept existing config/$f"
      if [ "$f" = config.yml ]; then
        switch_layout "$SPIKEHOG_DIR/config/$f" || die "could not update the paths in config/$f"
        upgrade_lists "$SPIKEHOG_DIR/config/$f" || die "could not update the lists in config/$f"
        upgrade_doh "$SPIKEHOG_DIR/config/$f" || die "could not add the doh list to config/$f"
      fi
      continue
    fi
    if [ "$MODE" = native ]; then
      $SUDO cp "$WORK/spikehog/config/$f" "$SPIKEHOG_DIR/config/$f" || die "could not copy config/$f"
    else
      fetch "config/$f" "$SPIKEHOG_DIR/config/$f"
    fi
    # Ask the router for device names (reverse DNS), so the log shows names, not just IPs.
    if [ "$f" = config.yml ] && [ -n "$GATEWAY" ]; then
      printf '\n# device names: asked from the router by reverse DNS\nclientLookup:\n  upstream: %s\n' "$GATEWAY" \
        | $SUDO tee -a "$SPIKEHOG_DIR/config/config.yml" > /dev/null
      ok "device names will be looked up at the router ($GATEWAY)"
    fi
  done
  $SUDO chmod 644 "$SPIKEHOG_DIR"/config/*
}

# write_env <tz>: SPIKEHOG_IMAGE comes from this install; every other line of an existing .env (TZ,
# SPIKEHOG_PANEL_HOSTS) is the user's and is kept, so a reinstall or an update does not undo it. <tz>, the
# detected time zone, is only for an .env without one.
write_env() {
  env_file="$SPIKEHOG_DIR/.env"
  kept=$($SUDO cat "$env_file" 2> /dev/null | grep -v -e '^SPIKEHOG_IMAGE=' -e '^TZ=' || true)
  tz=$($SUDO cat "$env_file" 2> /dev/null | sed -n 's/^TZ=//p' | tail -1)
  if [ -n "$tz" ] && [ "$tz" != "$1" ]; then ok "kept the time zone $tz from .env (this machine's: $1)"; fi
  { printf 'SPIKEHOG_IMAGE=%s\nTZ=%s\n' "$SPIKEHOG_IMAGE" "${tz:-$1}"; [ -z "$kept" ] || printf '%s\n' "$kept"; } \
    | $SUDO tee "$env_file" > /dev/null
}

# A copy in the install directory, so `uninstall` works after `curl | sh`, which leaves no file behind.
save_installer() {
  dest="$SPIKEHOG_DIR/install.sh"
  if [ -f "$0" ] && grep -q '^# spikehog installer' "$0" 2> /dev/null; then
    cmp -s "$0" "$dest" 2> /dev/null || $SUDO cp "$0" "$dest"
    $SUDO chmod 644 "$dest"
  else
    fetch install.sh "$dest"
  fi
}

pull_image() {
  cd "$SPIKEHOG_DIR"
  if [ -n "$SPIKEHOG_SRC" ] && $SUDO docker image inspect "$SPIKEHOG_IMAGE" > /dev/null 2>&1; then
    return 0
  fi
  info "pulling $SPIKEHOG_IMAGE"
  $COMPOSE pull || die "could not pull $SPIKEHOG_IMAGE; nothing else on this machine was changed. Check the internet connection and rerun."
}

start() {
  cd "$SPIKEHOG_DIR"
  info "starting spikehog"
  $COMPOSE up -d

  info "waiting for spikehog to answer (the first start downloads ~1M blocked domains)"
  wait_healthy spikehog "DNS server"
  wait_healthy spikehog-panel "web panel"
}

# wait_healthy <container> <label>: wait up to 3 minutes for the container's healthcheck.
wait_healthy() {
  i=0
  while [ $i -lt 60 ]; do
    status=$($SUDO docker inspect --format '{{if .State.Health}}{{.State.Health.Status}}{{else}}{{.State.Status}}{{end}}' "$1" 2>/dev/null || echo missing)
    case $status in
      healthy) ok "$2 is up"; return 0 ;;
      unhealthy|exited|dead|missing) break ;;
    esac
    sleep 3; i=$((i + 1))
  done
  warn "$2 ($1) did not report healthy (status: $status). Last log lines:"
  $SUDO docker logs --tail 20 "$1" >&2 || true
  exit 1
}

# The panel prints a one-time setup code until a password is set, and fails once one is (a reinstall).
SETUP_CODE=''
read_setup_code() {
  if [ "$MODE" = native ]; then
    code=$(as_service "$NATIVE_DIR/bin/spikehog-panel" setup-code 2> /dev/null | tr -d ' \r\n') || code=''
  else
    code=$($SUDO docker exec spikehog-panel /app/spikehog-panel setup-code 2> /dev/null | tr -d ' \r\n') || code=''
  fi
  case $code in
    '' | *[!A-Za-z0-9-]*) SETUP_CODE='' ;;
    *) SETUP_CODE=$code ;;
  esac
}

# CA_FINGERPRINT: the SHA-256 of the panel's own CA, to check when a device is told to trust it; empty when
# HTTPS is off or the panel has not made it yet
CA_FINGERPRINT=''
read_ca_fingerprint() {
  if [ "$MODE" = native ]; then
    fp=$(as_service "$NATIVE_DIR/bin/spikehog-panel" ca-fingerprint 2> /dev/null | tr -d ' \r\n') || fp=''
  else
    fp=$($SUDO docker exec spikehog-panel /app/spikehog-panel ca-fingerprint 2> /dev/null | tr -d ' \r\n') || fp=''
  fi
  case $fp in
    '' | *[!0-9A-F:]*) CA_FINGERPRINT='' ;;
    *) if [ ${#fp} -eq 95 ]; then CA_FINGERPRINT=$fp; else CA_FINGERPRINT=''; fi ;;
  esac
}

next_steps() {
  ip=${LAN_IP:-"<this machine's IP>"}
  port=8080
  [ "$MODE" != native ] || port=$(panel_port)
  case $ip in *:*) url_host="[$ip]" ;; *) url_host=$ip ;; esac
  cat <<EOF

${G}${B}spikehog is running.${N}

${B}Point your network at it${N} — in the router's DHCP settings set:
    Primary DNS:    ${B}${ip}${N}
    Secondary DNS:  leave empty (devices would use it at random and skip the blocking)
  TP-Link Archer:  Advanced → Network → DHCP Server → Primary DNS
  Also reserve ${ip} for this machine (TP-Link: Advanced → Network → DHCP Server →
  Address Reservation), so its address never changes.
  Devices pick up the new DNS when they reconnect to Wi-Fi.

${B}Check it${N} from any device on the network:
    nslookup ad.ar.doubleclick.net ${ip}     → 0.0.0.0 means blocked

EOF
  if [ -n "$SETUP_CODE" ]; then
    cat <<EOF
${B}Open the panel${N} and set its password:
    http://${url_host}:${port}
  It asks first for this one-time setup code:  ${B}${SETUP_CODE}${N}
  (it proves you can reach this machine; it stops working once the password is set)

EOF
  else
    cat <<EOF
${B}Open the panel${N}:
    http://${url_host}:${port}

EOF
  fi
  if [ -n "$CA_FINGERPRINT" ]; then
    cat <<EOF
${B}Safer over HTTPS${N}: https://${url_host}:8443
  spikehog signs it with a certificate of its own; Settings → HTTPS in the panel shows how to trust it on each
  device. Install it only if its SHA-256 fingerprint is:
    ${CA_FINGERPRINT}

EOF
  fi
  if [ "$MODE" = native ]; then
    cat <<EOF
${B}Manage${N}:
    ${NATIVE_DIR}/config/allowlist.txt, denylist.txt, config.yml (as root) — then: sudo systemctl restart spikehog-dns
    journalctl -u spikehog-dns -f        live log
    sudo -u ${SERVICE_USER} ${NATIVE_DIR}/bin/spikehog-panel reset-password    forgot the panel password
    sh ${NATIVE_DIR}/install.sh uninstall    remove (keeps config and data; --purge removes them too)
EOF
    return 0
  fi
  cat <<EOF
${B}Manage${N} (in ${SPIKEHOG_DIR}):
    config/allowlist.txt, config/denylist.txt, config/config.yml — then: docker compose restart
    docker compose logs -f        live log
    docker compose exec panel /app/spikehog-panel reset-password    forgot the panel password
    sh ${SPIKEHOG_DIR}/install.sh uninstall    remove (keeps config; --purge removes it too)
EOF
  [ "$SPIKEHOG_DIR" != /opt/spikehog ] || return 0
  cat <<EOF
    curl -fsSL https://raw.githubusercontent.com/appstead/spikehog/main/spikehog/install.sh | SPIKEHOG_DIR='${SPIKEHOG_DIR}' sh
                                  update: without SPIKEHOG_DIR it would go to /opt/spikehog
EOF
}

# ---------- choosing Docker or native

MODE=''
has_systemd() { [ -d /run/systemd/system ]; }

# installed_mode: how spikehog is installed here already (native or docker), or nothing.
installed_mode() {
  if [ -f "$UNITS/spikehog-dns.service" ] || [ -x "$NATIVE_DIR/bin/spikehog-dns" ]; then
    echo native
  elif [ -f "$SPIKEHOG_DIR/docker-compose.yml" ]; then
    echo docker
  fi
}

mode_words() { if [ "$1" = native ]; then echo "natively (systemd)"; else echo "with Docker"; fi; }

# choose_mode: sets MODE. Never mixes the two: one would hold port 53 against the other.
choose_mode() {
  installed=$(installed_mode)
  case $SPIKEHOG_NATIVE in
    1) MODE=native ;;
    0) MODE=docker ;;
    '') MODE=$installed ;;
    *) die "SPIKEHOG_NATIVE must be 1 (native) or 0 (Docker), not '$SPIKEHOG_NATIVE'" ;;
  esac
  if [ -n "$installed" ] && [ "$MODE" != "$installed" ]; then
    die "spikehog is installed here $(mode_words "$installed") already. Remove it first (sh $SPIKEHOG_DIR/install.sh uninstall; config is kept), then rerun."
  fi
  [ -z "$MODE" ] || return 0
  if have docker || ! has_systemd; then
    MODE=docker
    return 0
  fi
  info "Docker is not installed. spikehog can run without it, as two systemd services."
  ask "Install spikehog natively (no Docker)?" \
    || die "stopped. Install Docker (curl -fsSL https://get.docker.com | sh) and rerun, or rerun with SPIKEHOG_NATIVE=1."
  MODE=native
}

# ---------- native (systemd)

# linux_arch <uname -m>: the release archive's architecture; nothing when there is none.
linux_arch() {
  case $1 in
    x86_64 | amd64) echo amd64 ;;
    aarch64 | arm64) echo arm64 ;;
    armv7l) echo armv7 ;;
    armv6l) echo armv6 ;;
  esac
}

ARCH=''
check_native() {
  [ "$(uname -s)" = Linux ] || die "the native install is for Linux; on macOS run this script without SPIKEHOG_FORCE"
  [ "$SPIKEHOG_DIR" = "$NATIVE_DIR" ] || die "the native install lives in $NATIVE_DIR (SPIKEHOG_DIR is for Docker installs)"
  has_systemd || die "the native install needs systemd; on this system (OpenRC, BusyBox init) use Docker"
  need_root "the native install (a service account and systemd services)"
  have tar || die "need tar to unpack spikehog"
  have useradd || die "need useradd to create the service account $SERVICE_USER"
  ARCH=$(linux_arch "$(uname -m)")
  [ -n "$ARCH" ] || die "no native build for $(uname -m)"
  SUDO=$ROOT
  ok "native install (systemd), $ARCH"
}

# download <url> <file>: with curl or wget.
download() {
  if have curl; then
    curl -fsSL --connect-timeout 15 --max-time 600 -o "$2" "$1"
  elif have wget; then
    wget -q -T 30 -O "$2" "$1"
  else
    die "need curl or wget to download files"
  fi
}

# sum_line <name>: the line of one file in SHA256SUMS (on stdin), as `sha256sum -c` reads it.
sum_line() { awk -v n="$1" '$2 == n || $2 == "*" n'; }

WORK=''
cleanup_work() { [ -z "$WORK" ] || rm -rf "${WORK:?}"; }

# get_archive: unpacks the release into $WORK/spikehog, checked against the release's SHA256SUMS. The signature
# is not checked here: this script comes over the same HTTPS, so it could not vouch for the key either.
get_archive() {
  WORK=$(mktemp -d) || die "could not create a temporary directory"
  trap cleanup_work EXIT
  if [ -n "$SPIKEHOG_ARCHIVE" ]; then
    [ -f "$SPIKEHOG_ARCHIVE" ] || die "SPIKEHOG_ARCHIVE: no file $SPIKEHOG_ARCHIVE"
    cp "$SPIKEHOG_ARCHIVE" "$WORK/spikehog.tar.gz"
    ok "using $SPIKEHOG_ARCHIVE"
  else
    name=spikehog-$SPIKEHOG_VERSION-linux-$ARCH.tar.gz
    base=$RELEASES/spikehog-v$SPIKEHOG_VERSION
    info "downloading spikehog $SPIKEHOG_VERSION ($ARCH)"
    download "$base/$name" "$WORK/$name" || die "could not download $base/$name (native installs need spikehog 0.3.0 or newer)"
    download "$base/SHA256SUMS" "$WORK/SHA256SUMS" || die "could not download $base/SHA256SUMS"
    sum_line "$name" < "$WORK/SHA256SUMS" > "$WORK/sum"
    [ -s "$WORK/sum" ] || die "the release's SHA256SUMS has no line for $name"
    (cd "$WORK" && sha256sum -c sum > /dev/null 2>&1) || die "$name does not match the release's SHA256SUMS"
    ok "checksum verified"
    mv "$WORK/$name" "$WORK/spikehog.tar.gz"
  fi
  tar -xzf "$WORK/spikehog.tar.gz" -C "$WORK" || die "could not unpack the archive"
  for f in bin/spikehog bin/spikehog-dns bin/spikehog-panel systemd/spikehog-dns.service systemd/spikehog-panel.service VERSION; do
    [ -f "$WORK/spikehog/$f" ] || die "the archive is not a Linux release: no spikehog/$f"
  done
  SPIKEHOG_VERSION=$(cat "$WORK/spikehog/VERSION")
}

# nologin_shell: the system's "no login" shell, for the service account.
nologin_shell() {
  for sh in /usr/sbin/nologin /sbin/nologin /usr/bin/nologin; do
    [ ! -x "$sh" ] || { echo "$sh"; return 0; }
  done
  echo /bin/false
}

ensure_user() {
  if id "$SERVICE_USER" > /dev/null 2>&1; then
    ok "service account $SERVICE_USER exists"
    return 0
  fi
  info "creating the service account $SERVICE_USER"
  $ROOT useradd -r -U -M -d /nonexistent -s "$(nologin_shell)" -c "spikehog DNS blocker" "$SERVICE_USER" \
    || die "could not create the service account $SERVICE_USER"
}

# as_service <command...>: runs a command as the service account, which owns the data.
as_service() {
  if [ "$(id -u)" -eq 0 ] && have runuser; then
    runuser -u "$SERVICE_USER" -- "$@"
  else
    sudo -u "$SERVICE_USER" "$@"
  fi
}

# place <file in the archive> <mode> <destination>: copies next to the destination; commit_files renames everything
# placed at once, so a running program keeps its file and a full disk leaves the old release whole.
PLACED=''
place() {
  PLACED="$PLACED $3"
  $ROOT cp "$WORK/spikehog/$1" "$3.new" && $ROOT chmod "$2" "$3.new" && return 0
  # PLACED is split on purpose: the destinations have no spaces
  for d in $PLACED; do $ROOT rm -f "${d:?}.new"; done
  die "could not install $3 (is the disk full?); spikehog's services were not touched"
}

commit_files() {
  for d in $PLACED; do $ROOT mv -f "$d.new" "$d" || die "could not replace $d"; done
  PLACED=''
}

# prepare_native: directories, config and the saved installer; the running services are not touched.
prepare_native() {
  info "installing spikehog $SPIKEHOG_VERSION into $NATIVE_DIR"
  $ROOT mkdir -p "$NATIVE_DIR/bin" "$NATIVE_DIR/config" "$NATIVE_DIR/data"
  install_config
  save_installer
  $ROOT chmod 755 "$NATIVE_DIR" "$NATIVE_DIR/bin" "$NATIVE_DIR/config"
  $ROOT chown -R "$SERVICE_USER:$SERVICE_USER" "$NATIVE_DIR/data"
  $ROOT chmod 750 "$NATIVE_DIR/data"
  if [ -f "$WORK/spikehog/bin/spikehog-update" ]; then
    $ROOT mkdir -p "$NATIVE_DIR/update"
    $ROOT chmod 755 "$NATIVE_DIR/update"
  fi
}

# can_roll_back: a whole release is installed here, and the new one's updater can put it back.
can_roll_back() {
  [ -x "$NATIVE_DIR/bin/spikehog-dns" ] && [ -f "$NATIVE_DIR/VERSION" ] && [ -f "$UNITS/spikehog-dns.service" ] &&
    grep -q '^# Interface: spikehog-update apply ' "$WORK/spikehog/bin/spikehog-update" 2> /dev/null
}

# stop_updater: the panel's updater must not start while this script replaces the same files.
stop_updater() {
  [ "$(systemctl show --property=ActiveState --value spikehog-update.service 2> /dev/null)" != activating ] \
    || die "an update from the panel is running; wait until it has finished (Settings → Updates) and rerun"
  $ROOT systemctl stop spikehog-update.path 2> /dev/null || true
}

# replace_native: a reinstall, by the new release's own updater: it swaps the files while the services run,
# restarts them once, and puts the old release back when the new one does not come up.
replace_native() {
  from=$(cat "$NATIVE_DIR/VERSION")
  info "replacing spikehog $from; if $SPIKEHOG_VERSION does not come up, $from is put back"
  rc=0
  $ROOT env SPIKEHOG_UPDATE_DIR="$NATIVE_DIR" SPIKEHOG_UPDATE_JOBS="$UNITS" SPIKEHOG_UPDATE_INSTALLER=1 \
    sh "$WORK/spikehog/bin/spikehog-update" apply "$WORK/spikehog" "$SPIKEHOG_VERSION" "$from" || rc=$?
  [ "$rc" = 0 ] || start_updater
  case $rc in
    0) ok "spikehog $SPIKEHOG_VERSION is up" ;;
    10) die "spikehog $SPIKEHOG_VERSION did not come up; $from is back and running" ;;
    12) die "nothing was changed; spikehog $from still runs" ;;
    *) die "neither $SPIKEHOG_VERSION nor $from came up; see: journalctl -u spikehog-dns -u spikehog-panel (the old programs are in $NATIVE_DIR/update/previous)" ;;
  esac
}

# install_native: a first install, or a release from before 0.5.0, whose updater cannot do it.
install_native() {
  for b in spikehog spikehog-dns spikehog-panel; do
    place "bin/$b" 755 "$NATIVE_DIR/bin/$b"
  done
  # releases before 0.5.0 have no DHCP server
  [ ! -f "$WORK/spikehog/bin/spikehog-dhcp" ] || place bin/spikehog-dhcp 755 "$NATIVE_DIR/bin/spikehog-dhcp"
  install_updater
  place VERSION 644 "$NATIVE_DIR/VERSION"
  for u in $UNIT_NAMES; do place "systemd/$u" 644 "$UNITS/$u"; done
  commit_files
  $ROOT systemctl daemon-reload
}

enable_native() {
  # UNIT_NAMES is split on purpose: two unit names
  # shellcheck disable=SC2086
  $ROOT systemctl enable --quiet $UNIT_NAMES || die "could not enable the spikehog services"
}

start_native() {
  info "starting spikehog"
  # shellcheck disable=SC2086
  $ROOT systemctl restart $UNIT_NAMES || die "could not start spikehog; see: journalctl -u spikehog-dns -u spikehog-panel"
}

start_updater() {
  [ -f "$UNITS/spikehog-update.path" ] || return 0
  $ROOT systemctl enable --quiet --now spikehog-update.path || warn "updates from the panel are off: spikehog-update.path did not start"
}

# install_updater: spikehog-update and its units, so the panel can update spikehog without root of its own.
# An archive without them (an older release) leaves the panel showing the installer command instead.
install_updater() {
  [ -f "$WORK/spikehog/bin/spikehog-update" ] && [ -f "$WORK/spikehog/systemd/spikehog-update.path" ] || return 0
  place bin/spikehog-update 755 "$NATIVE_DIR/bin/spikehog-update"
  for u in $UPDATE_UNITS; do place "systemd/$u" 644 "$UNITS/$u"; done
}

# panel_port: the panel's port: 8080, or SPIKEHOG_PANEL_LISTEN's from `systemctl edit spikehog-panel`.
panel_port() {
  listen=$(systemctl show --property=Environment --value spikehog-panel.service 2> /dev/null \
    | tr ' ' '\n' | sed -n 's/^SPIKEHOG_PANEL_LISTEN=//p' | tail -1)
  port=${listen##*:}
  case $port in '' | *[!0-9]*) echo 8080 ;; *) echo "$port" ;; esac
}

# wait_native: up to 3 minutes for DNS (the first start downloads ~1M blocked domains) and the panel.
wait_native() {
  info "waiting for spikehog to answer (the first start downloads ~1M blocked domains)"
  i=0
  until "$NATIVE_DIR/bin/spikehog" healthcheck > /dev/null 2>&1; do
    i=$((i + 1))
    [ $i -lt 60 ] || { warn "the DNS server did not answer. Last log lines:"; $ROOT journalctl -u spikehog-dns -n 20 --no-pager >&2 || true; exit 1; }
    sleep 3
  done
  ok "DNS server is up"
  i=0
  until SPIKEHOG_PANEL_LISTEN=":$(panel_port)" "$NATIVE_DIR/bin/spikehog-panel" healthcheck > /dev/null 2>&1; do
    i=$((i + 1))
    [ $i -lt 20 ] || { warn "the web panel did not answer. Last log lines:"; $ROOT journalctl -u spikehog-panel -n 20 --no-pager >&2 || true; exit 1; }
    sleep 3
  done
  ok "web panel is up"
}

# uninstall_native <--purge or nothing>: the services and binaries; --purge also the account and
# `systemctl edit` overrides (the install directory goes in uninstall).
uninstall_native() {
  need_root "removing spikehog"
  SUDO=$ROOT
  SPIKEHOG_DIR=$NATIVE_DIR
  info "stopping spikehog"
  # shellcheck disable=SC2086
  $ROOT systemctl disable --now spikehog-update.path $UNIT_NAMES 2> /dev/null || true
  for u in $UNIT_NAMES $UPDATE_UNITS; do $ROOT rm -f "${UNITS:?}/${u:?}"; done
  $ROOT systemctl daemon-reload
  $ROOT rm -rf "${NATIVE_DIR:?}/bin" "${NATIVE_DIR:?}/update"
  [ "$1" = --purge ] || return 0
  for u in $UNIT_NAMES $UPDATE_UNITS; do $ROOT rm -rf "${UNITS:?}/${u:?}.d"; done
  if id "$SERVICE_USER" > /dev/null 2>&1; then
    $ROOT userdel "$SERVICE_USER" || warn "could not remove the service account $SERVICE_USER"
  fi
  if grep -q "^$SERVICE_USER:" /etc/group 2> /dev/null; then
    $ROOT groupdel "$SERVICE_USER" 2> /dev/null || true
  fi
}

# ---------- macOS

# macos_installer <args>: runs macos/install.sh from the same release, with this release's version.
macos_installer() {
  info "macOS: spikehog runs natively here (launchd services, no Docker)"
  dir=$(mktemp -d)
  if [ -n "$SPIKEHOG_SRC" ]; then
    cp "$SPIKEHOG_SRC/macos/install.sh" "$dir/install.sh" || die "could not copy $SPIKEHOG_SRC/macos/install.sh"
  else
    curl -fsSL --connect-timeout 15 --max-time 120 -o "$dir/install.sh" "$RAW_BASE/macos/install.sh" \
      || die "could not download $RAW_BASE/macos/install.sh"
  fi
  status=0
  SPIKEHOG_VERSION=$SPIKEHOG_VERSION SPIKEHOG_YES=$SPIKEHOG_YES SPIKEHOG_ALLOW_PUBLIC=$SPIKEHOG_ALLOW_PUBLIC \
    sh "$dir/install.sh" "$@" || status=$?
  rm -rf "$dir"
  exit "$status"
}

# ---------- uninstall

# uninstall_docker <compose file> <--purge or nothing>: the containers, with --purge the data volume too. The
# compose file is renamed: installed_mode takes it for an install, and would refuse a native one.
uninstall_docker() {
  if docker_usable && find_compose; then
    info "stopping spikehog"
    # without -f, Compose reads the user's docker-compose.override.yml too
    [ "$1" = docker-compose.yml ] || COMPOSE="$COMPOSE -f $1"
    if [ "$2" = --purge ]; then down='down --volumes'; else down=down; fi
    # down is split on purpose
    # shellcheck disable=SC2086
    (cd "$SPIKEHOG_DIR" && $COMPOSE $down) \
      || die "could not remove the containers (check: docker ps); nothing else was changed"
  else
    warn "Docker or Docker Compose is not available: skipping the containers (and the data volume)"
  fi
  [ "$1" = "$REMOVED_COMPOSE" ] || $SUDO mv -f "$SPIKEHOG_DIR/$1" "$SPIKEHOG_DIR/$REMOVED_COMPOSE"
}

uninstall() {
  purge=${1:-}
  native=0
  if [ "$(installed_mode)" = native ]; then
    native=1
    uninstall_native "$purge"
  elif [ -f "$SPIKEHOG_DIR/docker-compose.yml" ]; then
    uninstall_docker docker-compose.yml "$purge"
  elif [ "$purge" = --purge ] && [ -f "$SPIKEHOG_DIR/$REMOVED_COMPOSE" ]; then
    uninstall_docker "$REMOVED_COMPOSE" "$purge"
  elif [ "$purge" != --purge ] || [ ! -f "$SPIKEHOG_DIR/config/config.yml" ]; then
    die "spikehog is not installed in $SPIKEHOG_DIR; nothing was changed. For an install elsewhere: SPIKEHOG_DIR=<its directory> sh install.sh uninstall"
  fi
  if [ -f "$RESOLVED_DROPIN" ]; then
    info "turning the systemd-resolved stub listener back on"
    need_root "restoring systemd-resolved"
    $ROOT rm -f "$RESOLVED_DROPIN"
    if [ -e /etc/resolv.conf.spikehog-backup ] || [ -L /etc/resolv.conf.spikehog-backup ]; then
      $ROOT mv -f /etc/resolv.conf.spikehog-backup /etc/resolv.conf
    fi
    $ROOT systemctl restart systemd-resolved
  fi
  if [ "$purge" = --purge ]; then
    $SUDO rm -rf "${SPIKEHOG_DIR:?}"
    ok "removed $SPIKEHOG_DIR"
  elif [ "$native" = 1 ]; then
    ok "spikehog removed; config and data kept in $NATIVE_DIR (--purge removes them)"
  else
    ok "spikehog stopped; config kept in $SPIKEHOG_DIR/config"
  fi
  warn "remember to set the router's DHCP DNS back to automatic"
}

# ---------- main

# install_test.sh sources this file for its functions; it sets SPIKEHOG_INSTALL_SOURCED=1.
if [ "${SPIKEHOG_INSTALL_SOURCED:-0}" != 1 ]; then
  if [ "$(uname -s)" = Darwin ] && [ "$SPIKEHOG_FORCE" != 1 ]; then
    macos_installer "$@"
  fi
  case ${1:-install} in
    install)
      check_platform
      choose_mode
      if [ "$MODE" = native ]; then
        check_native
        detect_network
        check_ports
        get_archive
        ensure_user
        prepare_native
        if [ "$NEED_RESOLVED" = 1 ]; then free_port53_from_resolved; fi
        stop_updater
        if can_roll_back; then
          replace_native
          enable_native
        else
          install_native
          enable_native
          start_native
          wait_native
        fi
        start_updater
      else
        check_docker
        detect_network
        check_ports
        install_files
        pull_image
        if [ "$NEED_RESOLVED" = 1 ]; then free_port53_from_resolved; fi
        start
      fi
      read_setup_code
      read_ca_fingerprint
      next_steps
      ;;
    uninstall) uninstall "${2:-}" ;;
    *) die "usage: install.sh [install | uninstall [--purge]]" ;;
  esac
fi
