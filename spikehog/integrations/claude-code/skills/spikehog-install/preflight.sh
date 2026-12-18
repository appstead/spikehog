#!/bin/sh
# Read-only check of a machine before spikehog is installed on it. Changes nothing.
#
#   ssh -o BatchMode=yes user@host sh -s < preflight.sh
#
# Prints "key: value" lines, then "verdict: ready" or "verdict: blocked" with a "blocker:" line per problem.
# SPIKEHOG_DIR overrides the install directory it looks at (default /opt/spikehog).

set -u

SPIKEHOG_DIR=${SPIKEHOG_DIR:-/opt/spikehog}
blockers=''
block() { blockers="$blockers$1
"; }
say() { printf '%s: %s\n' "$1" "$2"; }
have() { command -v "$1" > /dev/null 2>&1; }

# ROOT runs a command with root rights when that needs no password; it stays unset otherwise
ROOT=''
if [ "$(id -u)" -eq 0 ]; then
  say privileges root
elif have sudo && sudo -n true 2> /dev/null; then
  ROOT='sudo -n'
  say privileges "sudo without a password"
elif have sudo; then
  say privileges "sudo asks for a password"
else
  say privileges "no root and no sudo"
fi

os=$(uname -s)
say os "$os $(sed -n 's/^PRETTY_NAME="\{0,1\}\([^"]*\)"\{0,1\}$/\1/p' /etc/os-release 2> /dev/null)"
[ "$os" = Linux ] || block "not Linux: Docker would run in a VM and hide each device's address"

arch=$(uname -m)
say arch "$arch"
case $arch in
  x86_64 | amd64 | aarch64 | arm64 | armv7l | armv6l) ;;
  *) block "architecture $arch is not supported" ;;
esac

say memory_mb "$(awk '/^MemTotal:/ { print int($2 / 1024) }' /proc/meminfo 2> /dev/null)"
parent=$SPIKEHOG_DIR
while [ ! -e "$parent" ]; do parent=$(dirname "$parent"); done
say disk_free_mb "$(df -Pk "$parent" 2> /dev/null | awk 'NR == 2 { print int($4 / 1024) }')"

docker_ok=0
if ! have docker; then
  say docker missing
  block "Docker is not installed"
elif docker info > /dev/null 2>&1; then
  docker_ok=1
  say docker "$(docker version --format '{{.Server.Version}}' 2> /dev/null)"
elif [ -n "$ROOT" ] && $ROOT docker info > /dev/null 2>&1; then
  docker_ok=1
  say docker "$($ROOT docker version --format '{{.Server.Version}}' 2> /dev/null) (through sudo)"
else
  say docker "installed, not reachable (not running, or this user may not use it)"
  block "Docker does not answer"
fi
D=docker
[ "$docker_ok" = 1 ] && ! docker info > /dev/null 2>&1 && D="$ROOT docker"

if [ "$docker_ok" = 1 ] && $D compose version > /dev/null 2>&1; then
  say compose "$($D compose version --short 2> /dev/null)"
elif have docker-compose; then
  say compose "docker-compose $(docker-compose version --short 2> /dev/null)"
else
  say compose missing
  block "Docker Compose is not installed"
fi

have curl || have wget || block "neither curl nor wget is installed"

# listeners <port>: "process address" lines; "unknown" when the name cannot be read without root
listeners() {
  if have ss; then
    $ROOT ss -Hlnptu "sport = :$1" 2> /dev/null | awk '{
      proc=$0; sub(/.*users:\(\("/, "", proc); sub(/".*/, "", proc);
      if (proc == $0) proc="unknown"; print proc, $5 }' | sort -u
  elif have netstat; then
    $ROOT netstat -lnptu 2> /dev/null | awk -v p=":$1" 'substr($4, length($4) - length(p) + 1) == p {
      n=split($NF, a, "/"); print (n > 1 ? a[2] : "unknown"), $4 }' | sort -u
  else
    echo "unchecked"
  fi
}

for port in 53 8080; do
  l=$(listeners "$port" | tr '\n' ',' | sed 's/,$//; s/,/, /g')
  say "port_$port" "${l:-free}"
done
p53=$(listeners 53 | grep -v -e '^spikehog ' -e '^blocky ' || true)
if [ -n "$p53" ]; then
  others=$(printf '%s\n' "$p53" | grep -v -e '^systemd-resolve' -e ' 127\.0\.0\.5[34][:%]' || true)
  if [ -z "$others" ]; then
    say port_53_note "systemd-resolved's stub: the installer turns it off after asking, and uninstall turns it back on"
  elif [ "$others" != unchecked ]; then
    block "port 53 is taken by: $(printf '%s' "$others" | tr '\n' ' ') — another DNS server (Pi-hole, AdGuard Home, dnsmasq?)"
  fi
fi
p8080=$(listeners 8080 | grep -v -e '^spikehog' -e '^unchecked' || true)
[ -n "$p8080" ] && block "port 8080 (the panel) is taken by: $(printf '%s' "$p8080" | tr '\n' ' ')"

if have ip; then
  say lan_ip "$(ip -4 route get 1.1.1.1 2> /dev/null | awk '{ for (i = 1; i < NF; i++) if ($i == "src") { print $(i + 1); exit } }')"
  say gateway "$(ip -4 route show default 2> /dev/null | awk '{ print $3; exit }')"
fi

if [ -f "$SPIKEHOG_DIR/docker-compose.yml" ]; then
  state=''
  [ "$docker_ok" = 1 ] && state=$($D ps --filter name=spikehog --format '{{.Names}} {{.Status}}' 2> /dev/null | tr '\n' ',' | sed 's/,$//; s/,/, /g')
  say existing_install "$SPIKEHOG_DIR (${state:-no containers running}); a reinstall keeps its config"
else
  say existing_install none
fi

if [ -z "$blockers" ]; then
  say verdict ready
else
  say verdict blocked
  printf '%s' "$blockers" | while IFS= read -r b; do say blocker "$b"; done
fi
