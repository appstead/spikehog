#!/bin/sh
# Tests for preflight.sh: runs it with fake uname, sudo, curl, docker, ss and ip first on PATH.
#   sh spikehog/integrations/claude-code/skills/spikehog-install/preflight_test.sh

set -u

here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
bin=$work/bin
mkdir -p "$bin" "$work/install"
: > "$work/install/docker-compose.yml"

fake() { # fake <name> < script body
  { echo '#!/bin/sh'; cat; } > "$bin/$1"
  chmod +x "$bin/$1"
}
fake uname << 'FAKE'
case $1 in -s) echo Linux ;; -m) echo x86_64 ;; *) echo Linux ;; esac
FAKE
fake sudo << 'FAKE'
exit 1
FAKE
fake curl << 'FAKE'
exit 0
FAKE
fake docker << 'FAKE'
case $1 in
  info) exit 0 ;;
  version) echo 27.0.0 ;;
  compose) [ -z "${FAKE_COMPOSE_V1:-}" ] || exit 1; echo 2.29.0 ;;
  ps) [ -z "${FAKE_PS:-}" ] || printf "%s\n" "$FAKE_PS" ;;
esac
FAKE
fake docker-compose << 'FAKE'
echo "${FAKE_COMPOSE_V1:-1.29.2}"
FAKE
fake ss << 'FAKE'
[ -z "${FAKE_SS_FAIL:-}" ] || exit 1
case "$*" in
  *:53*) [ -z "${FAKE_SS_53:-}" ] || printf "%s\n" "$FAKE_SS_53" ;;
  *:8080*) [ -z "${FAKE_SS_8080:-}" ] || printf "%s\n" "$FAKE_SS_8080" ;;
esac
FAKE
fake ip << 'FAKE'
case "$*" in
  "-4 route show default") printf "%s\n" "${FAKE_ROUTE:-default via 192.168.1.1 dev eth0 proto dhcp metric 100}" ;;
  "-4 -o addr show dev "*) printf "%s\n" "${FAKE_ADDR:-2: eth0    inet 192.168.1.20/24 brd 192.168.1.255 scope global eth0}" ;;
esac
FAKE

failures=0
fail() { failures=$((failures + 1)); printf 'FAIL: %s\n' "$*"; }
has() { # has <name> <line>
  printf '%s\n' "$out" | grep -qxF -- "$2" || fail "$1: no line [$2] in:
$out"
}
hasnt() { # hasnt <name> <text>
  case $out in *"$2"*) fail "$1: [$2] should not be in:
$out" ;; esac
}
run() {
  out=$(env PATH="$bin:$PATH" SPIKEHOG_DIR="$work/install" "$@" sh "$here/preflight.sh" 2>&1)
}

# a running spikehog whose port owners are hidden (sudo asks for a password) is a reinstall, not a blocker
run FAKE_SS_53='udp UNCONN 0 0 0.0.0.0:53 0.0.0.0:*' FAKE_SS_8080='tcp LISTEN 0 4096 *:8080 *:*' \
  FAKE_PS="$(printf 'spikehog\nspikehog-panel')"
has "running spikehog" "verdict: ready"
hasnt "running spikehog: no blocker" "blocker:"
case $out in *"existing_install: $work/install"*) ;; *) fail "running spikehog: no existing_install line" ;; esac

# a hidden owner while spikehog does not run blocks, without guessing which product it is
run FAKE_SS_53='udp UNCONN 0 0 0.0.0.0:53 0.0.0.0:*'
has "unknown owner" "blocker: port 53 (DNS) is in use, owner unknown: 0.0.0.0:53"
hasnt "unknown owner names no product" "Pi-hole"

# a visible owner is named
run FAKE_SS_53='udp UNCONN 0 0 0.0.0.0:53 0.0.0.0:* users:(("dnsmasq",pid=1,fd=4))'
has "named owner" "blocker: port 53 (DNS) is taken by: dnsmasq 0.0.0.0:53"

# systemd-resolved's stub is a note, not a blocker
run FAKE_SS_53='udp UNCONN 0 0 127.0.0.53%lo:53 0.0.0.0:*'
has "resolved stub" "verdict: ready"
hasnt "resolved stub: no blocker" "blocker:"
case $out in *"port_53_note: systemd-resolved"*) ;; *) fail "resolved stub: no port_53_note" ;; esac

# a failing ss says "unchecked" instead of "free"
run FAKE_SS_FAIL=1
has "ss fails" "port_53: unchecked"

# docker-compose v1 before 1.27 cannot read the compose file
run FAKE_COMPOSE_V1=1.25.0
has "old compose" "blocker: docker-compose 1.25.0 is too old (1.27 or newer is needed)"

# gateway and LAN address: default via, default dev, multipath, a VPN, a public address
run
has "default via: gateway" "gateway: 192.168.1.1"
has "default via: address" "lan_ip: 192.168.1.20"

run FAKE_ROUTE='default dev wg0 scope link' FAKE_ADDR='5: wg0    inet 10.8.0.2/32 scope global wg0'
has "default dev: no gateway" "gateway: "
has "default dev: note" "lan_note: the default route has no gateway; a VPN on this machine?"

run FAKE_ROUTE="$(printf 'default proto static metric 100\n\tnexthop via 192.168.1.1 dev eth0 weight 1\n\tnexthop via 10.0.0.1 dev eth1 weight 1')"
has "multipath: first next hop" "gateway: 192.168.1.1"

run FAKE_ADDR='2: eth0    inet 10.9.0.5/16 scope global eth0'
has "address off the gateway's subnet" "lan_note: 10.9.0.5 is not on the router's subnet (192.168.1.1); a VPN on this machine?"

run FAKE_ROUTE='default via 203.0.113.1 dev eth0' FAKE_ADDR='2: eth0    inet 203.0.113.10/24 scope global eth0'
has "public address" "blocker: this machine's address 203.0.113.10 is not a home-network address: spikehog would answer DNS for the internet"

if [ "$failures" -gt 0 ]; then
  printf '%s failure(s)\n' "$failures"
  exit 1
fi
echo "preflight_test.sh: all passed"
