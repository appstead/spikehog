#!/bin/sh
# Tests for the macOS installer's pure helpers, on outputs captured from macOS tools.
#   sh spikehog/macos/install_test.sh
# Runs on any POSIX sh (Linux or macOS); it changes nothing outside a temporary directory.
# Variables and functions here are read by the sourced install.sh, which shellcheck cannot follow.
# shellcheck disable=SC2034,SC2329,SC2317,SC1091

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

# ---- holders: `lsof -F cn` names each server once, spikehog's own left out
eq "other holders" "dnsmasq
mDNSResponder" "$(printf 'p88\ncmDNSResponder\nf9\nn*:53\np90\ncdnsmasq\nf4\nn127.0.0.1:53\nf5\nn[::1]:53\np91\ncmDNSResponder\nf6\nn*:53\n' | holders 53)"
eq "a client of another machine's DNS is no holder" "" \
  "$(printf 'p70\ncGoogle Chrome Helper\nf21\nn192.168.0.20:51234->8.8.8.8:53\nf22\nn[fd12::20]:51300->[fd12::1]:53\n' | holders 53)"
eq "a client next to a server" "dnsmasq" \
  "$(printf 'p70\ncfirefox\nf21\nn192.168.0.20:51234->8.8.8.8:53\np90\ncdnsmasq\nf4\nn*:53\n' | holders 53)"
eq "another port that ends the same" "" "$(printf 'p90\ncmdns\nf4\nn*:5353\nf5\nn*:1053\n' | holders 53)"
eq "a reinstall: spikehog holds its own ports" "" "$(printf 'p12\ncspikehog\nf7\nn*:53\np13\ncspikehog-panel\nf3\nn*:53\n' | holders 53)"
eq "nothing listening" "" "$(printf '' | holders 53)"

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
sed -n '/<key>RunAtLoad/{n;p;}' "$plist" | grep -q '<true/>' || fail "$UPDATE_LABEL.plist misses a request written before a restart"
grep -q "<string>$DIR/bin/spikehog-update</string>" "$plist" || fail "$UPDATE_LABEL.plist does not run spikehog-update"
grep -q "<string>$LOGS/" "$plist" && fail "$UPDATE_LABEL.plist logs where the service account writes"
grep -q "$UPDATE_LABEL.plist" "$here/../build-archive.sh" || fail "build-archive.sh does not ship $UPDATE_LABEL.plist"

# ---- the panel job's environment: a reinstall keeps the user's settings (plutil exists only on macOS)
if command -v plutil > /dev/null 2>&1; then
  work=$(mktemp -d)
  plist=$work/$PANEL_LABEL.plist
  value() { plutil -extract "EnvironmentVariables.$1" raw -o - "$plist"; }
  shipped() { cp "$here/$PANEL_LABEL.plist" "$work/new.plist"; }
  shipped
  panel_job "$plist" "$work/new.plist" 8081 || fail "panel_job without an installed job failed"
  mv "$work/new.plist" "$plist"
  eq "no job yet: the shipped one, with the port" ":8081 " "$(value SPIKEHOG_PANEL_LISTEN) $(value SPIKEHOG_PANEL_HOSTS)"
  plutil -replace EnvironmentVariables.SPIKEHOG_PANEL_HOSTS -string 'panel.example.com,*.home.example' "$plist"
  plutil -replace EnvironmentVariables.SPIKEHOG_PANEL_TLS_LISTEN -string off "$plist"
  plutil -replace EnvironmentVariables.OWN -string "it's \"quoted\" & <odd>" "$plist"
  shipped
  panel_job "$plist" "$work/new.plist" 8081 || fail "panel_job over an installed job failed"
  mv "$work/new.plist" "$plist"
  eq "a reinstall keeps the hosts" "panel.example.com,*.home.example" "$(value SPIKEHOG_PANEL_HOSTS)"
  eq "a reinstall keeps HTTPS off" off "$(value SPIKEHOG_PANEL_TLS_LISTEN)"
  eq "a value with quotes is kept as it is" "it's \"quoted\" & <odd>" "$(value OWN)"
  eq "listen address" ":8081" "$(value SPIKEHOG_PANEL_LISTEN)"
  # an update must not move the panel back to 8080, where another program may listen
  eq "a reinstall keeps the port" 8081 "$(SPIKEHOG_PANEL_PORT='' && choose_panel_port "$plist" && echo "$SPIKEHOG_PANEL_PORT")"
  eq "a port asked for wins" 9090 "$(SPIKEHOG_PANEL_PORT=9090 && choose_panel_port "$plist" && echo "$SPIKEHOG_PANEL_PORT")"
  eq "no job yet: the default port" 8080 "$(SPIKEHOG_PANEL_PORT='' && choose_panel_port "$work/none.plist" && echo "$SPIKEHOG_PANEL_PORT")"
  for bad in abc 080 70000; do
    (SPIKEHOG_PANEL_PORT=$bad && choose_panel_port "$plist") > /dev/null 2>&1 && fail "port $bad must be refused"
  done
  plutil -lint "$plist" > /dev/null || fail "the edited plist is not valid"
  rm -rf "${work:?}"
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
rm -rf "${work:?}"

# ---- unload: waits until launchd has let the job go, or a bootstrap right after it fails
launchctl() {
  case $1 in
    print) [ "$left" -gt 0 ] && left=$((left - 1)) ;;
    bootout) echo bootout ;;
  esac
}
sleep() { :; }
SUDO='' left=3
unload some.job > /dev/null || fail "unload: the job went, after a while"
left=1000
unload some.job > /dev/null 2>&1 && fail "unload: a job that stays is a failure"
unset -f launchctl sleep

# ---- a failed copy stops the installer before any service is touched; the order in the main program pins it
main=$(sed -n '/^# ---------- main/,$p' "$here/install.sh")
eq "files first, then the services" "install_files stop_services start_services" \
  "$(printf '%s\n' "$main" | grep -oE '(install_files|stop_services|start_services)' | tr '\n' ' ' | sed 's/ $//')"

# ---- a whole reinstall, with every path redirected: DIR's default may be this Mac's own spikehog
if command -v plutil > /dev/null 2>&1; then
  work=$(mktemp -d)
  keep="$DIR $DAEMONS $LOGS $FIREWALL"
  DIR=$work/opt DAEMONS=$work/daemons LOGS=$work/logs FIREWALL=$work/firewall
  WORK=$work/unpacked GATEWAY=192.168.0.1 SPIKEHOG_PANEL_PORT=8081
  # the updater runs as its own process, so the tools it uses are programs
  mkdir -p "$work/bin" "$work/loaded" "$DAEMONS" "$WORK/spikehog/bin" "$WORK/spikehog/launchd" "$WORK/spikehog/config"
  cat > "$work/bin/launchctl" << EOF
#!/bin/sh
echo "launchctl \$*" >> "$work/calls"
case \$1 in
  print) [ -e "$work/loaded/\${2#system/}" ] ;;
  bootout) rm -f "$work/loaded/\${2#system/}" ;;
  bootstrap) n=\${3##*/}; : > "$work/loaded/\${n%.plist}" ;;
esac
EOF
  printf '#!/bin/sh\nexit 0\n' > "$FIREWALL"
  chmod 755 "$work/bin/launchctl" "$FIREWALL"
  chown() { :; }
  # install -m <mode> -o root -g wheel <from> <to>, without root; fails for a file named in $FULL
  install() { case $8 in *"$FULL"*) return 1 ;; esac; cp "$7" "$8" && chmod "$2" "$8"; }
  FULL='nothing'
  program() { printf '#!/bin/sh\n# release %s\nexit %s\n' "$1" "$2"; }
  release() { # release <version> <health check's exit code>
    for b in spikehog spikehog-dns spikehog-panel; do program "$1" "$2" > "$WORK/spikehog/bin/$b"; chmod 755 "$WORK/spikehog/bin/$b"; done
    cp "$here/../update.sh" "$WORK/spikehog/bin/spikehog-update"
    cp "$here/install.sh" "$WORK/spikehog/install.sh"
    cp "$here/"*.plist "$WORK/spikehog/launchd/"
    cp "$here/../config/"* "$WORK/spikehog/config/"
    printf '%s\n' "$1" > "$WORK/spikehog/VERSION"
  }
  run_install() { # the main program's order, without the download and the checks
    : > "$work/calls"
    ( PATH="$work/bin:$PATH" SPIKEHOG_UPDATE_WAIT=0 SPIKEHOG_UPDATE_SETTLE=0
      export PATH SPIKEHOG_UPDATE_WAIT SPIKEHOG_UPDATE_SETTLE
      prepare_files; stop_updater
      if can_roll_back; then replace_release; else install_files; stop_services; start_services; fi
      start_updater ) > "$work/out" 2>&1
  }
  release_of() { sed -n 's/^# release //p' "$DIR/bin/$1"; }

  release 0.4.0 0
  run_install || fail "first install failed: $(cat "$work/out")"
  eq "first install: the program" 0.4.0 "$(release_of spikehog-dns)"
  contains "first install: device names from the router" "$(cat "$DIR/config/config.yml")" "upstream: 192.168.0.1"
  contains "first install: the DNS job is loaded" "$(cat "$work/calls")" "bootstrap system $DAEMONS/$DNS_LABEL.plist"

  release 0.6.0 1
  run_install && fail "a release that does not come up must fail the installer"
  contains "says the old release is back" "$(cat "$work/out")" "0.4.0 is back and running"
  eq "the old program is back" 0.4.0 "$(release_of spikehog-dns)"
  eq "the updater runs again" yes "$([ -e "$work/loaded/$UPDATE_LABEL" ] && echo yes || echo no)"
  lacks "an unchanged DNS job is restarted, never unloaded" "$(cat "$work/calls")" "bootout system/$DNS_LABEL"

  release 0.6.0 0
  SPIKEHOG_PANEL_PORT=9090
  run_install || fail "a good reinstall failed: $(cat "$work/out")"
  eq "a good reinstall: the program" 0.6.0 "$(release_of spikehog-dns)"
  eq "a good reinstall: the new port" :9090 \
    "$(plutil -extract EnvironmentVariables.SPIKEHOG_PANEL_LISTEN raw -o - "$DAEMONS/$PANEL_LABEL.plist")"

  # a release without an updater that can roll back: a full disk leaves the old one whole, and running
  release 0.4.0 0
  printf '#!/bin/sh\n' > "$WORK/spikehog/bin/spikehog-update"
  FULL=bin/spikehog-panel
  run_install && fail "a failed copy must stop the installer"
  for b in spikehog spikehog-dns spikehog-panel; do eq "a failed copy keeps bin/$b" 0.6.0 "$(release_of "$b")"; done
  lacks "a failed copy leaves DNS running" "$(cat "$work/calls")" "system/$DNS_LABEL"
  unset -f chown install
  # shellcheck disable=SC2086
  set -- $keep
  DIR=$1 DAEMONS=$2 LOGS=$3 FIREWALL=$4
  rm -rf "${work:?}"
fi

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
