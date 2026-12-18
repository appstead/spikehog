<h1>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="spikehog/docs/assets/banner-dark.jpg">
    <img alt="spikehog" src="spikehog/docs/assets/banner-light.jpg">
  </picture>
</h1>

A network-wide blocker for ads, trackers, phishing and malware. It runs in Docker on any
always-on Linux machine at home (a Raspberry Pi, a mini-PC, an old laptop, a NAS), and every
device on the network is protected once the router hands out its address as the DNS server.
Nothing needs to be installed on phones, TVs or laptops.

How it works: devices ask spikehog to resolve names. Names on the blocklists get `0.0.0.0`,
everything else is resolved over encrypted DNS (DNS-over-HTTPS) through Quad9 and Cloudflare,
which filter malware on their side too.

Out of the box:

- **~1.07 million blocked domains**: [HaGeZi Multi PRO](https://github.com/hagezi/dns-blocklists)
  (ads, trackers, telemetry) and HaGeZi Threat Intelligence Feeds (phishing, malware, scams, C&C),
  refreshed every 6 hours. The last good copy is kept on disk, so a list host going down
  changes nothing.
- **Encrypted upstreams**: your provider no longer sees which sites you visit.
- **DNS rebinding protection**, a response cache with prefetching, and a 7-day query log.
- **~50 MB of RAM** and a 56 MB image for amd64, arm64, armv7 and armv6.

spikehog is built on [Blocky](https://github.com/0xERR0R/blocky) (Apache-2.0): the DNS engine
is Blocky's, unchanged, and spikehog adds the packaging, the defaults and the installer
(see [What spikehog adds](#what-spikehog-adds)). Every [Blocky option](docs/configuration.md)
works in spikehog's `config.yml`.

## Install

On the Linux machine that will run it, with Docker installed:

```sh
curl -fsSL https://raw.githubusercontent.com/appstead/spikehog/main/spikehog/install.sh | sh
```

The installer:

1. checks the CPU architecture, Docker and Docker Compose (the v2 plugin, or `docker-compose` 1.27 or
   newer), and that the machine's address is a private one: spikehog is for a home network, and on a public
   address it would be an open resolver (`SPIKEHOG_ALLOW_PUBLIC=1` overrides this);
2. checks that ports 53 and 8080 are free. On Ubuntu and Debian, `systemd-resolved` holds port 53: the
   installer asks, and turns its stub listener off only after the image is downloaded
   (`sh /opt/spikehog/install.sh uninstall` turns it back on);
3. puts `docker-compose.yml`, `config/` and a copy of `install.sh` into `/opt/spikehog`, keeping your
   config on a reinstall;
4. starts spikehog, waits until it answers, and prints the address to give the router and the one-time
   setup code the panel asks for with the first password.

It installs one release: the files and the image come from the same version (`SPIKEHOG_VERSION`, by
default the one the installer was released with).

No Docker yet? `curl -fsSL https://get.docker.com | sh`.

With [Claude Code](https://claude.com/claude-code): copy
[`spikehog/integrations/claude-code/skills/spikehog-install/`](spikehog/integrations/claude-code/skills/spikehog-install)
to `~/.claude/skills/` and ask it to install spikehog on `pi@192.168.0.42` (your machine's SSH address). It
logs in with your SSH key, checks the machine, runs the installer once you agree, checks that DNS answers and
walks you through the router; passwords stay with you.

Or by hand: copy [`spikehog/docker-compose.yml`](spikehog/docker-compose.yml) and
[`spikehog/config/`](spikehog/config) to a folder and run `docker compose up -d` there.

### Point the network at it

In the router's DHCP settings, set **Primary DNS** to the spikehog machine's address and leave
**Secondary DNS empty**: devices use the secondary at random, and those queries would skip the
blocking. Reserve that address for the machine in the router too, so it never changes.

On a TP-Link Archer: *Advanced → Network → DHCP Server*, then *Address Reservation* on the same
page. Devices switch over when they reconnect to Wi-Fi.

Check from any device: `nslookup ad.ar.doubleclick.net <spikehog address>` should answer `0.0.0.0`.

### Where it runs

| Host | |
|---|---|
| Linux: Raspberry Pi, mini-PC, laptop, server | ✅ |
| NAS: Synology, QNAP, TrueNAS, Unraid | ✅ If the NAS already uses port 53, give the container its own LAN address with a `macvlan` network |
| macOS, Windows (Docker Desktop) | Only to try it out: Docker runs in a VM there, so every device shows up as one IP, and the network loses DNS whenever the computer sleeps |

## Manage

In `/opt/spikehog`:

| | |
|---|---|
| `config/allowlist.txt` | domains never blocked: `example.com` covers that name only, `*.example.com` covers it and its subdomains |
| `config/denylist.txt` | your own extra domains to block, same format |
| `config/config.yml` | everything else ([all options](docs/configuration.md)) |
| `docker compose restart` | apply changes to the files above |
| `docker compose logs -f` | live log |
| `docker compose pull && docker compose up -d` | update |
| `http://<address>:8080` | the web panel; the first visit asks for a password and the setup code the installer printed. Rules added there are kept in the data volume (`/app/data/rules/`) and work right away |
| `docker compose exec panel /app/spikehog-panel setup-code` | show the setup code again (also in `docker compose logs panel`) |
| `docker compose exec panel /app/spikehog-panel reset-password` | forgot the panel password: prints a new setup code, and the next visit asks for a new password |
| `curl http://127.0.0.1:4000/metrics` | statistics in Prometheus format, on the spikehog machine only |
| `http://127.0.0.1:4000/` | Blocky's REST API and its docs, on the spikehog machine only: it has no password, so the network reaches spikehog through the panel |
| `sh /opt/spikehog/install.sh uninstall [--purge]` | remove; `--purge` also deletes the config and the query log |

When you uninstall, set the router's DHCP DNS back to automatic.

The panel answers only when it is opened by an IP address, `localhost`, a one-word name or a local name
(`*.local`, `*.lan`, `*.home.arpa`, `*.internal`): this stops other websites from reaching it through DNS
rebinding. To open it by another name, list it in `SPIKEHOG_PANEL_HOSTS` (comma-separated, `*.example.com`
for subdomains) in `/opt/spikehog/.env`, then `docker compose up -d`.

## Use it from an AI assistant

The panel speaks the [Model Context Protocol](https://modelcontextprotocol.io) at `http://<address>:8080/mcp`,
so Claude and other MCP clients can answer questions about the network ("why does this site not open on my
phone?", "what did the TV talk to last night?") and, if you let them, change it.

1. In the panel, **Налаштування → Доступ для AI-асистентів → Новий токен**. **Читання** lets the assistant
   read status, the journal, devices, rules, lists and settings; **Керування** also lets it pause protection,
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
- Every change through a **Керування** token is logged with the token's name (`mcp write`). The tools that change
  something are marked as such, so clients like Claude Code ask you before calling them, and allowing a domain
  from the phishing or malware lists needs an explicit confirmation on top.
- The panel is plain HTTP inside your network, like its password: keep tokens to devices you trust, and use
  **Читання** unless you want the assistant to change things.

## What spikehog adds

Everything spikehog-specific lives outside Blocky's source, so upstream changes merge cleanly. The one
exception is a single entry in Blocky's resolver chain (`server/server.go`) for the panel's rules:

| Path | |
|---|---|
| [`spikehog/config/`](spikehog/config) | default config and list files |
| [`spikehog/panel/`](spikehog/panel), [`spikehog/cmd/spikehog-panel/`](spikehog/cmd/spikehog-panel) | the web panel: password, sessions, pause, statistics, query log, rules, blocklists and their refresh, devices and their profiles, access tokens and `/mcp` for AI assistants; the only way into Blocky's API from the network |
| [`spikehog/rulesresolver/`](spikehog/rulesresolver), [`spikehog/rulefile/`](spikehog/rulefile) | applies the rules and device profiles made in the panel inside the DNS server within a second, without reloading the blocklists; the kids profile adds the 18+ list and safe search |
| [`spikehog/neigh/`](spikehog/neigh) | reads the host's neighbour table, so a device is known by its MAC address across IPv4, IPv6 and DHCP changes |
| [`spikehog/blockyconf/`](spikehog/blockyconf), [`spikehog/cmd/spikehog-dns/`](spikehog/cmd/spikehog-dns) | starts the DNS server with `config.yml` plus the panel's settings and restarts it when they change; back on `config.yml` alone if it cannot run with them |
| [`spikehog/Dockerfile`](spikehog/Dockerfile) | the image: the `spikehog`, `spikehog-dns` and `spikehog-panel` binaries, default config, `/app/data` for the query log, list cache and panel state |
| [`spikehog/docker-compose.yml`](spikehog/docker-compose.yml) | DNS server and panel as two containers, host networking so the log shows each device's own address |
| [`spikehog/install.sh`](spikehog/install.sh) | the installer |
| [`spikehog/integrations/claude-code/`](spikehog/integrations/claude-code) | a Claude Code skill that installs spikehog on a machine over SSH |
| [`.github/workflows/spikehog-image.yml`](.github/workflows/spikehog-image.yml) | multi-arch image to `ghcr.io/appstead/spikehog` |

The panel's web UI: first-run wizard (password, router setup, check), overview, journal with allow/block in
one click, lists and own rules, devices with the kids profile, settings (DNS provider, block answer, list
refresh, journal retention, password, tokens for AI assistants). Settings changed in the panel are kept in the data volume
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
`sh spikehog/install_test.sh`, and for the UI `npm run check` in `spikehog/panel/web`.
Blocky's own: `make test`, `make lint` (see [README.blocky.md](README.blocky.md)). Agent rules and the full gate list: [CLAUDE.md](CLAUDE.md).

### Releases

Set `SPIKEHOG_VERSION` in `spikehog/install.sh` to the new version, merge, then push the
`spikehog-vX.Y.Z` tag: the workflow publishes `:X.Y.Z`, `:X.Y` and `:latest` (a pre-release such as
`spikehog-v1.0.0-rc1` publishes only `:1.0.0-rc1`). Every push to `main` publishes `:main`. The prefix keeps
our tags apart from Blocky's `v*` tags. The installer fetches its files from the tag, so a version is
installable only once its tag is pushed. The Go and Node base images are pinned by digest in
`spikehog/Dockerfile`; CI runs `govulncheck` with that Go version.

### Keeping up with Blocky

```sh
git fetch upstream && git merge upstream/main
```

Blocky's own workflows come along with its source. Most only run in the `0xERR0R` organisation, but
in GitHub → Actions disable **Development docker build** (it would push an upstream Blocky image
under `ghcr.io/appstead/spikehog:development`), **docs** and **Sync Fork**.

## License

Apache-2.0, like Blocky. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
