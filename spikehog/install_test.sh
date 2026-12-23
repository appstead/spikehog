#!/bin/sh
# Tests for install.sh's pure helpers and its checks, with docker, ss and curl replaced by shell functions.
#   sh spikehog/install_test.sh
# Runs on any POSIX sh (Linux or macOS); it changes nothing outside a temporary directory.
# Variables and functions here are read by the sourced install.sh, which shellcheck cannot follow (SC2034, SC2329,
# SC2317, SC1091); needles such as '$DIR' are meant literally (SC2016).
# shellcheck disable=SC2034,SC2329,SC2317,SC1091,SC2016,SC2030,SC2031

set -u

here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "${work:?}"' EXIT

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
write_env Europe/Kyiv > /dev/null
eq "write_env over an existing .env" \
  "$(printf 'SPIKEHOG_IMAGE=ghcr.io/appstead/spikehog:0.2.0\nTZ=UTC\nSPIKEHOG_PANEL_HOSTS=dns.example.net')" \
  "$(cat "$SPIKEHOG_DIR/.env")"
printf 'TZ=Europe/Kyiv\n' > "$SPIKEHOG_DIR/.env"
contains "write_env says it keeps the user's time zone" "$(write_env UTC)" "Europe/Kyiv"
eq "write_env keeps the user's TZ on an update" \
  "$(printf 'SPIKEHOG_IMAGE=ghcr.io/appstead/spikehog:0.2.0\nTZ=Europe/Kyiv')" "$(cat "$SPIKEHOG_DIR/.env")"
printf 'TZ=\n' > "$SPIKEHOG_DIR/.env"
write_env Europe/Kyiv > /dev/null
contains "write_env fills an empty TZ" "$(cat "$SPIKEHOG_DIR/.env")" "TZ=Europe/Kyiv"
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
# PANEL_FP: what `spikehog-panel ca-fingerprint` prints; empty fails as it does with HTTPS off
docker() {
  if [ "$4" = ca-fingerprint ]; then
    [ -n "$PANEL_FP" ] || return 1
    printf '%s\n' "$PANEL_FP"
    return 0
  fi
  [ "$PANEL_CODE" != set ] || { echo "a password is already set" >&2; return 1; }
  printf '%s\n' "$PANEL_CODE"
}
PANEL_FP=''
PANEL_CODE=ABCDE-FGHJK
read_setup_code
eq "setup code read" "ABCDE-FGHJK" "$SETUP_CODE"
LAN_IP=192.168.1.20
out=$(next_steps)
contains "fresh install shows the code" "$out" "ABCDE-FGHJK"
contains "panel URL uses the IP" "$out" "http://192.168.1.20:8080"
contains "uninstall from the saved copy" "$out" "sh $SPIKEHOG_DIR/install.sh uninstall"
contains "a directory of its own: the update command names it" "$out" "| SPIKEHOG_DIR='$SPIKEHOG_DIR' sh"

PANEL_CODE='set'
read_setup_code
eq "no code once a password is set" "" "$SETUP_CODE"
lacks "reinstall says nothing about a code" "$(next_steps)" "setup code"

PANEL_CODE=$(printf 'AB\033[31mCD')
read_setup_code
eq "control characters are not printed" "" "$SETUP_CODE"

# ---- the CA fingerprint: printed with the HTTPS address, to check when a device is told to trust the CA
read_ca_fingerprint
eq "HTTPS off: no fingerprint" "" "$CA_FINGERPRINT"
lacks "HTTPS off: no HTTPS address" "$(next_steps)" ":8443"
PANEL_FP=AB:CD:EF:01:23:45:67:89:AB:CD:EF:01:23:45:67:89:AB:CD:EF:01:23:45:67:89:AB:CD:EF:01:23:45:67:89
read_ca_fingerprint
eq "fingerprint read" "$PANEL_FP" "$CA_FINGERPRINT"
out=$(next_steps)
contains "HTTPS address on the LAN IP" "$out" "https://192.168.1.20:8443"
contains "fingerprint shown" "$out" "$PANEL_FP"
PANEL_FP=$(printf 'AB:CD\033[31m')
read_ca_fingerprint
eq "control characters in the fingerprint are not printed" "" "$CA_FINGERPRINT"
PANEL_FP=AB:CD
read_ca_fingerprint
eq "a cut-short fingerprint is not printed" "" "$CA_FINGERPRINT"
PANEL_FP=''
unset -f docker

# ---- choose_mode: native or Docker; never both
# INSTALLED: what installed_mode reports; HAVE_DOCKER, SYSTEMD: the host; ANSWER: the reply to the question
installed_mode() { printf '%s' "${INSTALLED:-}"; }
have() { if [ "$1" = docker ]; then [ "${HAVE_DOCKER:-0}" = 1 ]; else command -v "$1" > /dev/null 2>&1; fi; }
has_systemd() { [ "${SYSTEMD:-1}" = 1 ]; }
ask() { [ "${ANSWER:-n}" = y ]; }
mode() { # mode -> "MODE=<mode>" or the error
  ( choose_mode; echo "MODE=$MODE" ) 2>&1
}
INSTALLED='' SPIKEHOG_NATIVE='' HAVE_DOCKER=1
contains "Docker installed: Docker" "$(mode)" "MODE=docker"
HAVE_DOCKER=0 ANSWER=y
contains "no Docker, systemd, yes: native" "$(mode)" "MODE=native"
ANSWER=n
out=$(mode)
lacks "no Docker, no: stops" "$out" "MODE="
contains "no Docker, no: says how to go on" "$out" "SPIKEHOG_NATIVE=1"
SYSTEMD=0
contains "no Docker, no systemd: Docker (its check explains)" "$(mode)" "MODE=docker"
SYSTEMD=1 HAVE_DOCKER=1 SPIKEHOG_NATIVE=1
contains "SPIKEHOG_NATIVE=1 over Docker" "$(mode)" "MODE=native"
SPIKEHOG_NATIVE='' INSTALLED=native
contains "reinstall keeps native even with Docker" "$(mode)" "MODE=native"
INSTALLED=docker HAVE_DOCKER=0
contains "reinstall keeps Docker" "$(mode)" "MODE=docker"
SPIKEHOG_NATIVE=1
out=$(mode)
lacks "native over a Docker install: refused" "$out" "MODE="
contains "native over a Docker install: says what to do" "$out" "install.sh uninstall"
SPIKEHOG_NATIVE=yes INSTALLED=''
lacks "SPIKEHOG_NATIVE must be 0 or 1" "$(mode)" "MODE="
SPIKEHOG_NATIVE='' INSTALLED='' MODE=''
unset -f installed_mode have has_systemd ask

# ---- linux_arch: uname -m to the release archive's name
eq "x86_64" amd64 "$(linux_arch x86_64)"
eq "aarch64 (also a 64-bit kernel under a 32-bit Raspberry Pi OS: the binaries are static)" arm64 "$(linux_arch aarch64)"
eq "armv7l" armv7 "$(linux_arch armv7l)"
eq "armv6l" armv6 "$(linux_arch armv6l)"
eq "no build" "" "$(linux_arch riscv64)"

# ---- sum_line: one file's line of SHA256SUMS, never a prefix match
sums='1111  spikehog-0.3.0-linux-arm64.tar.gz
2222  spikehog-0.3.0-linux-armv7.tar.gz
3333 *spikehog-0.3.0-linux-amd64.tar.gz
4444  spikehog-0.3.0-linux-amd64.tar.gz.sig'
eq "its line" "2222  spikehog-0.3.0-linux-armv7.tar.gz" "$(printf '%s\n' "$sums" | sum_line spikehog-0.3.0-linux-armv7.tar.gz)"
eq "binary-mode line, not the .sig" "3333 *spikehog-0.3.0-linux-amd64.tar.gz" "$(printf '%s\n' "$sums" | sum_line spikehog-0.3.0-linux-amd64.tar.gz)"
eq "no line" "" "$(printf '%s\n' "$sums" | sum_line spikehog-0.3.0-linux-armv6.tar.gz)"

# ---- the native install's port check, setup code and next steps
MODE=native
# ACTIVE: the unit systemctl reports active; ENVIRONMENT: the panel unit's Environment= value
systemctl() {
  case $1 in
    is-active) [ "$3" = "${ACTIVE:-}.service" ] ;;
    show) printf '%s\n' "${ENVIRONMENT:-}" ;;
  esac
}
LISTENERS='unknown 0.0.0.0:53' ACTIVE=spikehog-dns
contains "native: an unknown owner of 53 while spikehog-dns runs is ours" "$(run_check 53 spikehog)" "rc=0"
ACTIVE=spikehog-panel
lacks "native: not while only the panel runs" "$(run_check 53 spikehog)" "rc=0"
ACTIVE=''

eq "panel port by default" 8080 "$(panel_port)"
ENVIRONMENT='SPIKEHOG_PANEL_HOSTS=dns.home SPIKEHOG_PANEL_LISTEN=:8081'
eq "panel port from systemctl edit" 8081 "$(panel_port)"
ENVIRONMENT='SPIKEHOG_PANEL_LISTEN=192.168.1.20:9090'
eq "panel port with an address" 9090 "$(panel_port)"

# check_ports looks at the port the panel is moved to, not at 8080, which another program may use
checked_ports() { ( check_port() { echo "$1"; }; check_ports ) 2>&1 | tr '\n' ' '; }
eq "native: the panel's own port is checked" "53 9090 " "$(checked_ports)"
MODE=docker
eq "Docker: 8080 is checked" "53 8080 " "$(checked_ports)"
MODE=native

as_service() { [ "$1 $2" = "$NATIVE_DIR/bin/spikehog-panel setup-code" ] && printf 'KLMNP-QRSTU\n'; }
read_setup_code
eq "native setup code" "KLMNP-QRSTU" "$SETUP_CODE"
out=$(next_steps)
contains "native: the code" "$out" "KLMNP-QRSTU"
contains "native: the panel on its port" "$out" "http://192.168.1.20:9090"
contains "native: systemd restart" "$out" "sudo systemctl restart spikehog-dns"
contains "native: journal" "$out" "journalctl -u spikehog-dns -f"
contains "native: reset as the service account" "$out" "sudo -u spikehog /opt/spikehog/bin/spikehog-panel reset-password"
lacks "native: no docker commands" "$out" "docker"
unset -f systemctl as_service
MODE=''

# ---- one native layout: the installer, the units, the Go layout and the web UI's commands agree
units=$here/linux
layout=$(cat "$here/layout/layout_native_linux.go")
contains "layout: config dir" "$layout" "ConfigDir = \"$NATIVE_DIR/config\""
contains "layout: data dir" "$layout" "DataDir = \"$NATIVE_DIR/data\""
contains "layout: platform" "$layout" 'Platform = "linux"'
for u in $UNIT_NAMES; do
  unit=$(cat "$units/$u")
  contains "$u: service account" "$unit" "User=$SERVICE_USER"
  contains "$u: binary" "$unit" "ExecStart=$NATIVE_DIR/bin/${u%.service}"
  contains "$u: writes only the data" "$unit" "ReadWritePaths=$NATIVE_DIR/data"
done
contains "dns unit binds port 53 without root" "$(cat "$units/spikehog-dns.service")" "AmbientCapabilities=CAP_NET_BIND_SERVICE"
ui=$(cat "$here/panel/web/src/lib/platform.ts")
contains "UI: panel as the service account" "$ui" "sudo -u $SERVICE_USER $NATIVE_DIR/bin/spikehog-panel"
contains "UI: restart" "$ui" "sudo systemctl restart spikehog-dns"
contains "archive: units" "$(cat "$here/build-archive.sh")" "spikehog/linux/spikehog-dns.service spikehog/linux/spikehog-panel.service"
# the updater: the path unit watches the file the panel writes and update.sh reads, and runs update.sh
contains "update path: the panel's request" "$(cat "$units/spikehog-update.path")" "PathExists=$NATIVE_DIR/data/panel/update-request"
contains "update.sh reads that request" "$(cat "$here/update.sh")" 'REQUEST=$DIR/data/panel/update-request'
contains "update unit: the updater" "$(cat "$units/spikehog-update.service")" "ExecStart=$NATIVE_DIR/bin/spikehog-update"
lacks "update unit: runs as root" "$(cat "$units/spikehog-update.service")" "User="
contains "archive: the updater" "$(cat "$here/build-archive.sh")" 'spikehog/update.sh "$root/bin/spikehog-update"'
contains "archive: update units" "$(cat "$here/build-archive.sh")" "spikehog/linux/spikehog-update.path"
contains "Go: the panel writes that request" "$(cat "$here/panel/update.go")" '"update-request"'

# ---- upgrade_lists: an older config.yml gets HaGeZi's "*.domain" lists; everything else in it is kept
cfg=$work/upgrade-config.yml
cat > "$cfg" << 'EOF'
blocking:
  denylists:
    ads:
      - https://cdn.jsdelivr.net/gh/hagezi/dns-blocklists@latest/wildcard/pro-onlydomains.txt
    threats:
      - https://cdn.jsdelivr.net/gh/hagezi/dns-blocklists@latest/wildcard/tif-onlydomains.txt
    mine:
      - https://example.org/my-onlydomains.txt
    adult:
      - https://cdn.jsdelivr.net/gh/hagezi/dns-blocklists@latest/wildcard/nsfw-onlydomains.txt
    gambling:
      - https://cdn.jsdelivr.net/gh/hagezi/dns-blocklists@latest/wildcard/gambling.medium-onlydomains.txt
clientLookup:
  upstream: 192.168.0.1
EOF
out=$(upgrade_lists "$cfg" 2>&1); got=$(cat "$cfg")
contains "upgrade_lists says so" "$out" "block subdomains"
contains "upgrade_lists ads" "$got" "dns-blocklists@latest/wildcard/pro.txt"
contains "upgrade_lists threats" "$got" "dns-blocklists@latest/wildcard/tif.txt"
contains "upgrade_lists adult" "$got" "dns-blocklists@latest/wildcard/nsfw.txt"
contains "upgrade_lists a list the user added" "$got" "dns-blocklists@latest/wildcard/gambling.medium.txt"
lacks "upgrade_lists leaves no domains-only HaGeZi list" "$got" "dns-blocklists@latest/wildcard/pro-onlydomains"
contains "upgrade_lists keeps another host's list" "$got" "https://example.org/my-onlydomains.txt"
contains "upgrade_lists keeps the rest" "$got" "  upstream: 192.168.0.1"
before=$(cat "$cfg")
eq "upgrade_lists a second time" "" "$(upgrade_lists "$cfg" 2>&1)"
eq "upgrade_lists a second time changes nothing" "$before" "$(cat "$cfg")"
eq "shipped config.yml needs no upgrade" "" "$(cp "$here/config/config.yml" "$work/shipped.yml" && upgrade_lists "$work/shipped.yml" 2>&1)"

# ---- upgrade_doh: a config.yml from before 0.4 gets the doh group, for kids devices; a reinstall changes nothing
grep -v -e 'doh' -e 'encrypted DNS servers' -e "the panel's setting" "$here/config/config.yml" > "$work/old.yml"
printf 'clientLookup:\n  upstream: 192.168.0.1\n' >> "$work/old.yml"
out=$(upgrade_doh "$work/old.yml" 2>&1); got=$(cat "$work/old.yml")
contains "upgrade_doh says so" "$out" "encrypted DNS"
eq "upgrade_doh gives the old file the shipped lists" \
  "$(sed -n '/^blocking:/,/^  blockType:/p' "$here/config/config.yml")" "$(sed -n '/^blocking:/,/^  blockType:/p' "$work/old.yml")"
contains "upgrade_doh keeps the rest" "$got" "  upstream: 192.168.0.1"
before=$(cat "$work/old.yml")
eq "upgrade_doh a second time" "" "$(upgrade_doh "$work/old.yml" 2>&1)"
eq "upgrade_doh a second time changes nothing" "$before" "$(cat "$work/old.yml")"
eq "shipped config.yml needs no doh upgrade" "" "$(cp "$here/config/config.yml" "$work/shipped-doh.yml" && upgrade_doh "$work/shipped-doh.yml" 2>&1)"
printf 'blocking:\n  clientGroupsBlock:\n    default: [ads]\n' > "$work/own.yml"
contains "upgrade_doh leaves a file of the user's own" "$(upgrade_doh "$work/own.yml" 2>&1)" "no doh list group"
eq "upgrade_doh does not edit it" "$(printf 'blocking:\n  clientGroupsBlock:\n    default: [ads]')" "$(cat "$work/own.yml")"

# ---- own_dir: the copy an install keeps acts on its own directory; a source checkout does not
srv=$work/srv/spikehog
mkdir -p "$srv/config" "$work/checkout"
cp "$here/install.sh" "$srv/install.sh"
cp "$here/install.sh" "$here/docker-compose.yml" "$work/checkout/"
printf 'SPIKEHOG_IMAGE=ghcr.io/appstead/spikehog:0.4.0\nTZ=UTC\n' > "$srv/.env"
eq "own_dir of an install" "$(cd "$srv" && pwd)" "$(own_dir "$srv/install.sh")"
eq "own_dir of a checkout" "" "$(own_dir "$work/checkout/install.sh")"
eq "own_dir under curl | sh" "" "$(own_dir sh)"
eq "a sourced copy takes its own directory" "$(cd "$srv" && pwd)" \
  "$(cd / && sh -c 'SPIKEHOG_INSTALL_SOURCED=1; unset SPIKEHOG_DIR; docker() { return 1; }; . "$0"; echo "$SPIKEHOG_DIR"' "$srv/install.sh")"

# ---- uninstall and switching between Docker and native. Every path is redirected before anything runs: the
# defaults may be this machine's own spikehog.
SPIKEHOG_DIR=$srv
# the functions the tests above replaced and unset
. "$here/install.sh"
set +e
NATIVE_DIR=$srv
UNITS=$work/units
SUDO='' ROOT=''
RESOLVED_DROPIN=$work/resolved.conf
SPIKEHOG_YES=1
mkdir -p "$UNITS"
calls=$work/calls
: > "$calls"
docker() { echo "docker $*" >> "$calls"; [ "$1 ${2:-}" != "compose version" ] || return 0; [ "${DOWN:-ok}" = ok ] || [ "$1" != compose ]; }
systemctl() { echo "systemctl $*" >> "$calls"; }
have() { [ "$1" = docker ] || command -v "$1" > /dev/null 2>&1; }
id() { if [ "${1:-}" = -u ]; then echo 0; else return 1; fi; }
gone() { [ ! -e "$1" ] && echo yes || echo no; }
cp "$here/docker-compose.yml" "$srv/docker-compose.yml"
cp "$here/config/config.yml" "$srv/config/config.yml"

DOWN=fail
out=$( (uninstall; echo rc=$?) 2>&1)
lacks "a failed uninstall is not a success" "$out" "rc=0"
eq "a failed uninstall keeps the compose file" no "$(gone "$srv/docker-compose.yml")"
DOWN=ok
out=$( (uninstall; echo rc=$?) 2>&1)
contains "uninstall in its own directory" "$out" "config kept in $srv/config"
contains "uninstall stops the containers" "$(cat "$calls")" "docker compose down"
eq "after an uninstall nothing is installed" "" "$(installed_mode)"
: > "$RESOLVED_DROPIN"
out=$( (uninstall; echo rc=$?) 2>&1)
lacks "nothing to uninstall: no success" "$out" "rc=0"
contains "nothing to uninstall: says where it looked" "$out" "$srv"
eq "nothing to uninstall: systemd-resolved is left alone" no "$(gone "$RESOLVED_DROPIN")"
rm -f "$RESOLVED_DROPIN"

SPIKEHOG_NATIVE=1 MODE=''
contains "Docker to native: accepted after an uninstall" "$( (choose_mode; echo "MODE=$MODE") 2>&1)" "MODE=native"
# NATIVE_DIR is /opt/spikehog on a real machine
MODE=native NATIVE_DIR=/opt/spikehog
printf '  mine:\n    - "/app/config/mine.txt"\n    - https://example.org/app/data/list.txt\n' >> "$srv/config/config.yml"
switch_layout "$srv/config/config.yml" > /dev/null
got=$(cat "$srv/config/config.yml")
contains "Docker to native: list path" "$got" "- /opt/spikehog/config/denylist.txt"
contains "Docker to native: journal path" "$got" "target: /opt/spikehog/data/querylog.db"
contains "Docker to native: a quoted path" "$got" '"/opt/spikehog/config/mine.txt"'
contains "Docker to native: a URL is not a path" "$got" "https://example.org/app/data/list.txt"
MODE=docker
switch_layout "$srv/config/config.yml" > /dev/null
eq "and back: the shipped paths" "$(grep -v '^#' "$here/config/config.yml" | grep /app/)" \
  "$(grep -v '^#' "$srv/config/config.yml" | grep ' /app/')"
eq "the right layout already: nothing to do" "" "$(switch_layout "$srv/config/config.yml")"
NATIVE_DIR=$srv SPIKEHOG_NATIVE='' MODE=''

: > "$calls"
(uninstall --purge) > /dev/null 2>&1
contains "purge after an uninstall still finds the data volume" "$(cat "$calls")" "docker compose -f $REMOVED_COMPOSE down --volumes"
eq "purge removes the directory" yes "$(gone "$srv")"

# ---- save_config: a full disk leaves config.yml as it was
mkdir -p "$srv/config"
printf 'old\n' > "$srv/config/config.yml"
tee() { printf 'ol' > "$1"; }
(save_config "$srv/config/config.yml" new) && fail "save_config: a cut-short write must fail"
eq "save_config: the file is untouched" old "$(cat "$srv/config/config.yml")"
eq "save_config: no leftovers" yes "$(gone "$srv/config/config.yml.new")"
unset -f tee
save_config "$srv/config/config.yml" new
eq "save_config" "new old" "$(cat "$srv/config/config.yml") $(cat "$srv/config/config.yml.bak")"

# ---- a native reinstall: the running services are touched only once everything is in place
MODE=native SERVICE_USER=nobody SPIKEHOG_VERSION=0.6.0 SPIKEHOG_SRC=$here
WORK=$work/unpacked
native_install() { # the main program's order, without the download and the checks
  : > "$calls"
  ( prepare_native; stop_updater
    if can_roll_back; then replace_native; else install_native; fi
    enable_native; start_updater ) > "$work/native-out" 2>&1
}
chown() { :; }
chmod() { command chmod "$@"; }
program() { printf '#!/bin/sh\n# release %s\nexit 0\n' "$1"; }
mkdir -p "$WORK/spikehog/bin" "$WORK/spikehog/systemd" "$WORK/spikehog/config"
for b in spikehog spikehog-dns spikehog-panel spikehog-dhcp; do program 0.6.0 > "$WORK/spikehog/bin/$b"; done
printf '#!/bin/sh\n' > "$WORK/spikehog/bin/spikehog-update"
cp "$here/linux/"* "$WORK/spikehog/systemd/"
cp "$here/config/"* "$WORK/spikehog/config/"
printf '0.6.0\n' > "$WORK/spikehog/VERSION"
mkdir -p "$srv/bin"
for b in spikehog spikehog-dns spikehog-panel; do program 0.4.0 > "$srv/bin/$b"; command chmod 755 "$srv/bin/$b"; done
printf '0.4.0\n' > "$srv/VERSION"
cp "$here/linux/"* "$UNITS/"
release_of() { sed -n 's/^# release //p' "$srv/bin/$1"; }

# a release whose updater cannot roll back: the copy fails
cp() { case "$*" in *bin/spikehog-dns*) return 1 ;; esac; command cp "$@"; }
native_install; rc=$?
[ "$rc" -ne 0 ] || fail "native: a failed copy must stop the installer"
for b in spikehog spikehog-dns spikehog-panel; do eq "native: a failed copy keeps bin/$b" 0.4.0 "$(release_of "$b")"; done
eq "native: a failed copy leaves nothing behind" "" "$(find "$srv" "$UNITS" -name '*.new')"
lacks "native: a failed copy leaves the services running" "$(grep -v spikehog-update "$calls")" "stop"
lacks "native: a failed copy restarts nothing" "$(cat "$calls")" "restart"
unset -f cp

# this release's updater does the reinstall; the health checks of 0.6.0 fail
cp "$here/update.sh" "$WORK/spikehog/bin/spikehog-update"
sys=$work/sys
mkdir -p "$sys"
printf '#!/bin/sh\necho "systemctl $*" >> "%s"\n' "$calls" > "$sys/systemctl"
printf '#!/bin/sh\n[ "$1" != -s ] || { echo Linux; exit 0; }\nexec /usr/bin/uname "$@"\n' > "$sys/uname"
command chmod 755 "$sys/systemctl" "$sys/uname"
printf '#!/bin/sh\n# release 0.6.0\nexit 1\n' > "$WORK/spikehog/bin/spikehog"
reinstall() { # with PATH and the updater's waits set for the test, in a subshell
  ( PATH="$sys:$PATH" SPIKEHOG_UPDATE_WAIT=0 SPIKEHOG_UPDATE_SETTLE=0
    export PATH SPIKEHOG_UPDATE_WAIT SPIKEHOG_UPDATE_SETTLE; native_install )
}
reinstall && fail "native: a release that does not come up must fail the installer"
contains "native: says the old release is back" "$(cat "$work/native-out")" "0.4.0 is back and running"
for b in spikehog spikehog-dns spikehog-panel; do eq "native: bin/$b is back" 0.4.0 "$(release_of "$b")"; done
eq "native: VERSION is back" 0.4.0 "$(cat "$srv/VERSION")"
lacks "native: the services were restarted, not stopped" "$(cat "$calls")" "stop spikehog-dns"
contains "native: updates from the panel work again" "$(cat "$calls")" "enable --quiet --now spikehog-update.path"
program 0.6.0 > "$WORK/spikehog/bin/spikehog"
reinstall || fail "native: a good reinstall failed: $(cat "$work/native-out")"
for b in spikehog spikehog-dns spikehog-panel spikehog-dhcp; do eq "native: bin/$b is new" 0.6.0 "$(release_of "$b")"; done
eq "native: one restart" 1 "$(grep -c 'systemctl restart' "$calls")"
unset -f chown chmod id have systemctl docker

# ---- SPIKEHOG_PANEL_TLS_LISTEN and SPIKEHOG_PANEL_HOSTS reach the container from .env
for v in SPIKEHOG_PANEL_HOSTS SPIKEHOG_PANEL_TLS_LISTEN; do
  contains "compose passes $v on" "$(cat "$here/docker-compose.yml")" "$v: \${$v:-}"
done
contains "archive: the installer the updater refreshes" "$(cat "$here/build-archive.sh")" 'spikehog/install.sh "$root/install.sh"'
contains "update path: an update that was cut short" "$(cat "$here/linux/spikehog-update.path")" "PathExists=/opt/spikehog/update/applying"
contains "update unit: may replace the units" "$(cat "$here/linux/spikehog-update.service")" "ReadWritePaths=/opt/spikehog /etc/systemd/system"

if [ "$failures" -gt 0 ]; then
  printf '%s failure(s)\n' "$failures"
  exit 1
fi
echo "install_test.sh: all passed"
