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
lacks "HTTPS off: no HTTPS address" "$(next_steps)" "https://"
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

if [ "$failures" -gt 0 ]; then
  printf '%s failure(s)\n' "$failures"
  exit 1
fi
echo "install_test.sh: all passed"
