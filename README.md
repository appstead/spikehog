<h1>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="spikehog/docs/assets/banner-dark.jpg">
    <img alt="spikehog" src="spikehog/docs/assets/banner-light.jpg">
  </picture>
</h1>

A network-wide blocker for ads, trackers, phishing and malware. It runs in Docker on any
always-on Linux machine at home (a Raspberry Pi, a mini-PC, an old laptop, a NAS), and every
device on the network is protected once the router hands out its address as the DNS server.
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
  YouTube, Bing and DuckDuckGo.
- **DNS rebinding protection**, a response cache with prefetching, and a 7-day query log that
  never leaves the machine.
- **Small**: a ~25 MB download for amd64, arm64, armv7 and armv6; the DNS server and the panel
  together use about 130 MB of RAM.

spikehog is built on [Blocky](https://github.com/0xERR0R/blocky) (Apache-2.0): the DNS engine
is Blocky's, and spikehog adds the web panel, the defaults and the installer
(see [What spikehog adds](#what-spikehog-adds)). Every [Blocky option](docs/configuration.md)
works in spikehog's `config.yml`.

**Contents:** [Install](#install) · [First run](#first-run) · [Point the network at it](#point-the-network-at-it) ·
[Using the panel](#using-the-panel) · [Files and commands](#files-and-commands) ·
[When something does not work](#when-something-does-not-work) · [Update and uninstall](#update-and-uninstall) ·
[Development](#development)

## Install

You need a Linux machine that stays on (it becomes the network's DNS server), with:

- Docker and the Docker Compose plugin. No Docker yet? `curl -fsSL https://get.docker.com | sh`;
- ports **53** (DNS) and **8080** (panel) free on it;
- a fixed address on the home network (reserve it in the router, see below).

On that machine:

```sh
curl -fsSL https://raw.githubusercontent.com/appstead/spikehog/main/spikehog/install.sh | sh
```

The installer:

1. checks the CPU architecture, Docker and Docker Compose;
2. checks that port 53 is free. On Ubuntu and Debian, `systemd-resolved` holds it: the installer
   asks, then turns its stub listener off (uninstalling turns it back on);
3. puts `docker-compose.yml` and `config/` into `/opt/spikehog`, keeping your config on a reinstall;
4. starts the DNS server and the panel, waits until both answer, and prints the address to give
   the router and the panel's address.

Its only question is the one about `systemd-resolved`; `SPIKEHOG_YES=1` answers it yes, and
`SPIKEHOG_DIR` installs somewhere other than `/opt/spikehog`.

Or by hand: copy [`spikehog/docker-compose.yml`](spikehog/docker-compose.yml) and
[`spikehog/config/`](spikehog/config) to a folder and run `docker compose up -d` there.

### Where it runs

| Host | |
|---|---|
| Linux: Raspberry Pi, mini-PC, laptop, server | ✅ |
| NAS: Synology, QNAP, TrueNAS, Unraid | ✅ If the NAS already uses port 53, give the container its own LAN address with a `macvlan` network |
| macOS, Windows (Docker Desktop) | Only to try it out: Docker runs in a VM there, so every device shows up as one IP, and the network loses DNS whenever the computer sleeps |

## First run

Open `http://<spikehog address>:8080` from any device on the network. The panel is in Ukrainian.
A three-step wizard starts:

1. **Password** (at least 10 characters). Blocking works without it; the password keeps others
   from changing the settings.
2. **Router**: step-by-step instructions with spikehog's address filled in, for TP-Link, ASUS,
   Keenetic, MikroTik or any other router. To protect a single device instead of the whole
   network, there are instructions for Android, iPhone, Windows and macOS.
3. **Check**: waits until the blocklists are loaded, this device's queries reach spikehog and
   other devices show up. You can skip it: devices appear in the panel by themselves.

<p align="center"><img src="spikehog/docs/assets/screens/setup.jpg" alt="The first-run wizard: setting the panel password" width="760"></p>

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
  `config/allowlist.txt` and `config/denylist.txt` are shown read-only.
- **Devices** — every device that used spikehog, known by its MAC address so it keeps its name when
  its IP changes. Give devices names, and set the **kids profile** on children's devices.
- **Settings** — where allowed queries go (Quad9 + Cloudflare Security, Cloudflare, Google, or
  your own DoH / DoT / plain DNS server), the answer to a blocked query (`0.0.0.0` or NXDOMAIN),
  how often lists refresh, DNS rebinding protection, cache prefetching, how long the journal is
  kept (1, 7 or 30 days), and the panel password. Applying them restarts the DNS server, which
  takes a few seconds.

<p align="center"><img src="spikehog/docs/assets/screens/journal.jpg" alt="Journal: every query with its device and result" width="900"></p>

The panel is the only way into spikehog from the network. The DNS server's own API on port 4000
has no password, so it listens on the spikehog machine only.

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
| `docker compose exec panel /app/spikehog-panel reset-password` | forgot the panel password: the next visit asks for a new one |
| `curl http://127.0.0.1:4000/metrics` | statistics in Prometheus format, on the spikehog machine only |

The query log, the cached blocklists, the panel's settings and your panel rules live in the
`spikehog-data` Docker volume, so they survive restarts and updates.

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
`docker compose ps`, `docker compose logs panel`. DNS keeps working while the panel is down.

## Update and uninstall

Update, in `/opt/spikehog`:

```sh
docker compose pull && docker compose up -d
```

Uninstall (keeps `/opt/spikehog/config`; add `--purge` to delete it and the query log too), then
set the router's DHCP DNS back to automatic:

```sh
curl -fsSL https://raw.githubusercontent.com/appstead/spikehog/main/spikehog/install.sh | sh -s uninstall
```

## What spikehog adds

Everything spikehog-specific lives outside Blocky's source, so upstream changes merge cleanly. The one
exception is a single entry in Blocky's resolver chain (`server/server.go`) for the panel's rules:

| Path | |
|---|---|
| [`spikehog/config/`](spikehog/config) | default config and list files |
| [`spikehog/panel/`](spikehog/panel), [`spikehog/cmd/spikehog-panel/`](spikehog/cmd/spikehog-panel) | the web panel: password, sessions, pause, statistics, query log, rules, blocklists and their refresh, devices and their profiles; the only way into Blocky's API from the network |
| [`spikehog/rulesresolver/`](spikehog/rulesresolver), [`spikehog/rulefile/`](spikehog/rulefile) | applies the rules and device profiles made in the panel inside the DNS server within a second, without reloading the blocklists; the kids profile adds the 18+ list and safe search |
| [`spikehog/neigh/`](spikehog/neigh) | reads the host's neighbour table, so a device is known by its MAC address across IPv4, IPv6 and DHCP changes |
| [`spikehog/blockyconf/`](spikehog/blockyconf), [`spikehog/cmd/spikehog-dns/`](spikehog/cmd/spikehog-dns) | starts the DNS server with `config.yml` plus the panel's settings and restarts it when they change; back on `config.yml` alone if it cannot run with them |
| [`spikehog/Dockerfile`](spikehog/Dockerfile) | the image: the `spikehog`, `spikehog-dns` and `spikehog-panel` binaries, default config, `/app/data` for the query log, list cache and panel state |
| [`spikehog/docker-compose.yml`](spikehog/docker-compose.yml) | DNS server and panel as two containers, host networking so the log shows each device's own address |
| [`spikehog/install.sh`](spikehog/install.sh) | the installer |
| [`.github/workflows/spikehog-image.yml`](.github/workflows/spikehog-image.yml) | multi-arch image to `ghcr.io/appstead/spikehog` |

The panel's web UI: first-run wizard (password, router setup, check), overview, journal with allow/block in
one click, lists and own rules, devices with the kids profile, settings (DNS provider, block answer, list
refresh, journal retention, password). Settings changed in the panel are kept in the data volume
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

Checks for spikehog's code: `golangci-lint run ./spikehog/...`, `go test -race ./spikehog/...`, `sh -n spikehog/install.sh`,
and for the UI `npm run check` in `spikehog/panel/web`.
Blocky's own: `make test`, `make lint` (see [README.blocky.md](README.blocky.md)). Agent rules and the full gate list: [CLAUDE.md](CLAUDE.md).

### Releases

Push a `spikehog-vX.Y.Z` tag: the workflow publishes `:X.Y.Z`, `:X.Y` and `:latest`. Every push to
`main` publishes `:main`. The prefix keeps our tags apart from Blocky's `v*` tags.

### Keeping up with Blocky

```sh
git fetch upstream && git merge upstream/main
```

Blocky's own workflows come along with its source. Most only run in the `0xERR0R` organisation, but
in GitHub → Actions disable **Development docker build** (it would push an upstream Blocky image
under `ghcr.io/appstead/spikehog:development`), **docs** and **Sync Fork**.

## License

Apache-2.0, like Blocky. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
