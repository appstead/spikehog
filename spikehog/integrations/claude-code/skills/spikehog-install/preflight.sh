#!/bin/sh
# Read-only check of a machine before spikehog is installed on it. Changes nothing.
#
#   ssh -o BatchMode=yes -o ConnectTimeout=10 -- user@host sh -s < preflight.sh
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
  v=$(docker-compose version --short 2> /dev/null)
  say compose "docker-compose $v"
  # docker-compose v1 before 1.27 rejects a compose file without "version:"
  case $v in
    1.[0-9].* | 1.1[0-9].* | 1.2[0-6].*) block "docker-compose $v is too old (1.27 or newer is needed)" ;;
  esac
else
  say compose missing
  block "Docker Compose is not installed"
fi

have curl || have wget || block "neither curl nor wget is installed"

# listeners <port>: "process address" lines; "unknown" when the name cannot be read without root,
# "unchecked" when there is no ss or netstat, or it failed
listeners() {
  if have ss; then
    out=$($ROOT ss -Hlnptu "sport = :$1" 2> /dev/null) || out=$(ss -Hlnptu "sport = :$1" 2> /dev/null) || {
      echo unchecked
      return
    }
    printf '%s\n' "$out" | awk 'NF {
      proc=$0; sub(/.*users:\(\("/, "", proc); sub(/".*/, "", proc);
      if (proc == $0) proc="unknown"; print proc, $5 }' | sort -u
  elif have netstat; then
    out=$($ROOT netstat -lnptu 2> /dev/null) || out=$(netstat -lnptu 2> /dev/null) || {
      echo unchecked
      return
    }
    printf '%s\n' "$out" | awk -v p=":$1" 'substr($4, length($4) - length(p) + 1) == p {
      n=split($NF, a, "/"); print (n > 1 ? a[2] : "unknown"), $4 }' | sort -u
  else
    echo unchecked
  fi
}

# spikehog's containers that run now: a port owner hidden without root counts as theirs
running=''
[ "$docker_ok" = 1 ] && running=$($D ps --format '{{.Names}}' 2> /dev/null | grep -x -e spikehog -e spikehog-panel)

# port_check <port> <container> <what>: a blocker unless the port is free or spikehog's own
port_check() {
  l=$(listeners "$1")
  say "port_$1" "$(printf '%s' "${l:-free}" | tr '\n' ',' | sed 's/,/, /g')"
  [ "$l" = unchecked ] && return 0
  others=''
  unknown=''
  while IFS= read -r x; do
    case $x in '' | spikehog* | blocky*) continue ;; esac
    case $x in
      systemd-resolve* | *' 127.0.0.53:'* | *' 127.0.0.53%'* | *' 127.0.0.54:'* | *' 127.0.0.54%'*)
        if [ "$1" = 53 ]; then
          say port_53_note "systemd-resolved's stub: the installer turns it off after asking, and uninstall turns it back on"
          continue
        fi
        ;;
    esac
    case $x in
      'unknown '*)
        if printf '%s\n' "$running" | grep -qx "$2"; then continue; fi
        unknown="$unknown ${x#unknown }"
        ;;
      *) others="$others $x" ;;
    esac
  done << EOF
$l
EOF
  [ -n "$others" ] && block "port $1 ($3) is taken by:$others"
  [ -n "$unknown" ] && block "port $1 ($3) is in use, owner unknown:$unknown"
  return 0
}
port_check 53 spikehog "DNS"
port_check 8080 spikehog-panel "the panel"

# The gateway follows "via" in the main table's default route, and the LAN address is on that route's
# interface, so a full-tunnel VPN does not hide the home network. Same logic as install.sh; cases in preflight_test.sh.
if have ip; then
  route=$(ip -4 route show default 2> /dev/null | awk '{ g = ""; d = ""
    for (i = 1; i < NF; i++) { if ($i == "via" && g == "") g = $(i + 1); if ($i == "dev" && d == "") d = $(i + 1) }
    if (g != "" || d != "") { print (g == "" ? "-" : g), (d == "" ? "-" : d); exit } }')
  gw=${route% *}
  dev=${route#* }
  case $gw in - | '' | *[!0-9.]*) gw='' ;; esac
  lan=''
  subnet=''
  if [ -n "$route" ] && [ "$dev" != - ]; then
    picked=$(ip -4 -o addr show dev "$dev" scope global 2> /dev/null | awk -v gw="$gw" '
      function num(a,  p) { split(a, p, "."); return ((p[1] * 256 + p[2]) * 256 + p[3]) * 256 + p[4] }
      { ip = ""; for (i = 1; i < NF; i++) if ($i == "inet") { split($(i + 1), c, "/"); ip = c[1]; len = c[2]; break }
        if (ip == "") next
        if (gw != "" && len != "") { s = 2 ^ (32 - len); if (int(num(ip) / s) == int(num(gw) / s)) { print ip, "same"; found = 1; exit } }
        if (first == "") first = ip }
      END { if (!found && first != "") print first, (gw == "" ? "nogw" : "other") }')
    lan=${picked% *}
    subnet=${picked#* }
  fi
  [ -n "$lan" ] || lan=$(ip -4 route get 1.1.1.1 2> /dev/null | awk '{ for (i = 1; i < NF; i++) if ($i == "src") { print $(i + 1); exit } }')
  say lan_ip "$lan"
  say gateway "$gw"
  case $subnet in
    other) say lan_note "$lan is not on the router's subnet ($gw); a VPN on this machine?" ;;
    nogw) say lan_note "the default route has no gateway; a VPN on this machine?" ;;
  esac
  case $lan in
    '' | 10.* | 192.168.* | 172.1[6-9].* | 172.2[0-9].* | 172.3[01].*) ;;
    *) block "this machine's address $lan is not a home-network address: spikehog would answer DNS for the internet" ;;
  esac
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
