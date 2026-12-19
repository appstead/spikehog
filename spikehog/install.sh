#!/bin/sh
# spikehog installer — runs spikehog in Docker on a Linux machine in your home network
# (Raspberry Pi, mini-PC, old laptop, NAS). On macOS it hands over to macos/install.sh, which runs
# spikehog natively.
#
#   curl -fsSL https://raw.githubusercontent.com/appstead/spikehog/main/spikehog/install.sh | sh
#   sh /opt/spikehog/install.sh uninstall [--purge]
#
# Environment overrides:
#   SPIKEHOG_VERSION  release to install: its files and its image  (default 0.2.1)
#   SPIKEHOG_DIR    install directory              (default /opt/spikehog)
#   SPIKEHOG_IMAGE  container image                (default ghcr.io/appstead/spikehog:$SPIKEHOG_VERSION)
#   SPIKEHOG_REF    git ref to fetch files from    (default spikehog-v$SPIKEHOG_VERSION)
#   SPIKEHOG_SRC    local spikehog/ folder to copy files from instead of downloading
#   SPIKEHOG_YES=1  answer "yes" to every question (non-interactive)
#   SPIKEHOG_ALLOW_PUBLIC=1  install even when this machine's address is not a home-network one
#   SPIKEHOG_FORCE=1  skip the "Linux only" check and use Docker on macOS too (testing only)

set -eu

SPIKEHOG_VERSION=${SPIKEHOG_VERSION:-0.2.1}
SPIKEHOG_DIR=${SPIKEHOG_DIR:-/opt/spikehog}
SPIKEHOG_IMAGE=${SPIKEHOG_IMAGE:-ghcr.io/appstead/spikehog:$SPIKEHOG_VERSION}
SPIKEHOG_REF=${SPIKEHOG_REF:-spikehog-v$SPIKEHOG_VERSION}
SPIKEHOG_SRC=${SPIKEHOG_SRC:-}
SPIKEHOG_YES=${SPIKEHOG_YES:-0}
SPIKEHOG_ALLOW_PUBLIC=${SPIKEHOG_ALLOW_PUBLIC:-0}
SPIKEHOG_FORCE=${SPIKEHOG_FORCE:-0}
RAW_BASE="https://raw.githubusercontent.com/appstead/spikehog/${SPIKEHOG_REF}/spikehog"
RESOLVED_DROPIN=/etc/systemd/resolved.conf.d/spikehog.conf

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
        if container_running "$2"; then ours=1; continue; fi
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
  check_port 8080 spikehog-panel "web panel"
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
  install_config
  save_installer

  tz=$(cat /etc/timezone 2>/dev/null || readlink /etc/localtime 2>/dev/null | sed 's|.*/zoneinfo/||' || true)
  write_env "${tz:-UTC}"
}

# install_config: config.yml and the lists, never over the user's own on a reinstall.
install_config() {
  for f in config.yml allowlist.txt denylist.txt; do
    if [ -e "$SPIKEHOG_DIR/config/$f" ]; then
      ok "kept existing config/$f"
      continue
    fi
    fetch "config/$f" "$SPIKEHOG_DIR/config/$f"
    # Ask the router for device names (reverse DNS), so the log shows names, not just IPs.
    if [ "$f" = config.yml ] && [ -n "$GATEWAY" ]; then
      printf '\n# device names: asked from the router by reverse DNS\nclientLookup:\n  upstream: %s\n' "$GATEWAY" \
        | $SUDO tee -a "$SPIKEHOG_DIR/config/config.yml" > /dev/null
      ok "device names will be looked up at the router ($GATEWAY)"
    fi
  done
  $SUDO chmod 644 "$SPIKEHOG_DIR"/config/*
}

# write_env <tz>: SPIKEHOG_IMAGE and TZ come from this install; every other line of an existing .env (such
# as SPIKEHOG_PANEL_HOSTS) is the user's and is kept, so a reinstall or an update does not undo it.
write_env() {
  env_file="$SPIKEHOG_DIR/.env"
  kept=$($SUDO cat "$env_file" 2> /dev/null | grep -v -e '^SPIKEHOG_IMAGE=' -e '^TZ=' || true)
  { printf 'SPIKEHOG_IMAGE=%s\nTZ=%s\n' "$SPIKEHOG_IMAGE" "$1"; [ -z "$kept" ] || printf '%s\n' "$kept"; } \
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
  code=$($SUDO docker exec spikehog-panel /app/spikehog-panel setup-code 2> /dev/null | tr -d ' \r\n') || code=''
  case $code in
    '' | *[!A-Za-z0-9-]*) SETUP_CODE='' ;;
    *) SETUP_CODE=$code ;;
  esac
}

next_steps() {
  ip=${LAN_IP:-"<this machine's IP>"}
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
    http://${url_host}:8080
  It asks first for this one-time setup code:  ${B}${SETUP_CODE}${N}
  (it proves you can reach this machine; it stops working once the password is set)

EOF
  else
    cat <<EOF
${B}Open the panel${N}:
    http://${url_host}:8080

EOF
  fi
  cat <<EOF
${B}Manage${N} (in ${SPIKEHOG_DIR}):
    config/allowlist.txt, config/denylist.txt, config/config.yml — then: docker compose restart
    docker compose logs -f        live log
    docker compose exec panel /app/spikehog-panel reset-password    forgot the panel password
    sh ${SPIKEHOG_DIR}/install.sh uninstall    remove (keeps config; --purge removes it too)
EOF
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

uninstall() {
  purge=${1:-}
  if [ -f "$SPIKEHOG_DIR/docker-compose.yml" ]; then
    if docker_usable && find_compose; then
      info "stopping spikehog"
      if [ "$purge" = --purge ]; then
        (cd "$SPIKEHOG_DIR" && $COMPOSE down --volumes) || warn "could not remove the containers; check: docker ps"
      else
        (cd "$SPIKEHOG_DIR" && $COMPOSE down) || warn "could not stop the containers; check: docker ps"
      fi
    else
      warn "Docker or Docker Compose is not available: skipping the containers (and the data volume)"
    fi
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
    $SUDO rm -rf "$SPIKEHOG_DIR"
    ok "removed $SPIKEHOG_DIR"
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
      check_docker
      detect_network
      check_ports
      install_files
      pull_image
      if [ "$NEED_RESOLVED" = 1 ]; then free_port53_from_resolved; fi
      start
      read_setup_code
      next_steps
      ;;
    uninstall) uninstall "${2:-}" ;;
    *) die "usage: install.sh [install | uninstall [--purge]]" ;;
  esac
fi
