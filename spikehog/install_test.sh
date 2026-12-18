#!/bin/sh
# Tests for install.sh's pure helpers and its checks, with docker, ss and curl replaced by shell functions.
#   sh spikehog/install_test.sh
# Runs on any POSIX sh (Linux or macOS); it changes nothing outside a temporary directory.

set -u

here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

SPIKEHOG_INSTALL_SOURCED=1
SPIKEHOG_DIR=$work/opt
# shellcheck source-path=SCRIPTDIR source=install.sh
. "$here/install.sh"
set +e
SUDO=''
ROOT=''

failures=0
pass() { :; }
fail() { failures=$((failures + 1)); printf 'FAIL: %s\n' "$*"; }
eq() { # eq <name> <want> <got>
  if [ "$2" = "$3" ]; then pass; else fail "$1: want [$2], got [$3]"; fi
}
contains() { # contains <name> <haystack> <needle>
  case $2 in *"$3"*) pass ;; *) fail "$1: [$3] not in [$2]" ;; esac
}
lacks() { # lacks <name> <haystack> <needle>
  case $2 in *"$3"*) fail "$1: [$3] should not be in [$2]" ;; *) pass ;; esac
}

# ---- default_route: the gateway is the field after "via", the interface the one after "dev"
eq "default via" "192.168.1.1 eth0" \
  "$(printf 'default via 192.168.1.1 dev eth0 proto dhcp src 192.168.1.20 metric 100\n' | default_route)"
eq "default dev (tunnel)" "- wg0" "$(printf 'default dev wg0 scope link\n' | default_route)"
eq "multipath" "192.168.1.1 eth0" "$(printf 'default proto static metric 100\n\tnexthop via 192.168.1.1 dev eth0 weight 1\n\tnexthop via 10.0.0.1 dev eth1 weight 1\n' | default_route)"
eq "two default routes" "192.168.0.1 eth0" \
  "$(printf 'default via 192.168.0.1 dev eth0 metric 100\ndefault via 10.8.0.1 dev tun0 metric 600\n' | default_route)"
eq "no default route" "" "$(printf '' | default_route)"

# ---- pick_lan_ip: the interface's address on the gateway's subnet
addrs='2: eth0    inet 10.9.0.5/16 brd 10.9.255.255 scope global eth0\       valid_lft forever preferred_lft forever
2: eth0    inet 192.168.1.20/24 brd 192.168.1.255 scope global dynamic eth0\       valid_lft 85000sec preferred_lft 85000sec'
eq "address on the gateway subnet" "192.168.1.20 same" "$(printf '%s\n' "$addrs" | pick_lan_ip 192.168.1.1)"
eq "no address on the gateway subnet" "10.9.0.5 other" "$(printf '%s\n' "$addrs" | pick_lan_ip 172.16.0.1)"
eq "no gateway" "10.9.0.5 nogw" "$(printf '%s\n' "$addrs" | pick_lan_ip '')"
eq "no address" "" "$(printf '' | pick_lan_ip 192.168.1.1)"

# ---- is_private_ip: RFC 1918 and fc00::/7 only
for a in 10.0.0.5 172.16.0.1 172.31.255.1 192.168.1.20 fd12:3456::1 fc00:1::2; do
  is_private_ip "$a" || fail "is_private_ip $a: want private"
done
for a in 8.8.8.8 172.15.0.1 172.32.0.1 100.64.0.1 192.169.0.1 2001:db8::1 fe80::1; do
  is_private_ip "$a" && fail "is_private_ip $a: want public"
done

# ---- confirm_public: a public address needs SPIKEHOG_ALLOW_PUBLIC=1 or a yes on a terminal
have_tty() { [ -n "${TTY_ANSWER:-}" ]; }
ask_tty() { [ "$TTY_ANSWER" = y ]; }
LAN_IP=203.0.113.10
public() { ( SPIKEHOG_YES=1; confirm_public; echo "rc=$?" ) 2>&1; }
TTY_ANSWER=''
SPIKEHOG_ALLOW_PUBLIC=0
lacks "public, no terminal: SPIKEHOG_YES is not consent" "$(public)" "rc=0"
SPIKEHOG_ALLOW_PUBLIC=1
contains "public, SPIKEHOG_ALLOW_PUBLIC=1" "$(public)" "rc=0"
SPIKEHOG_ALLOW_PUBLIC=0
TTY_ANSWER=y
contains "public, yes on the terminal" "$(public)" "rc=0"
TTY_ANSWER=n
lacks "public, no on the terminal" "$(public)" "rc=0"

# ---- compose_v1_too_old: docker-compose before 1.27 cannot read a compose file without "version:"
for v in 1.25.0 1.26.2 1.9.0; do compose_v1_too_old "$v" || fail "compose $v: want too old"; done
for v in 1.27.0 1.29.2 2.20.3 v2.20.3 ''; do compose_v1_too_old "$v" && fail "compose $v: want accepted"; done

# ---- write_env: the install's own keys are replaced, the user's lines are kept
mkdir -p "$SPIKEHOG_DIR"
printf 'SPIKEHOG_IMAGE=ghcr.io/appstead/spikehog:0.1.0\nTZ=UTC\nSPIKEHOG_PANEL_HOSTS=dns.example.net\n' > "$SPIKEHOG_DIR/.env"
SPIKEHOG_IMAGE=ghcr.io/appstead/spikehog:0.2.0
write_env Europe/Kyiv
eq "write_env over an existing .env" \
  "$(printf 'SPIKEHOG_IMAGE=ghcr.io/appstead/spikehog:0.2.0\nTZ=Europe/Kyiv\nSPIKEHOG_PANEL_HOSTS=dns.example.net')" \
  "$(cat "$SPIKEHOG_DIR/.env")"
rm -f "$SPIKEHOG_DIR/.env"
write_env UTC
eq "write_env without a .env" "$(printf 'SPIKEHOG_IMAGE=ghcr.io/appstead/spikehog:0.2.0\nTZ=UTC')" "$(cat "$SPIKEHOG_DIR/.env")"

# ---- check_port: who holds the port
run_check() { # run_check <port> <container>; prints output and "rc=N" and "resolved=N"
  ( check_port "$1" "$2" "test service"; echo "rc=$? resolved=$NEED_RESOLVED" ) 2>&1
}
container_running() { [ "$1" = "${RUNNING:-}" ]; }
# LISTENERS: the fake ss output; "none" makes the check impossible, as without ss and netstat
listeners() { [ "$LISTENERS" != none ] || return 2; [ -z "$LISTENERS" ] || printf '%s\n' "$LISTENERS"; }

LISTENERS=''
contains "free port" "$(run_check 53 spikehog)" "port 53 is free"

LISTENERS='unknown 0.0.0.0:53'
RUNNING=spikehog
out=$(run_check 53 spikehog)
contains "unknown owner while spikehog runs" "$out" "rc=0"
contains "unknown owner while spikehog runs: message" "$out" "spikehog's own"
RUNNING=''
out=$(run_check 53 spikehog)
contains "unknown owner, spikehog not running" "$out" "owner unknown"
lacks "unknown owner names no product" "$out" "Pi-hole"
lacks "unknown owner stops" "$out" "rc=0"

LISTENERS='dnsmasq 0.0.0.0:53'
out=$(run_check 53 spikehog)
contains "other owner is named" "$out" "in use by: dnsmasq 0.0.0.0:53"
lacks "other owner stops" "$out" "rc=0"

LISTENERS='unknown 127.0.0.53%lo:53
unknown 127.0.0.54:53'
contains "resolved stub" "$(run_check 53 spikehog)" "rc=0 resolved=1"

LISTENERS='spikehog-panel *:8080'
contains "panel on 8080 is ours" "$(run_check 8080 spikehog-panel)" "spikehog's own"

LISTENERS='unknown *:8080'
RUNNING=spikehog-panel
contains "unknown 8080 while the panel runs" "$(run_check 8080 spikehog-panel)" "rc=0"
RUNNING=spikehog
lacks "unknown 8080 while only DNS runs" "$(run_check 8080 spikehog-panel)" "rc=0"

LISTENERS=none
out=$(run_check 53 spikehog)
contains "no tool: warns" "$out" "could not check port 53"
lacks "no tool: does not claim free" "$out" "is free"

# ---- fetch: a failed or empty download leaves nothing behind
no_temp_files() {
  for t in "$SPIKEHOG_DIR"/.download.*; do [ -e "$t" ] && fail "$1 left a temporary file: $t"; done
}
mkdir -p "$SPIKEHOG_DIR/config"
SPIKEHOG_SRC=''
RAW_BASE=https://example.invalid/spikehog
# DOWNLOAD: what the fake curl writes; "fail" makes it fail like curl -f on a 404
curl() {
  [ "$DOWNLOAD" != fail ] || return 22
  while [ $# -gt 1 ]; do [ "$1" = -o ] && printf '%s' "$DOWNLOAD" > "$2"; shift; done
}
DOWNLOAD=fail
out=$( (fetch config/config.yml "$SPIKEHOG_DIR/config/config.yml"; echo rc=$?) 2>&1)
contains "failed download names the URL" "$out" "https://example.invalid/spikehog/config/config.yml"
lacks "failed download stops" "$out" "rc=0"
[ -e "$SPIKEHOG_DIR/config/config.yml" ] && fail "failed download left config.yml"
no_temp_files "failed download"

DOWNLOAD=''
out=$( (fetch config/config.yml "$SPIKEHOG_DIR/config/config.yml"; echo rc=$?) 2>&1)
contains "empty download is refused" "$out" "empty file"
[ -e "$SPIKEHOG_DIR/config/config.yml" ] && fail "empty download left config.yml"

DOWNLOAD='ports: {}'
out=$( (fetch config/config.yml "$SPIKEHOG_DIR/config/config.yml"; echo rc=$?) 2>&1)
contains "good download" "$out" "rc=0"
eq "good download content" "ports: {}" "$(cat "$SPIKEHOG_DIR/config/config.yml" 2> /dev/null)"
no_temp_files "good download"
unset -f curl

# ---- the setup code: shown on a fresh install, absent once a password is set
# PANEL_CODE: what `spikehog-panel setup-code` prints; "set" fails as it does once a password is set
docker() {
  [ "$PANEL_CODE" != set ] || { echo "a password is already set" >&2; return 1; }
  printf '%s\n' "$PANEL_CODE"
}
PANEL_CODE=ABCDE-FGHJK
read_setup_code
eq "setup code read" "ABCDE-FGHJK" "$SETUP_CODE"
LAN_IP=192.168.1.20
out=$(next_steps)
contains "fresh install shows the code" "$out" "ABCDE-FGHJK"
contains "panel URL uses the IP" "$out" "http://192.168.1.20:8080"
contains "uninstall from the saved copy" "$out" "sh $SPIKEHOG_DIR/install.sh uninstall"

PANEL_CODE='set'
read_setup_code
eq "no code once a password is set" "" "$SETUP_CODE"
lacks "reinstall says nothing about a code" "$(next_steps)" "setup code"

PANEL_CODE=$(printf 'AB\033[31mCD')
read_setup_code
eq "control characters are not printed" "" "$SETUP_CODE"
unset -f docker

if [ "$failures" -gt 0 ]; then
  printf '%s failure(s)\n' "$failures"
  exit 1
fi
echo "install_test.sh: all passed"
