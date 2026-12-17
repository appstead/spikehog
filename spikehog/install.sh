#!/bin/sh
# spikehog installer — runs spikehog in Docker on any Linux machine
# (Raspberry Pi, mini-PC, old laptop, NAS, VPS).
#
#   curl -fsSL https://raw.githubusercontent.com/appstead/spikehog/main/spikehog/install.sh | sh
#   curl -fsSL https://raw.githubusercontent.com/appstead/spikehog/main/spikehog/install.sh | sh -s uninstall [--purge]
#
# Environment overrides:
#   SPIKEHOG_DIR    install directory              (default /opt/spikehog)
#   SPIKEHOG_IMAGE  container image                (default ghcr.io/appstead/spikehog:latest)
#   SPIKEHOG_REF    git ref to fetch files from    (default main)
#   SPIKEHOG_SRC    local spikehog/ folder to copy files from instead of downloading
#   SPIKEHOG_YES=1  answer "yes" to every question (non-interactive)
#   SPIKEHOG_FORCE=1  skip the "Linux only" check (testing only)

set -eu

SPIKEHOG_DIR=${SPIKEHOG_DIR:-/opt/spikehog}
SPIKEHOG_IMAGE=${SPIKEHOG_IMAGE:-ghcr.io/appstead/spikehog:latest}
SPIKEHOG_REF=${SPIKEHOG_REF:-main}
SPIKEHOG_SRC=${SPIKEHOG_SRC:-}
SPIKEHOG_YES=${SPIKEHOG_YES:-0}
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

# ask "question" -> 0 for yes. Reads from the terminal, so it works under `curl | sh`.
ask() {
  [ "$SPIKEHOG_YES" = 1 ] && return 0
  if [ ! -r /dev/tty ]; then
    warn "$1 — no terminal to ask on; rerun with SPIKEHOG_YES=1 to accept"
    return 1
  fi
  printf '%s?%s %s [y/N] ' "$B" "$N" "$1" > /dev/tty
  read -r answer < /dev/tty || return 1
  case $answer in [yY]|[yY][eE][sS]) return 0 ;; *) return 1 ;; esac
}

have() { command -v "$1" > /dev/null 2>&1; }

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
      die "spikehog runs on a Linux host (Raspberry Pi, mini-PC, NAS, server). On $os Docker runs inside a VM, which hides each device's IP; use SPIKEHOG_FORCE=1 only to try it out."
    fi
  fi

  arch=$(uname -m)
  case $arch in
    x86_64|amd64|aarch64|arm64|armv7l|armv6l) ok "architecture $arch" ;;
    *) die "architecture $arch is not supported (amd64, arm64, armv7 and armv6 are)" ;;
  esac
}

COMPOSE=''
check_docker() {
  have docker || die "Docker is not installed. Install it with:  curl -fsSL https://get.docker.com | sh   then rerun this script."
  $SUDO docker info > /dev/null 2>&1 || die "Docker is installed but not running (try: $SUDO systemctl start docker)"
  if $SUDO docker compose version > /dev/null 2>&1; then
    COMPOSE="${SUDO:+$SUDO }docker compose"
  elif have docker-compose; then
    COMPOSE="${SUDO:+$SUDO }docker-compose"
  else
    die "Docker Compose is missing. Install the compose plugin (package docker-compose-plugin) and rerun."
  fi
  ok "Docker $($SUDO docker version --format '{{.Server.Version}}' 2>/dev/null || echo '?') with $(echo "$COMPOSE" | sed 's/^sudo //')"
}

# Who is listening on port 53? Prints "process-name address" lines; the name is
# "unknown" when it cannot be read (ss/netstat need root to show other users' processes).
port53_listeners() {
  if have ss; then
    $ROOT ss -Hlnptu 'sport = :53' 2>/dev/null | awk '{
      proc=$0; sub(/.*users:\(\("/, "", proc); sub(/".*/, "", proc);
      if (proc == $0) proc="unknown"; print proc, $5 }' | sort -u
  elif have netstat; then
    $ROOT netstat -lnptu 2>/dev/null | awk '$4 ~ /:53$/ { n=split($NF, p, "/"); print (n>1 ? p[2] : "unknown"), $4 }' | sort -u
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

free_port53_from_resolved() {
  info "systemd-resolved holds port 53 with its local stub (127.0.0.53)."
  echo "   spikehog needs that port. The fix: turn the stub off and point this machine's"
  echo "   own DNS at the upstream servers systemd-resolved already knows (uninstalling spikehog undoes it)."
  ask "Turn off the systemd-resolved stub listener?" || die "port 53 is busy; free it and rerun"
  need_root "changing systemd-resolved"
  $ROOT mkdir -p "$(dirname "$RESOLVED_DROPIN")"
  printf '# added by spikehog install.sh\n[Resolve]\nDNSStubListener=no\n' | $ROOT tee "$RESOLVED_DROPIN" > /dev/null
  if [ -L /etc/resolv.conf ] || [ -f /etc/resolv.conf ]; then
    $ROOT cp -P /etc/resolv.conf /etc/resolv.conf.spikehog-backup 2>/dev/null || true
  fi
  $ROOT ln -sf /run/systemd/resolve/resolv.conf /etc/resolv.conf
  $ROOT systemctl restart systemd-resolved
  ok "systemd-resolved stub turned off"
}

check_port53() {
  # spikehog itself (a reinstall) is fine
  listeners=$(port53_listeners | grep -v '^spikehog ' || true)
  if [ -z "$listeners" ]; then ok "port 53 is free"; return; fi

  others=''
  resolved=0
  while IFS= read -r l; do
    if is_resolved_stub "$l"; then resolved=1; else others="$others${others:+, }$l"; fi
  done <<EOF
$listeners
EOF
  if [ -n "$others" ]; then
    die "port 53 is in use by: $others — another DNS server (Pi-hole, AdGuard Home, dnsmasq?) is probably running. Stop it and rerun."
  fi
  [ "$resolved" = 1 ] && free_port53_from_resolved
}

# ---------- network facts

LAN_IP=''
GATEWAY=''
detect_network() {
  if have ip; then
    LAN_IP=$(ip -4 route get 1.1.1.1 2>/dev/null | awk '{for (i=1;i<NF;i++) if ($i=="src") {print $(i+1); exit}}')
    GATEWAY=$(ip -4 route show default 2>/dev/null | awk '{print $3; exit}')
  fi
  if [ -z "$LAN_IP" ] && have hostname; then
    LAN_IP=$(hostname -I 2>/dev/null | awk '{print $1}') || true
  fi
  if [ -n "$LAN_IP" ]; then
    ok "this machine's address: $LAN_IP"
  else
    warn "could not detect this machine's LAN address"
  fi
}

# ---------- files

fetch() { # fetch <relative path> <destination>
  if [ -n "$SPIKEHOG_SRC" ]; then
    $SUDO cp "$SPIKEHOG_SRC/$1" "$2"
  elif have curl; then
    curl -fsSL "$RAW_BASE/$1" | $SUDO tee "$2" > /dev/null
  elif have wget; then
    wget -qO- "$RAW_BASE/$1" | $SUDO tee "$2" > /dev/null
  else
    die "need curl or wget to download files"
  fi
}

install_files() {
  info "installing into $SPIKEHOG_DIR"
  $SUDO mkdir -p "$SPIKEHOG_DIR/config"
  fetch docker-compose.yml "$SPIKEHOG_DIR/docker-compose.yml"

  # never overwrite the user's own config on a reinstall
  fresh_config=0
  for f in config.yml allowlist.txt denylist.txt; do
    if [ -e "$SPIKEHOG_DIR/config/$f" ]; then
      ok "kept existing config/$f"
    else
      fetch "config/$f" "$SPIKEHOG_DIR/config/$f"
      [ "$f" = config.yml ] && fresh_config=1
    fi
  done
  $SUDO chmod 644 "$SPIKEHOG_DIR"/config/*

  # Ask the router for device names (reverse DNS), so the log shows names, not just IPs.
  if [ "$fresh_config" = 1 ] && [ -n "$GATEWAY" ]; then
    printf '\n# device names: asked from the router by reverse DNS\nclientLookup:\n  upstream: %s\n' "$GATEWAY" \
      | $SUDO tee -a "$SPIKEHOG_DIR/config/config.yml" > /dev/null
    ok "device names will be looked up at the router ($GATEWAY)"
  fi

  tz=$(cat /etc/timezone 2>/dev/null || readlink /etc/localtime 2>/dev/null | sed 's|.*/zoneinfo/||' || true)
  printf 'SPIKEHOG_IMAGE=%s\nTZ=%s\n' "$SPIKEHOG_IMAGE" "${tz:-UTC}" | $SUDO tee "$SPIKEHOG_DIR/.env" > /dev/null
}

start() {
  cd "$SPIKEHOG_DIR"
  if [ -z "$SPIKEHOG_SRC" ] || ! $SUDO docker image inspect "$SPIKEHOG_IMAGE" > /dev/null 2>&1; then
    info "pulling $SPIKEHOG_IMAGE"
    $COMPOSE pull
  fi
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

next_steps() {
  ip=${LAN_IP:-"<this machine's IP>"}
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

${B}Open the panel${N} and set its password:
    http://${ip}:8080

${B}Manage${N} (in ${SPIKEHOG_DIR}):
    config/allowlist.txt, config/denylist.txt, config/config.yml — then: docker compose restart
    docker compose logs -f        live log
    docker compose exec panel /app/spikehog-panel reset-password    forgot the panel password
    curl -fsSL ${RAW_BASE}/install.sh | sh -s uninstall
                                  remove (keeps config; add --purge to remove it too)
EOF
}

# ---------- uninstall

uninstall() {
  purge=${1:-}
  check_docker
  if [ -f "$SPIKEHOG_DIR/docker-compose.yml" ]; then
    info "stopping spikehog"
    if [ "$purge" = --purge ]; then
      (cd "$SPIKEHOG_DIR" && $COMPOSE down --volumes)
    else
      (cd "$SPIKEHOG_DIR" && $COMPOSE down)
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

case ${1:-install} in
  install)
    check_platform
    check_docker
    check_port53
    detect_network
    install_files
    start
    next_steps
    ;;
  uninstall) uninstall "${2:-}" ;;
  *) die "usage: install.sh [install | uninstall [--purge]]" ;;
esac
