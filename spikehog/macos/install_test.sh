#!/bin/sh
# Tests for the macOS installer's pure helpers, on outputs captured from macOS tools.
#   sh spikehog/macos/install_test.sh
# Runs on any POSIX sh (Linux or macOS) and changes nothing.

set -u

here=$(cd "$(dirname "$0")" && pwd)

SPIKEHOG_INSTALL_SOURCED=1
# shellcheck source-path=SCRIPTDIR source=install.sh
. "$here/install.sh"
set +e

failures=0
fail() { failures=$((failures + 1)); printf 'FAIL: %s\n' "$*"; }
eq() { # eq <name> <want> <got>
  [ "$2" = "$3" ] || fail "$1: want [$2], got [$3]"
}

# ---- mac_arch: the archive names Go's architectures
eq "Apple silicon" arm64 "$(mac_arch arm64)"
eq "Intel" amd64 "$(mac_arch x86_64)"
mac_arch i386 > /dev/null && fail "i386 must be refused"

# ---- default_route: `route -n get default`
route_out='   route to: default
destination: default
       mask: default
    gateway: 192.168.0.1
  interface: en0
      flags: <UP,GATEWAY,DONE,STATIC,PRCLONING,GLOBAL>'
eq "gateway and interface" "192.168.0.1 en0" "$(printf '%s\n' "$route_out" | default_route)"
eq "a VPN route without a gateway" "- utun4" "$(printf '  interface: utun4\n' | default_route)"
eq "no default route" "" "$(printf 'route: writing to routing socket: not in table\n' | default_route)"

# ---- is_private_ip
for ip in 192.168.0.5 10.0.0.2 172.16.1.1 172.31.255.1 fd12:3456::1; do
  is_private_ip "$ip" || fail "$ip is a home-network address"
done
for ip in 172.32.0.1 8.8.8.8 2001:db8::1; do
  is_private_ip "$ip" && fail "$ip is not a home-network address"
done

# ---- holders: `lsof -F c` names each process once, spikehog's own left out
eq "other holders" "dnsmasq
mDNSResponder" "$(printf 'p88\ncmDNSResponder\nf9\np90\ncdnsmasq\nf4\nf5\np91\ncmDNSResponder\n' | holders)"
eq "a reinstall: spikehog holds its own ports" "" "$(printf 'p12\ncspikehog\nf7\np13\ncspikehog-panel\nf3\n' | holders)"
eq "nothing listening" "" "$(printf '' | holders)"

# ---- ac_value: `pmset -g custom` has one section per power source
pmset_out='Battery Power:
 Sleep On Power Button 1
 sleep                15
 displaysleep         15
AC Power:
 Sleep On Power Button 1
 autorestart          0
 sleep                1
 displaysleep         10'
eq "sleep on AC, not on battery" 1 "$(printf '%s\n' "$pmset_out" | ac_value sleep)"
eq "autorestart on AC" 0 "$(printf '%s\n' "$pmset_out" | ac_value autorestart)"
eq "a key this Mac lacks" "" "$(printf 'AC Power:\n sleep 0\n' | ac_value autorestart)"

# ---- free_id: the first id from 300 both users and groups leave free
eq "skips used user and group ids" 302 "$(printf '_a 300\nroot 0\n_b 301\nstaff 20\n' | free_id)"
eq "an empty directory" 300 "$(printf '' | free_id)"
seq 300 499 | awk '{ print "_u", $1 }' | free_id > /dev/null && fail "a full range must fail"

# ---- the commands the web UI shows must name what this installer installs
platform_ts=$here/../panel/web/src/lib/platform.ts
for want in "sudo -u $SERVICE_USER $DIR/bin/spikehog-panel" "system/$DNS_LABEL"; do
  grep -qF "$want" "$platform_ts" || fail "platform.ts does not name [$want]"
done
for label in $DNS_LABEL $PANEL_LABEL; do
  [ -f "$here/$label.plist" ] || fail "no $label.plist next to the installer"
  grep -q "<string>$label</string>" "$here/$label.plist" || fail "$label.plist has another Label"
  grep -q "<string>$SERVICE_USER</string>" "$here/$label.plist" || fail "$label.plist does not run as $SERVICE_USER"
done

# ---- the updater job: root, the panel's request, its log where only root writes
plist=$here/$UPDATE_LABEL.plist
grep -q "<string>$UPDATE_LABEL</string>" "$plist" || fail "$UPDATE_LABEL.plist has another Label"
grep -q "<key>UserName</key>" "$plist" && fail "$UPDATE_LABEL.plist must run as root"
grep -q "<string>$DIR/data/panel/update-request</string>" "$plist" || fail "$UPDATE_LABEL.plist does not watch the panel's request"
grep -q "<string>$DIR/bin/spikehog-update</string>" "$plist" || fail "$UPDATE_LABEL.plist does not run spikehog-update"
grep -q "<string>$LOGS/" "$plist" && fail "$UPDATE_LABEL.plist logs where the service account writes"
grep -q "$UPDATE_LABEL.plist" "$here/../build-archive.sh" || fail "build-archive.sh does not ship $UPDATE_LABEL.plist"

# ---- the panel job's environment: a reinstall keeps SPIKEHOG_PANEL_HOSTS (plutil exists only on macOS)
if command -v plutil > /dev/null 2>&1; then
  work=$(mktemp -d)
  plist=$work/$PANEL_LABEL.plist
  eq "no job yet: no hosts, and no error text taken for them" "" "$(panel_hosts "$plist")"
  cp "$here/$PANEL_LABEL.plist" "$plist"
  eq "the shipped job has no hosts" "" "$(panel_hosts "$plist")"
  SUDO=''
  set_panel_env "$plist" 8081 "panel.example.com,*.home.example" || fail "set_panel_env failed"
  eq "hosts read back" "panel.example.com,*.home.example" "$(panel_hosts "$plist")"
  eq "listen address" ":8081" "$(plutil -extract EnvironmentVariables.SPIKEHOG_PANEL_LISTEN raw -o - "$plist")"
  # an update must not move the panel back to 8080, where another program may listen
  eq "a reinstall keeps the port" 8081 "$(SPIKEHOG_PANEL_PORT='' && choose_panel_port "$plist" && echo "$SPIKEHOG_PANEL_PORT")"
  eq "a port asked for wins" 9090 "$(SPIKEHOG_PANEL_PORT=9090 && choose_panel_port "$plist" && echo "$SPIKEHOG_PANEL_PORT")"
  eq "no job yet: the default port" 8080 "$(SPIKEHOG_PANEL_PORT='' && choose_panel_port "$work/none.plist" && echo "$SPIKEHOG_PANEL_PORT")"
  for bad in abc 080 70000; do
    (SPIKEHOG_PANEL_PORT=$bad && choose_panel_port "$plist") > /dev/null 2>&1 && fail "port $bad must be refused"
  done
  set_panel_env "$plist" 8080 "it's \"quoted\"" || fail "a value with quotes must be stored as is"
  eq "quotes stored as is" "it's \"quoted\"" "$(panel_hosts "$plist")"
  plutil -lint "$plist" > /dev/null || fail "the edited plist is not valid"
  rm -rf "$work"
fi

# ---- upgrade_lists: an older config.yml gets HaGeZi's "*.domain" lists; everything else in it is kept
contains() { # contains <name> <haystack> <needle>
  case $2 in *"$3"*) ;; *) fail "$1: [$3] not in [$2]" ;; esac
}
lacks() { # lacks <name> <haystack> <needle>
  case $2 in *"$3"*) fail "$1: [$3] should not be in [$2]" ;; esac
}
work=$(mktemp -d)
SUDO=''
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
eq "shipped config.yml needs no upgrade" "" "$(cp "$here/../config/config.yml" "$work/shipped.yml" && upgrade_lists "$work/shipped.yml" 2>&1)"

# ---- upgrade_doh: a config.yml from before 0.4 gets the doh group, for kids devices; a reinstall changes nothing
grep -v -e 'doh' -e 'encrypted DNS servers' -e "the panel's setting" "$here/../config/config.yml" > "$work/old.yml"
printf 'clientLookup:\n  upstream: 192.168.0.1\n' >> "$work/old.yml"
out=$(upgrade_doh "$work/old.yml" 2>&1); got=$(cat "$work/old.yml")
contains "upgrade_doh says so" "$out" "encrypted DNS"
eq "upgrade_doh gives the old file the shipped lists" \
  "$(sed -n '/^blocking:/,/^  blockType:/p' "$here/../config/config.yml")" "$(sed -n '/^blocking:/,/^  blockType:/p' "$work/old.yml")"
contains "upgrade_doh keeps the rest" "$got" "  upstream: 192.168.0.1"
before=$(cat "$work/old.yml")
eq "upgrade_doh a second time" "" "$(upgrade_doh "$work/old.yml" 2>&1)"
eq "upgrade_doh a second time changes nothing" "$before" "$(cat "$work/old.yml")"
eq "shipped config.yml needs no doh upgrade" "" "$(cp "$here/../config/config.yml" "$work/shipped-doh.yml" && upgrade_doh "$work/shipped-doh.yml" 2>&1)"
printf 'blocking:\n  clientGroupsBlock:\n    default: [ads]\n' > "$work/own.yml"
contains "upgrade_doh leaves a file of the user's own" "$(upgrade_doh "$work/own.yml" 2>&1)" "no doh list group"
eq "upgrade_doh does not edit it" "$(printf 'blocking:\n  clientGroupsBlock:\n    default: [ads]')" "$(cat "$work/own.yml")"
rm -rf "$work"

# ---- the CA fingerprint: read as the service account, printed with the HTTPS address
sudo() { [ "$1 $2 $3 $4" = "-u $SERVICE_USER $DIR/bin/spikehog-panel ca-fingerprint" ] && printf '%s\n' "$FP"; }
FP=AB:CD:EF:01:23:45:67:89:AB:CD:EF:01:23:45:67:89:AB:CD:EF:01:23:45:67:89:AB:CD:EF:01:23:45:67:89
read_ca_fingerprint
[ "$CA_FINGERPRINT" = "$FP" ] || fail "fingerprint not read: [$CA_FINGERPRINT]"
LAN_IP=192.168.1.30 SETUP_CODE=''
out=$(next_steps)
contains "HTTPS address on the LAN IP" "$out" "https://192.168.1.30:8443"
contains "fingerprint shown" "$out" "$FP"
FP='not a fingerprint'
read_ca_fingerprint
[ -z "$CA_FINGERPRINT" ] || fail "a bad fingerprint was kept: [$CA_FINGERPRINT]"
lacks "no HTTPS address without a fingerprint" "$(next_steps)" "https://"
unset -f sudo

if [ "$failures" -gt 0 ]; then
  printf '%s failure(s)\n' "$failures"
  exit 1
fi
echo "macos/install_test.sh: all passed"
