<h1>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="spikehog/docs/assets/banner-dark.jpg">
    <img alt="spikehog" src="spikehog/docs/assets/banner-light.jpg">
  </picture>
</h1>

A network-wide blocker for ads, trackers, phishing and malware. It runs on any
always-on Linux machine at home (a Raspberry Pi, a mini-PC, an old laptop, a NAS), in Docker or without it,
or natively on a Mac that stays on (a Mac mini, an iMac), and every device on the network is protected once the router hands out its address as the DNS server.
Nothing needs to be installed on phones, TVs or laptops. A web panel shows what is blocked and
lets you allow a site in one click.

How it works: devices ask spikehog to resolve names. Names on the blocklists get `0.0.0.0`,
everything else is resolved over encrypted DNS (DNS-over-HTTPS) through Quad9 and Cloudflare,
which filter malware on their side too.

Out of the box:

- **~1.07 million blocked domains**: [HaGeZi Multi PRO](https://github.com/hagezi/dns-blocklists)
  (ads, trackers, telemetry) and HaGeZi Threat Intelligence Feeds (phishing, malware, scams, C&C),
  refreshed every 6 hours. The last good copy is kept on disk, so a list host going down
  changes nothing.
- **Encrypted upstreams**: your provider no longer sees which sites you visit.
- **A kids profile** for chosen devices: adult sites blocked and safe search forced on Google,
  YouTube, Bing and DuckDuckGo, and no encrypted DNS of their own to go around it; per device also
  social networks, games, gambling or video, and a schedule that turns their internet off at bedtime
  (see [Kids devices](#kids-devices)).
- **Bypass protection**: Firefox's built-in DNS-over-HTTPS and iCloud Private Relay are told to use
  the network's DNS (see [Bypass protection](#bypass-protection)).
- **DNS rebinding protection**, a response cache with prefetching, and a 7-day query log that
  never leaves the machine.
- **Small**: a ~25 MB download for amd64, arm64, armv7 and armv6; the DNS server and the panel
  together use about 130 MB of RAM.

spikehog is built on [Blocky](https://github.com/0xERR0R/blocky) (Apache-2.0): the DNS engine
is Blocky's, and spikehog adds the web panel, the defaults and the installer
(see [What spikehog adds](#what-spikehog-adds)). Every [Blocky option](docs/configuration.md)
works in spikehog's `config.yml`.

**Contents:** [Install](#install) · [First run](#first-run) · [Point the network at it](#point-the-network-at-it) ·
[Using the panel](#using-the-panel) · [Kids devices](#kids-devices) ·
[Bypass protection](#bypass-protection) · [Files and commands](#files-and-commands) ·
[When something does not work](#when-something-does-not-work) · [Update and uninstall](#update-and-uninstall) ·
[Development](#development)

## Install

You need a Linux machine that stays on (it becomes the network's DNS server), with:

- Docker and the Docker Compose plugin (`curl -fsSL https://get.docker.com | sh`), or no Docker at all: then
  the installer offers to install spikehog natively, see [Without Docker](#without-docker);
- ports **53** (DNS) and **8080** (panel) free on it;
- a fixed address on the home network (reserve it in the router, see below).

On that machine:

```sh
curl -fsSL https://raw.githubusercontent.com/appstead/spikehog/main/spikehog/install.sh | sh
```

The installer:

1. checks the CPU architecture, Docker and Docker Compose (the v2 plugin, or `docker-compose` 1.27 or
   newer), and that the machine's address is a private one: spikehog is for a home network, and on a public
   address it would be an open resolver (`SPIKEHOG_ALLOW_PUBLIC=1` overrides this);
2. checks that port 53 and the panel's port, 8080, are free. On Ubuntu and Debian, `systemd-resolved` holds port 53: the
   installer asks, and turns its stub listener off only after the image is downloaded (uninstalling
   turns it back on);
3. puts `docker-compose.yml`, `config/` and a copy of `install.sh` into `/opt/spikehog`, keeping your
   config on a reinstall;
4. starts the DNS server and the panel, waits until both answer, and prints the address to give the
   router, the panel's address and the one-time setup code the panel asks for with the first password.

It installs one release: the files and the image come from the same version (`SPIKEHOG_VERSION`, by
default the one the installer was released with).

Its only question is the one about `systemd-resolved` (and, on a public address, whether to go on);
`SPIKEHOG_YES=1` answers the first yes, and `SPIKEHOG_DIR` installs somewhere other than `/opt/spikehog`
(Docker only). To update such an install, name the directory again, or a second spikehog would go into
`/opt/spikehog`: `curl -fsSL … | SPIKEHOG_DIR=/srv/spikehog sh`. Its own copy, `/srv/spikehog/install.sh`,
knows where it lies: `sh /srv/spikehog/install.sh uninstall` needs no variable.

With [Claude Code](https://claude.com/claude-code): copy
[`spikehog/integrations/claude-code/skills/spikehog-install/`](spikehog/integrations/claude-code/skills/spikehog-install)
to `~/.claude/skills/` and ask it to install spikehog on `pi@192.168.0.42` (your machine's SSH address). It
logs in with your SSH key, checks the machine, runs the installer once you agree, checks that DNS answers and
walks you through the router; passwords stay with you.

Or by hand: copy [`spikehog/docker-compose.yml`](spikehog/docker-compose.yml) and
[`spikehog/config/`](spikehog/config) to a folder and run `docker compose up -d` there.

### Without Docker

On a Linux machine with systemd (Debian, Ubuntu, Raspberry Pi OS, Fedora, Arch) and no Docker, the same
command offers to install spikehog natively: no Docker to install, and less memory, which counts on a
Raspberry Pi Zero. `SPIKEHOG_NATIVE=1` chooses it where Docker is installed too. The installer then:

1. checks the address and the ports as above (turning the `systemd-resolved` stub off the same way);
2. downloads the release's Linux archive (amd64, arm64, armv7 or armv6) and checks it against the release's
   `SHA256SUMS`;
3. creates the system account `spikehog`, puts the programs into `/opt/spikehog/bin`, the config into
   `/opt/spikehog/config` (kept on a reinstall) and the data into `/opt/spikehog/data`;
4. starts two systemd services, `spikehog-dns` and `spikehog-panel`, which start at boot and restart if they
   stop. They run as `spikehog`, not root: the DNS server gets only the right to use port 53, and both
   may write only to `/opt/spikehog/data`.

A machine has one or the other. To switch, uninstall first, then install with `SPIKEHOG_NATIVE=1` (or `0` for
Docker). Your config is kept and its paths are changed for the new layout; the data is not moved, because
Docker keeps it in a volume, so download a backup first (*Settings → System*) and restore it afterwards. The
journal starts again. OpenRC systems such as Alpine use Docker.

### On a Mac

The same command installs spikehog natively on macOS 12 or newer (Apple silicon or Intel), without
Docker: Docker Desktop runs containers in a VM, which would show every device as one address. The
installer hands over to [`spikehog/macos/install.sh`](spikehog/macos/install.sh), which:

1. checks the address (a private one, as on Linux), warns on a laptop (a Mac that sleeps or leaves home
   takes the network's DNS with it) and checks that ports 53 and 8080 are free (Internet Sharing,
   dnsmasq or Docker Desktop can hold 53; `SPIKEHOG_PANEL_PORT=8081` moves the panel, and updates keep it there);
2. downloads the release's macOS archive and checks it against the release's `SHA256SUMS`;
3. creates the hidden service account `_spikehog`, puts the programs into `/opt/spikehog/bin`, the config
   into `/opt/spikehog/config` (kept on a reinstall) and the data into `/opt/spikehog/data`;
4. starts two launchd services, `io.github.appstead.spikehog.dns` and `.panel`, which start with the Mac
   and restart if they stop; lets them through the macOS firewall when it is on;
5. asks to keep the Mac awake on power and to start it again after a power cut (uninstall puts the old
   settings back), then waits until both services answer and prints the setup code.

It asks for the administrator password once.

### Where it runs

| Host | |
|---|---|
| Linux: Raspberry Pi, mini-PC, laptop, server | ✅ With Docker, or [without](#without-docker) on systemd |
| NAS: Synology, QNAP, TrueNAS, Unraid | ✅ If the NAS already uses port 53, give the container its own LAN address with a `macvlan` network |
| macOS 12+ (Mac mini, iMac, Mac Studio) | ✅ Natively, see [On a Mac](#on-a-mac). A laptop works too, but the network loses DNS whenever it sleeps or leaves home |
| Windows (Docker Desktop) | Only to try it out: Docker runs in a VM there, so every device shows up as one IP |

## First run

Open `http://<spikehog address>:8080` from any device on the network. The panel speaks English and
Ukrainian: the browser's language picks one (Ukrainian when the browser lists it), and *Settings → Language*
changes it; notifications and the weekly report follow that choice.
A three-step wizard starts:

1. **Password** (at least 10 characters), with the setup code the installer printed, so that no one
   else on the network can set it first. Blocking works without it; the password keeps others from
   changing the settings.
2. **Router**: step-by-step instructions with spikehog's address filled in, for TP-Link, ASUS,
   Keenetic, MikroTik or any other router. To protect a single device instead of the whole
   network, there are instructions for Android, iPhone, Windows and macOS.
3. **Check**: waits until the blocklists are loaded, this device's queries reach spikehog and
   other devices show up. You can skip it: devices appear in the panel by themselves.

<p align="center"><img src="spikehog/docs/assets/screens/setup.jpg" alt="The first-run wizard: the setup code and the panel password" width="760"></p>

## Point the network at it

In the router's DHCP settings, set **Primary DNS** to the spikehog machine's address and leave
**Secondary DNS empty**: devices use the secondary at random, and those queries would skip the
blocking. Reserve that address for the machine in the router too, so it never changes.

On a TP-Link Archer: *Advanced → Network → DHCP Server*, then *Address Reservation* on the same
page. Devices switch over when they reconnect to Wi-Fi.

Check from any device: `nslookup ad.ar.doubleclick.net <spikehog address>` should answer `0.0.0.0`.

**IPv6.** If the router gives devices IPv6 addresses, it can also announce an IPv6 DNS server (its
own or the provider's). Devices prefer it and skip spikehog. In the router's IPv6 / LAN settings,
either set the IPv6 DNS to the spikehog machine's IPv6 address or stop announcing a DNS server
there. Turning IPv6 off on the home network works too.

### When the router will not change its DNS server

Many ISP routers lock the DNS field. spikehog can then hand out the addresses itself (Docker and Linux; not
on a Mac): *Settings → DHCP server → Set up DHCP*.

1. Turn DHCP off in the router (*LAN* or *DHCP Server*). Two DHCP servers on one network hand out
   clashing addresses.
2. *Check the network*: spikehog asks the network for a DHCP server and refuses to go on while one answers.
3. Check the values it read from the network (range `.100`–`.199` of a `/24`, the router as the gateway,
   spikehog as the DNS server, 12-hour leases) and press *Turn on DHCP*.

Devices pick spikehog up as they renew their address; reconnecting to Wi-Fi does it at once. Their own host
names show up in *Devices*, and a device's card can keep it on one address (*Fixed address*). While it
serves, spikehog checks for another DHCP server every hour and sends a notification if one appears. The DHCP
server runs apart from the panel (`spikehog-dhcp`, started by the DNS service) and keeps its leases in
`data/dhcp/leases.json`, so a restart reissues the same addresses. Its settings are not in a backup.

To go back, turn DHCP on in the router first, then *Turn off* on the card.

### A second spikehog as a standby

If the board running spikehog stops, the network loses DNS. A second install (a NAS, an old laptop) can stand
by: the router hands it out as the second DNS server, and it filters the same way.

1. On the primary: *Settings → Access for AI assistants → New token*, access *Standby server*.
2. On the second spikehog: *Settings → Standby server*: the primary's address (its HTTPS port, 8443
   unless changed) and the token. It shows the primary's certificate fingerprint: compare it
   with the one on the primary (*Settings → HTTPS*) and confirm. The token is sent only after that.
3. In the router, set the second DNS server to the standby's address.

The standby copies the rules, devices, profiles, schedules, quarantine mode and DNS settings every 5 minutes
and replaces its own with them; it refuses changes to those (make them on the primary). Each keeps its own
journal, and the primary's overview shows whether the standby keeps up and answers DNS. Both must run the
same release; they refuse to sync otherwise. Schedules follow each machine's clock: the standby warns when
the clocks differ.

## Using the panel

The panel lives at `http://<spikehog address>:8080`, on a phone as well as on a computer, in a
light or a dark theme.

<p align="center"><img src="spikehog/docs/assets/screens/overview.jpg" alt="Overview: queries, blocked, threats and devices for the last 24 hours" width="900"></p>

- **Overview** — the last 24 hours: queries, how many were blocked, threats stopped, active
  devices, activity per hour, the most blocked domains, the busiest devices and the blocklists.
- **Pause** — the button at the top stops blocking for 5 minutes, 30 minutes, 1 hour or 8 hours,
  then it comes back on by itself; the switch in the sidebar pauses for 5 minutes. Handy to tell
  whether spikehog is the reason a site does not open.
- **Journal** — every query from every device, live. Filter by blocked, threats or allowed, by
  device and by period (hour, day, 7 days), or search a domain. Open a blocked row to see which
  list blocked it and allow it: the change works within a second.
- **Lists** — the blocklists with their size and last refresh (*refresh now* is there), and your
  own rules: domains always allowed and always blocked, which beat every list. Rules from
  `config/allowlist.txt` and `config/denylist.txt` are shown read-only. *Why does a site not work?* on top
  takes an address and a device and says what blocks it there (a list, your rule, the device's IoT list,
  quarantine or schedule, or nothing at all), with the fix for that cause; *Check it now* on a blocked
  journal row opens it. Its lookups show in the journal as queries from the spikehog machine.
- **Devices** — every device that used spikehog, known by its MAC address so it keeps its name when
  its IP changes. Until you name one, it shows the name the router gives it, else the brand its MAC
  address belongs to ("Apple device"; a phone's private Wi-Fi address names none). Give devices names, and set the **kids profile** on children's devices, with
  categories and a schedule if you like. *Export* saves the names, kinds, profiles, categories and
  schedules in a file; *Import* gives them to the same devices on another install
  (found by MAC address, or by IP address without one) and leaves rules and settings alone.
  *Pause* on a card takes any device off the internet for 15 minutes to 2 hours (*Resume* ends it
  sooner); *Pause a group* does it for every device of one type ("dinner, all phones offline"). The
  router and the machine spikehog runs on are marked on their cards, a pause by type leaves them out,
  and pausing one on its own asks twice: when the router forwards every device's queries, its pause
  takes the whole network offline. Pausing the device you are on warns you first; the panel still
  opens at spikehog's IP address.
- **Settings** — where allowed queries go (Quad9 + Cloudflare Security, Cloudflare, Google, or
  your own DoH / DoT / plain DNS server), the answer to a blocked query (`0.0.0.0` or NXDOMAIN),
  how often lists refresh, DNS rebinding protection, cache prefetching, blocking DNS bypass for every
  device, how long the journal is kept (1, 7 or 30 days), and the panel password. Applying them restarts the DNS server, which
  takes a few seconds.
- **Backups** — *Settings → System → Export* saves your rules, devices and settings in one file (not the
  password), and *Import* restores one. Every night at 03:00 (the machine's local time; later that day if
  it was off) spikehog also saves one by itself in `data/panel/backups/` and keeps the last 7: *Nightly
  backups* lists them, to download or restore. They sit on the same disk, so keep an exported copy
  elsewhere too.

<p align="center"><img src="spikehog/docs/assets/screens/journal.jpg" alt="Journal: every query with its device and result" width="900"></p>

The panel is the only way into spikehog from the network. The DNS server's own API on port 4000
has no password, so it listens on the spikehog machine only.

## HTTPS for the panel

The panel also answers on `https://<spikehog address>:8443`, so the password and the session cookie do
not cross the Wi-Fi in the clear. No public certificate authority can sign a certificate for a home
address, so spikehog makes its own: a small CA kept in `/app/data/panel/tls/` (mode 0600), and a certificate
for the machine's names and addresses that it renews by itself. The installer prints the CA's SHA-256
fingerprint, and the setup screen shows it too.

The CA can only sign local names (`localhost`, the machine's name, `*.local`, `*.lan`, `*.home.arpa`,
`*.internal`) and private addresses: trusting it cannot make a device accept a fake certificate for a
real website, even if its key leaked.

To trust it, sign in to the panel, open **Settings → HTTPS → Download the certificate** on each device
and check the fingerprint before installing:

- **iPhone, iPad**: open the file in Safari and allow the profile, install it in *Settings → General →
  VPN & Device Management*, then turn it on in *Settings → General → About → Certificate Trust Settings*.
- **Android**: *Settings → Security → Encryption & credentials → Install a certificate → CA certificate*
  (the names differ between makers; search the settings for "certificate").
- **Windows**: open the file → *Install Certificate* → *Local Machine* → *Trusted Root Certification
  Authorities*. **macOS**: open it in Keychain Access (the *System* keychain) and set it to *Always Trust*.
  **Firefox** keeps its own list: *Settings → Privacy & Security → Certificates → View Certificates →
  Authorities → Import*.

Once every device you use opens the HTTPS address without a warning, turn on **HTTPS only**: plain
HTTP then only redirects (except `/healthz`). It can be turned on only from a page opened over HTTPS, and
the redirect stops by itself if the HTTPS server cannot start. **HSTS** makes browsers refuse plain HTTP
for a year; turn it on only after HTTPS has worked for a while, since a browser that stops trusting the
certificate would be locked out.

Locked out anyway? On the machine run `docker exec spikehog-panel /app/spikehog-panel allow-http`
(native: `sudo -u spikehog /opt/spikehog/bin/spikehog-panel allow-http`, on a Mac with `_spikehog`): it turns
both off. `SPIKEHOG_PANEL_TLS_LISTEN` moves HTTPS to another address (`:9443`) or turns it off (`off`): a line
in `/opt/spikehog/.env` under Docker, then `docker compose up -d`; for a native install see
[Files and commands](#files-and-commands). Updates keep it. A
backup does not carry these two switches or the CA: each machine keeps its own.

## Passkeys

Log in with Face ID, Touch ID, Windows Hello or a security key instead of typing the password: a passkey
cannot be guessed, and a fake page cannot catch it. Add one in **Settings → Passkey → Add**; the
panel asks for its password once more, so nobody can slip in a passkey of their own from a session left
open. Then **Log in with a passkey** on the login page.

- A passkey belongs to the name you opened the panel by: browsers allow passkeys only for names, over HTTPS
  (see [HTTPS for the panel](#https-for-the-panel)), so open `https://<machine name>.local:8443`, not
  `https://192.168.1.20:8443`. A passkey made there does not work on another name of the same machine.
- The password stays as a way in. A refused passkey counts against the same limit as a wrong password.
- `reset-password` on the machine removes every passkey along with the password; a backup does not carry
  them. The key itself stays on your phone or computer until you delete it in its password settings.

## Local names

`http://nas.lan` instead of `http://192.168.0.10`: *Settings → Local names → Add* gives a device on
the home network a name, and every device that uses spikehog finds it by that name a few seconds later,
once the DNS server has restarted with it.

- All names share one suffix, chosen on the same card: `.lan`, `.home.arpa` or `.internal`. None of them
  can ever be a real domain on the internet; `.local` is left out, since phones and computers ask for it
  over mDNS, not DNS. Changing the suffix renames every name.
- A name is one word of Latin letters, digits and hyphens; the address must be a private one (`192.168.x.x`,
  `10.x.x.x`, `172.16–31.x.x` or IPv6 `fd…`). Give the device a fixed address in the router (a DHCP
  reservation), or the name will point at whoever gets that address next.
- A name for the spikehog machine itself (`spikehog.lan` → its address) is added to the panel's HTTPS
  certificate at once: `https://spikehog.lan:8443` opens without a warning.
- Names are kept in `settings.yml` as Blocky's `customDNS.mapping` with a 5-minute TTL, and go into a
  backup. Names in `customDNS` of your own `config.yml` keep working; the panel does not show them.

## Kids devices

The kids profile blocks adult sites and encrypted DNS servers and forces safe search. On top of it, each
kids device can have categories and a schedule.

### Categories

*Also block* on a kids device's card adds lists to it:

| Category | List |
|----------|------|
| Social networks (`social`) | [HaGeZi Social Networks](https://github.com/hagezi/dns-blocklists): Facebook, Instagram, TikTok, X, Snapchat and others; not messengers |
| Gambling (`gambling`) | HaGeZi Gambling, medium: casinos, betting, lotteries |
| Games (`gaming`) | spikehog's own short list ([`gaming.txt`](spikehog/panel/categories/gaming.txt)): game stores, consoles' online services, Roblox, Fortnite, Minecraft, browser game sites |
| Video (`video`) | spikehog's own short list ([`video.txt`](spikehog/panel/categories/video.txt)): YouTube, Twitch, Netflix, Disney+, Prime Video, Megogo and others |

A list is loaded only while some kids device has its category, so an unused one costs no memory. Turning
the first device's category on (or the last one's off) restarts the DNS server, which takes a few
seconds. All four lists together (about 135 000 entries) added about 5 MB to the DNS server
(55 → 60 MB in Docker on amd64; Blocky stores entries as hashes). The journal names the category of
each block (*blocked · social*). No list is complete: a site it misses can be blocked for every device
in *Lists*, or reported as an issue. A `config.yml` that defines a list group with the same name
(`social`, …) keeps its own lists for it.

### Schedules

A device with the kids profile can have a schedule: weekly windows without internet, such as
Sunday to Thursday 22:00–07:00 (a window whose end is before its start ends the next morning). Inside
a window the device gets "does not exist" for every name except the few you allow, such as the school's
site; outside it the kids profile applies as usual. The journal shows these answers as
*blocked · schedule*.

- **Pause 30 min** turns the device's internet off now; **30 more min** gives more time inside a window.
  Both end by themselves; *Cancel* ends them early.
- The DNS server decides, not the panel, so a schedule keeps working while the panel is down. Answers to
  a scheduled device live at most a minute, so a window starts on it within a minute.
- Schedules run on the clock and time zone of the spikehog machine: the editor shows its time. The
  installer gives the container the machine's time zone (`TZ` in `.env`); if the time is off, fix the
  zone there (updates keep it), or the machine's own zone for a native install.

A device that finds another way out (mobile data, a VPN, a DNS server typed in by hand) is not stopped
by a schedule: see [Bypass protection](#bypass-protection).

## IoT devices

TVs, cameras and smart plugs ask for many trackers and for things they do not need. The *IoT* profile
(*Devices → Profile: IoT, allowed only*) lets such a device reach the domains on its own list and nothing
else:

1. Choosing the profile starts **learning**: for a week the device works as usual, and spikehog notes
   where it goes.
2. *Review the list* proposes a list from what it asked for and got an answer to: a site's names one by
   one, or `*.site` when it used more than three of them (CDNs make up new ones). Edit it and save.
3. From then on every other name gets "does not exist"; the network's lists still apply to the names on
   the list. The journal shows the rest as *Not on the IoT list*, with *Allow for this device* for a name
   an update needs. *Learn again* learns once more on top of the list.

The network's allow rules do not widen an IoT list. A backup keeps the list; a device still learning
starts learning again after a restore.

## Quarantine for new devices

A device nobody recognises (a guest, a neighbour with your Wi-Fi password, a new smart plug) gets the
whole network's access by default. *Devices → New devices* changes that:

| | |
|---|---|
| Let in | a new device gets what every device gets (the default) |
| Quarantine: filter | the kids lists (ads, threats, 18+, encrypted DNS bypass), without safe search |
| Quarantine: no internet | no answers at all |

Quarantine starts with a device's first query; the panel lists the device within about two minutes, with
*Allow* on it and in the new-device banner. The devices already in the
list when you switch it on count as yours. A quarantined device stays there until you approve it,
name it, or give it the kids profile; its answers expire within a minute, so it is let out right away.
Switching quarantine off lets every device out.

A phone that rotates its MAC address per network (Private Wi-Fi Address on iOS, randomized MAC on
Android) comes back as a new device when it picks a new one, and lands in quarantine again: switch that
off for your home network on the phone, or approve it once more.

## Bypass protection

spikehog filters only the queries that reach it. Three ways around it, and what stops each:

- **Firefox's DNS-over-HTTPS and iCloud Private Relay** ask the network first: spikehog answers
  `use-application-dns.net`, `mask.icloud.com` and `mask-h2.icloud.com` with "does not exist", so
  Firefox keeps its default DoH off and Apple devices turn Private Relay off for this network. The
  journal shows these answers as *blocked · DNS bypass*.
- **A browser or app with its own encrypted DNS server** (DoH, DoT) is stopped by the `doh` list
  ([HaGeZi Encrypted DNS Bypass](https://github.com/hagezi/dns-blocklists)): always on kids devices, and
  on every device with *Settings → Block DNS bypass for everyone*. That switch is off by default, since it
  can break a work laptop whose VPN uses DoH. The setup check tells you when the browser you use goes
  around spikehog.
- **A device with a DNS server typed in by hand** (`8.8.8.8`) or a VPN cannot be stopped by DNS. Only
  the router can: a firewall rule that blocks outgoing ports 53 and 853 (TCP and UDP) for every device
  but the spikehog machine.

A `config.yml` from before 0.4 has no `doh` list; running the installer again adds it when the file
still has the shipped kids lines. Otherwise add the group yourself, as in
[`spikehog/config/config.yml`](spikehog/config/config.yml).

## Newly registered domains

Phishing and malware mostly run on domains registered a few days before, often before any threat list
has them. *Settings → Block new domains* blocks domains registered in the last 7 days, for every
device (kids and quarantined ones too), from [hagezi's NRD lists](https://github.com/hagezi/dns-blocklists#nrd):

| | |
|---|---|
| No | off (the default) |
| Suspicious | names that look machine-made (DGA): ~650,000 domains, about +5 MB of memory |
| All | every new domain: ~4 million, +40 MB of memory (+70 MB while the list loads) and a 60 MB download each refresh |

On a Raspberry Pi with 1 GB or less, prefer *Suspicious*. A brand-new legitimate site can be blocked too:
the journal shows it as *Blocked · new domain*, and *Allow for every device* lets it through.
The DNS server restarts with the new setting, as with any other in Settings.

## Unusual behaviour

An infected device often shows itself in DNS first. Every 10 minutes the panel looks at the last 10 minutes
of the journal, device by device, for three signs:

| | |
|---|---|
| Looks for sites that do not exist | 50 or more sites that do not exist, and a quarter of the device's queries: malware looking for its server (DGA) |
| Looks like data sent through DNS | 50 or more long random names under one site: data sent out through DNS (some antivirus and VPN apps look the same) |
| Unusually many queries | 1500 or more queries, and ten times what the device usually makes in 10 minutes (learnt over at least 6 hours of the last day) |

Local names (`.lan`, `.local`, reverse lookups) and blocked queries do not count. A finding shows on the
overview and on the device's card, with a link to the device's journal, and goes out as a notification
(*Unusual activity*). The thresholds are set high on purpose, and a finding is a hint rather than a
verdict: *Hide* hides it, *This is normal* also stops that kind of finding for that device (and that
site), and *Show again* on the overview undoes those. The panel keeps findings for a week, in
`panel/anomalies.json`.

## Notifications

*Settings → Notifications* sends a message to Telegram, to [ntfy](https://ntfy.sh), or to both:

- **The DNS server stopped answering**: the panel asks it every 20 seconds, and two missed answers in a
  row send one message (so a restart for new settings stays quiet); one more when it answers again.
- **The DNS server answers slowly**: every 5 minutes the panel takes, for each server spikehog passes
  queries to, the slowest 5% of its answers in the last 15 minutes (cached and blocked ones aside); above
  300 ms two rounds in a row, with at least 30 answers, sends one message naming the server. The overview
  names it too, with a link to pick another, until a round finds it fast again.
- **A new device joined the network**, by its name or the host name the router gave it, and its address.
- **A threat was blocked**: a device asked for a phishing or malware domain. Once per device and domain
  a day.
- **Bedtime started on a kids device**: its schedule began a time without internet. Not sent when you
  already gave the device more time or paused it.
- **The weekly report**: queries and the blocked share, threats and the devices they came from, the
  domains blocked most, new devices and unusual behaviour, for the last 7 days. It goes out once a week, on
  Monday at 9:00 unless you pick another day and hour, by the clock of the spikehog machine (its `TZ`,
  which the installer sets). The overview shows the same week. Its numbers are the journal's for the last
  7 days; when the journal keeps fewer days (*Settings → Journal*), the report says it is partial. A
  week of a busy network (a million queries) takes about a second to count on a recent computer and a few
  seconds on a Raspberry Pi.

Each kind sends at most 10 messages an hour. For Telegram, create a bot with
[@BotFather](https://t.me/BotFather), write to it once, and give the panel its token and your chat id.
For ntfy, give the topic's address, `https://ntfy.sh/<topic>` or your own server's: anyone who knows the
topic reads it, so pick a long random one. The server must be on the internet; the panel calls no
address in the home network. When the machine's own DNS does not answer (often it is spikehog itself),
the panel looks up the channel's host name at Quad9 (`9.9.9.9`) or Cloudflare (`1.1.1.1`), so the
message that DNS stopped still goes out. The bot token and the topic stay on the spikehog machine
(`panel/notify.json`, readable by the panel alone); the panel never shows them again, logs them, or puts
them in a backup.

### Buttons in Telegram

Some Telegram messages ask for a decision, and carry buttons for it:

- a new device in quarantine: **Allow** (lets it out) and **Keep in quarantine**;
- bedtime on a kids device: **+30 min** (more time, from the moment you press).

A press works once and for an hour; the message then says what was done ("Allowed at 21:04"). The panel
learns about presses by asking Telegram (`getUpdates`, a long poll), so nothing from outside has to reach
it, and it only reads presses from the chat it sends to. Anyone in that chat may press, so a private chat
with the bot is best; for a group, list the Telegram ids of the people who may press. A bot that has a
webhook, or that another program already reads (a second spikehog, say), cannot hand its presses to the
panel: the settings say so, and a separate bot for spikehog fixes it. ntfy gets the same messages without
buttons: its buttons would need the panel reachable from the internet. A standby sends no buttons and reads
no presses: its devices are its primary's to change.

If the spikehog machine itself dies, nothing is left to send a message. For that, watch it from outside:
an uptime check on the router, or a ping monitor on another always-on machine.

## Files and commands

In `/opt/spikehog`:

| | |
|---|---|
| `config/allowlist.txt` | domains never blocked: `example.com` covers that name only, `*.example.com` covers it and its subdomains |
| `config/denylist.txt` | your own extra domains to block, same format |
| `config/config.yml` | everything else ([all options](docs/configuration.md)); the panel's settings override the same keys |
| `docker compose restart` | apply changes to the files above |
| `docker compose ps` | are both containers up and healthy |
| `docker compose logs -f` | live log; `docker compose logs -f panel` for the panel alone |
| `docker compose exec panel /app/spikehog-panel setup-code` | show the first-run setup code again (it is also in `docker compose logs panel`) |
| `docker compose exec panel /app/spikehog-panel reset-password` | forgot the panel password: prints a new setup code, and the next visit asks for a new password |
| `curl http://127.0.0.1:4000/metrics` | statistics in Prometheus format, on the spikehog machine only |

The query log, the cached blocklists, the panel's settings and your panel rules live in the
`spikehog-data` Docker volume, so they survive restarts and updates.

On a Mac the files are the same, in `/opt/spikehog/config` (edit them with `sudo`), and the commands are:

| | |
|---|---|
| `sudo launchctl kickstart -k system/io.github.appstead.spikehog.dns` | apply changes to the config files |
| `sudo launchctl print system/io.github.appstead.spikehog.dns \| grep state` | is the DNS server running (`.panel` for the panel) |
| `tail -f /Library/Logs/spikehog/dns.log` | live log; `panel.log` for the panel |
| `sudo -u _spikehog /opt/spikehog/bin/spikehog-panel setup-code` | show the first-run setup code again |
| `sudo -u _spikehog /opt/spikehog/bin/spikehog-panel reset-password` | forgot the panel password |

The data lives in `/opt/spikehog/data`. Settings of the panel's own (`SPIKEHOG_PANEL_HOSTS`, see below, or
`SPIKEHOG_PANEL_TLS_LISTEN`) go into the `EnvironmentVariables` of
`/Library/LaunchDaemons/io.github.appstead.spikehog.panel.plist`; a reinstall keeps them.

Installed [without Docker](#without-docker) on Linux, the files are in `/opt/spikehog/config` too (edit them
as root), and the commands are:

| | |
|---|---|
| `sudo systemctl restart spikehog-dns` | apply changes to the config files |
| `systemctl status spikehog-dns spikehog-panel` | are both services running |
| `journalctl -u spikehog-dns -f` | live log; `-u spikehog-panel` for the panel |
| `sudo -u spikehog /opt/spikehog/bin/spikehog-panel setup-code` | show the first-run setup code again |
| `sudo -u spikehog /opt/spikehog/bin/spikehog-panel reset-password` | forgot the panel password |

The data lives in `/opt/spikehog/data`. Settings of the panel's own (`SPIKEHOG_PANEL_HOSTS`,
`SPIKEHOG_PANEL_LISTEN`) go into `sudo systemctl edit spikehog-panel` as `Environment=` lines; a reinstall
keeps them.

## When something does not work

**A site or an app stopped working.** Open *Journal*, pick the device and *Blocked*, and allow the
domain that was blocked when the problem started. Not sure it is spikehog? Pause for 5 minutes
and try again.

**Ads still show.** Check that the device appears in *Devices*. If it does not, its queries go
around spikehog: a secondary DNS in the router, an IPv6 DNS server (see [IPv6](#point-the-network-at-it)),
the browser's own *secure DNS* (Chrome, Firefox, Edge), Android's *Private DNS* or iCloud Private
Relay. Turn those off on the device. Some ads cannot be blocked by DNS at all: YouTube and
Instagram serve them from the same domains as the videos and posts.

**The whole network lost the internet.** The spikehog machine is off or the DNS server stopped.
For a quick fix, set the router's DNS back to automatic. Then, on the machine:
`cd /opt/spikehog && docker compose ps`, and `docker compose up -d` if a container is down;
`docker compose logs spikehog` shows why it stopped.

**The installer says port 53 is busy.** Another DNS service runs on the machine (`sudo ss -lunp
'sport = :53'` shows which). On a NAS, give spikehog its own address with a `macvlan` network.

**The panel does not open.** Check that port 8080 is free and the panel container is up:
`docker compose ps`, `docker compose logs panel`. DNS keeps working while the panel is down. If it
opened over HTTPS only and stopped, see [HTTPS for the panel](#https-for-the-panel) for `allow-http`.

**The panel says the host name is not allowed.** It answers only when opened by an IP address,
`localhost`, a one-word name or a local name (`*.local`, `*.lan`, `*.home.arpa`, `*.internal`): this stops
other websites from reaching it through DNS rebinding. To open it by another name, list it in
`SPIKEHOG_PANEL_HOSTS` (comma-separated, `*.example.com` for subdomains) in `/opt/spikehog/.env`, then
`docker compose up -d` in `/opt/spikehog`.

## Update and uninstall

Update: run the installer again. It installs the release it comes with (files and image, or the native
programs), and keeps your config, your own lines in `.env` (such as `TZ` and `SPIKEHOG_PANEL_HOSTS`) and the
data. When a release needs a change in `config.yml`, the file before it stays as `config.yml.bak`. A native
install keeps answering DNS while the files are replaced, restarts once, and gets the previous release back if
the new one does not come up:

```sh
curl -fsSL https://raw.githubusercontent.com/appstead/spikehog/main/spikehog/install.sh | sh
```

`docker compose pull && docker compose up -d` in `/opt/spikehog` only refreshes the version already
installed.

The panel looks for a new release once a day (one request to GitHub's release list, nothing about your
network; Settings → Updates turns it off) and says when one is out. On a native install (macOS, Linux
without Docker) **Update to …** there installs it: `spikehog-update`, a small root job that watches for the
panel's request, downloads that release from this project's GitHub releases, checks it against the
release's `SHA256SUMS` and, from 0.5.1 on, the project's signature on that file, swaps the
programs and restarts the services. If the new release does not pass its health checks, or a power cut stops
the update halfway, the previous one is put back. The panel itself never runs as root; under Docker it shows
the installer command instead, since it has no access to Docker. The last outcome is in
`/opt/spikehog/update/status.json` (and `update.log` there on macOS; `journalctl -u spikehog-update` on
Linux).

Uninstall (keeps `/opt/spikehog/config`; add `--purge` to delete it and the query log too; a native install
loses its launchd or systemd services, and with `--purge` its `_spikehog` or `spikehog` account), then set
the router's DHCP DNS back to automatic:

```sh
sh /opt/spikehog/install.sh uninstall
```

## Use it from an AI assistant

The panel speaks the [Model Context Protocol](https://modelcontextprotocol.io) at `http://<address>:8080/mcp`,
so Claude and other MCP clients can answer questions about the network ("why does this site not open on my
phone?", "what did the TV talk to last night?") and, if you let them, change it.

1. In the panel, **Settings → Access for AI assistants → New token**. **Read** lets the assistant
   read status, the journal, devices, rules, lists and settings; **Manage** also lets it pause protection,
   allow or block domains, change device profiles, refresh the lists and change settings. Copy the token: it
   is shown once.
2. Connect the assistant.

   **Claude Code** — the panel shows this line, ready to paste:

   ```sh
   claude mcp add --transport http spikehog http://<address>:8080/mcp --header "Authorization: Bearer <token>"
   ```

   **Claude Desktop** reads local servers from `claude_desktop_config.json`; the
   [`mcp-remote`](https://www.npmjs.com/package/mcp-remote) bridge (needs Node.js) connects it to spikehog:

   ```json
   {
     "mcpServers": {
       "spikehog": {
         "command": "npx",
         "args": ["mcp-remote", "http://<address>:8080/mcp", "--transport", "http-only", "--allow-http",
                  "--header", "Authorization:${SPIKEHOG_AUTH}"],
         "env": { "SPIKEHOG_AUTH": "Bearer <token>" }
       }
     }
   }
   ```

Then ask in your own words, or start from one of spikehog's prompts: `diagnose-site` (a domain and,
optionally, a device's address) and `network-report` (24h or 7d).

- `/mcp` does not exist until the first token does, and revoking a token in the panel ends its access at once;
  `reset-password` revokes them all.
- Every change through a **Manage** token is logged with the token's name (`mcp write`). The tools that change
  something are marked as such, so clients like Claude Code ask you before calling them, and allowing a domain
  from the phishing or malware lists needs an explicit confirmation on top.
- Over plain HTTP a token crosses the network in the clear, like the password: keep tokens to devices you
  trust, and use **Read** unless you want the assistant to change things. With
  [HTTPS](#https-for-the-panel), use `https://<address>:8443/mcp` and let the client trust the CA (Node.js
  clients such as `mcp-remote`: `NODE_EXTRA_CA_CERTS=/path/to/spikehog-ca.crt`, the file from the panel).
  With **HTTPS only** on, the `http://` address answers only with a redirect.

## What spikehog adds

Everything spikehog-specific lives outside Blocky's source, so upstream changes merge cleanly. The one
exception is a single entry in Blocky's resolver chain (`server/server.go`) for the panel's rules:

| Path | |
|---|---|
| [`spikehog/config/`](spikehog/config) | default config and list files |
| [`spikehog/panel/`](spikehog/panel), [`spikehog/cmd/spikehog-panel/`](spikehog/cmd/spikehog-panel) | the web panel: password and passkeys, sessions, HTTPS with its own local CA, pause, statistics, query log, rules, blocklists and their refresh, devices and their profiles, access tokens and `/mcp` for AI assistants; the only way into Blocky's API from the network |
| [`spikehog/rulesresolver/`](spikehog/rulesresolver), [`spikehog/rulefile/`](spikehog/rulefile) | applies the rules and device profiles made in the panel inside the DNS server within a second, without reloading the blocklists; the kids profile adds the 18+ list and safe search, a kids device's categories add their lists, and its schedule turns its internet off; answers the canary domains that turn Firefox's DoH and iCloud Private Relay off |
| [`spikehog/neigh/`](spikehog/neigh) | reads the host's neighbour table, so a device is known by its MAC address across IPv4, IPv6 and DHCP changes |
| [`spikehog/blockyconf/`](spikehog/blockyconf), [`spikehog/cmd/spikehog-dns/`](spikehog/cmd/spikehog-dns) | starts the DNS server with `config.yml` plus the panel's settings and restarts it when they change; back on `config.yml` alone if it cannot run with them |
| [`spikehog/panel/sync.go`](spikehog/panel/sync.go), [`spikehog/panel/standby.go`](spikehog/panel/standby.go) | a standby spikehog: copies its primary's rules, devices and settings over HTTPS with the primary's CA pinned |
| [`spikehog/dhcpd/`](spikehog/dhcpd), [`spikehog/dhcpconf/`](spikehog/dhcpconf), [`spikehog/cmd/spikehog-dhcp/`](spikehog/cmd/spikehog-dhcp) | the DHCP server for routers that lock their DNS field: off until the panel's wizard finds no other DHCP server, leases kept across restarts, fixed addresses from the devices' cards |
| [`spikehog/Dockerfile`](spikehog/Dockerfile) | the image: the `spikehog`, `spikehog-dns`, `spikehog-dhcp` and `spikehog-panel` binaries, default config, `/app/data` for the query log, list cache and panel state |
| [`spikehog/docker-compose.yml`](spikehog/docker-compose.yml) | DNS server and panel as two containers, host networking so the log shows each device's own address |
| [`spikehog/install.sh`](spikehog/install.sh) | the installer |
| [`spikehog/integrations/claude-code/`](spikehog/integrations/claude-code) | a Claude Code skill that installs spikehog on a machine over SSH |
| [`.github/workflows/spikehog-image.yml`](.github/workflows/spikehog-image.yml) | multi-arch image to `ghcr.io/appstead/spikehog` |

The panel's web UI: first-run wizard (password, router setup, check), overview, journal with allow/block in
one click, lists and own rules, devices with the kids profile, settings (DNS provider, block answer, list
refresh, journal retention, local names, password, tokens for AI assistants). Settings changed in the panel are kept in the data volume
(`/app/data/panel/settings.yml`) and override the same keys of `config/config.yml`; the DNS server restarts
with them by itself in a couple of seconds. Planned: a phishing resolver with
Ukrainian feeds (CERT-UA) and look-alike detection for local brands, and an Android app.

## Development

```sh
docker build -f spikehog/Dockerfile -t spikehog:dev .
docker run --rm -p 5399:53/udp spikehog:dev
dig @127.0.0.1 -p 5399 ad.ar.doubleclick.net     # → 0.0.0.0

# the panel alone, against a Blocky API on 127.0.0.1:4000 → http://localhost:8080
SPIKEHOG_DATA_DIR=/tmp/spikehog go run ./spikehog/cmd/spikehog-panel

# the web UI with hot reload → http://localhost:5173 (API proxied to the panel)
cd spikehog/panel/web && npm ci && npm run dev
```

Try the installer against a local image: `SPIKEHOG_SRC=$PWD/spikehog SPIKEHOG_IMAGE=spikehog:dev sh spikehog/install.sh`.

Checks for spikehog's code: `golangci-lint run ./spikehog/...`, `go test -race ./spikehog/...`, `shellcheck -s sh` and
`sh -n` on the scripts, the `*_test.sh` files, and for the UI `npm run check` in `spikehog/panel/web`. CI runs them
(`checks` in `spikehog-image.yml`), and a release waits for them.
Blocky's own: `make test`, `make lint` (see [README.blocky.md](README.blocky.md)). Agent rules and the full gate list: [CLAUDE.md](CLAUDE.md).

### Releases

Set `SPIKEHOG_VERSION` in `spikehog/install.sh` to the new version, merge, then push the
`spikehog-vX.Y.Z` tag: the workflow publishes `:X.Y.Z`, `:X.Y` and `:latest` (a pre-release such as
`spikehog-v1.0.0-rc1` publishes only `:1.0.0-rc1`), and a GitHub release with the native archives
(`spikehog-X.Y.Z-darwin-arm64.tar.gz` and `-amd64`; `spikehog-X.Y.Z-linux-amd64.tar.gz`, `-arm64`, `-armv7`,
`-armv6`; built by `spikehog/build-archive.sh`) and their `SHA256SUMS`, which the native installs download. Every push to `main` publishes `:main`. The prefix keeps
our tags apart from Blocky's `v*` tags. The installer fetches its files from the tag, so a version is
installable only once its tag is pushed. The Go and Node base images are pinned by digest in
`spikehog/Dockerfile`; CI runs `govulncheck` with that Go version.

**Signing.** The updater on native installs runs as root, and checksums alone do not show who made a release.
So CI signs `SHA256SUMS`, and spikehog from 0.5.1 on refuses an update from the panel without that signature
(the installer checks only the checksums). The key was made once, like this:

```sh
openssl genpkey -algorithm ed25519 -out release-signing.pem      # the private key: never commit it
openssl pkey -in release-signing.pem -pubout -out spikehog/releasekey/release-key.pem
gh secret set RELEASE_SIGNING_KEY --repo appstead/spikehog < release-signing.pem
```

Keep `release-signing.pem` offline (a password manager), delete it from the disk and commit
`release-key.pem`. Installs accept only releases signed with the key they carry, so a lost or replaced key means
that every native install must run the installer once.
macOS's own `openssl` (LibreSSL) may not know ed25519; Homebrew's does.

### Keeping up with Blocky

```sh
git fetch upstream && git merge upstream/main
```

Blocky's own workflows come along with its source. Most only run in the `0xERR0R` organisation, but
in GitHub → Actions disable **Development docker build** (it would push an upstream Blocky image
under `ghcr.io/appstead/spikehog:development`), **docs** and **Sync Fork**.

## License

Apache-2.0, like Blocky. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
