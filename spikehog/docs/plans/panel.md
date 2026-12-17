# Web panel — implementation plan

Goal: the panel designed in the Penpot file "spikehog" (overview, journal, lists, devices, settings, login,
onboarding, mobile, light/dark), served by `spikehog-panel` on port 8080. Each step ends with the gates
green and something a user can try.

| Step | Scope | Status |
|------|-------|--------|
| 1 | Panel binary and container: password setup/login/logout, lockout after 5 wrong passwords, sessions bound to the password, `reset-password`, pause/resume, `/api/stats`, security headers, CSRF guard; Blocky API moved to `127.0.0.1:4000`, statistics on | done |
| 2 | Query log API `GET /api/queries`: Blocky's SQLite log read-only — filters (status, device, domain text, window 1h/24h/7d), cursor pagination by rowid, "why blocked" parsed from the log's reason (list group + rule); Blocky flushes the log every 5 s | done |
| 3 | Rules API `GET/POST/DELETE /api/rules`: the panel keeps `panel/rules.json` and writes `/app/data/rules/{allow,deny}list.txt` (format: `spikehog/rulefile`); `spikehog/rulesresolver`, wired into Blocky's chain right above blocking, reloads them within a second without a list reload and reports the version it uses (`.applied`), so `applied` is exact; block → `BLOCKED (mine: rule)`, allow → past Blocky's lists, nothing while paused; undo via `replaced`; `devicesMayCacheSec` for the UI's cache hint (`caching.maxTime: 15m` caps it); `config/*.txt` shown read-only | done |
| 4 | Devices API `GET/PUT /api/devices`: devices from the query log (24 h counts, cached 30 s), MAC from the host's neighbour table over netlink (`spikehog/neigh`, IPv4 and IPv6; one device per MAC with all its addresses), names and kinds in `panel/devices.json` (a name follows DHCP changes; a reused address does not inherit it), online (10 min) and new (24 h, unnamed) flags with counts for the filter tabs, journal entries carry `deviceName`. Rules from the panel also block through CNAMEs (`BLOCKED CNAME (mine: …)`), and an allowed CNAME target lifts Blocky's CNAME block when no other target in the chain is on its lists | done |
| 4b | Profiles «Стандартний» / «Дитячий» (`PUT /api/devices {id, name, kind, profile}`): the panel writes `rules/profiles.txt` (by MAC, else by address); rulesresolver looks up the client's MAC and adds the client name `spikehog-kids`, which `clientGroupsBlock` gives the `adult` group (hagezi NSFW), and answers search engines with their safe-search names (Google, YouTube restricted, Bing, DuckDuckGo). `kidsGroups` in `GET /api/devices` tells the UI what the profile adds | done |
| 5 | Web UI foundation: Vite + Preact + TypeScript in `spikehog/panel/web/`, tokens from Penpot as CSS variables (light/dark, system or the user's choice), Inter (Latin + Cyrillic, 67 KB) served by the panel, app shell (sidebar, protection card with a 5-minute pause switch, theme, logout), login (attempts left, lockout countdown) and first-run password screens, a typed API layer; the image's `web` stage builds it into `ui/dist` (gitignored, `ui/fallback` otherwise). Bundle: 39 KB JS (15 KB gzip) | done |
| 6 | Screens: overview (counters from the query log, which outlives a restart; hourly chart, top blocked, devices and lists from Blocky's statistics; pause menu) → journal (search, status tabs with counts incl. threats = blocks by the `threats` group, device and period filters kept in the URL, live every 5 s and held while a row is open, why blocked, allow/block with an undo toast) → lists (config.yml's groups with sizes and who they apply to, refresh in the background, my rules) → devices (new-device banner, rename and kind, kids profile, journal per device); new API `GET /api/queries/counts`, `status=threats`, `GET /api/lists`, `POST /api/lists/refresh` | done |
| 7 | Settings (DNS provider: Quad9 + Cloudflare Security, Cloudflare, Google or own servers; block answer 0.0.0.0/NXDOMAIN; list refresh; rebinding; prefetching; journal retention; password; DNS address and version) and the first-run wizard's router step (address with copy, steps for TP-Link, ASUS, Keenetic, MikroTik, other; or one device: Android, iPhone, Windows, macOS) and check step (DNS answers, lists loaded, this device seen, devices online). Settings Blocky reads at start: the panel writes `panel/settings.yml` (checked with Blocky's own loader first); `spikehog-dns`, the image's new entrypoint, starts Blocky on `config.yml` + `settings.yml` as one config directory and restarts it within 2 s of a change (about 1 s without DNS); a Blocky that exits within 30 s of starting with the settings is started on `config.yml` alone. New API `GET/PUT /api/settings`, `GET /api/system`, `GET /api/check` | done |
| 8 | Phone layout below 860 px (top bar with theme, settings and logout; tab bar for the four sections; two-column stat tiles; scrolling journal tabs), skip link to the content; contrast: every text/background token pair reaches WCAG AA in both themes (test), danger buttons got their own fill (`--color-danger-fill`); axe on every screen in tests (jsdom) and in a browser at 390 px, both themes: no violations; keyboard: skip link, focus ring, dialogs. Images for arm64 (the dind tests), armv7 and armv6 (qemu): DNS blocks, panel API answers, Blocky about 97 MB, panel 32 MB. A real Raspberry Pi is left to the user | done |

Open questions, with the current default:

- First-run setup is open to anyone on the LAN until a password is set. Default: accept it (the installer
  tells the user to open the panel right away); alternative: a one-time setup code printed by `install.sh`.
- Plain HTTP inside the LAN. Default: accept; HTTPS with a self-signed certificate later, as an option.
- Blocky stores a device's IP as its name when it cannot resolve one (no `clientLookup` set up). Default:
  the panel's own device names (step 4) take precedence; reverse lookup through the router is optional.
- Allow and block rules apply to every device; profiles are the per-device part. Default: accept.
- A config.yml from before profiles has no `spikehog-kids` group: the kids profile then gives safe search
  only, and `kidsGroups` is empty. Default: the UI says so and shows the lines to add; the installer keeps
  the user's config.
- Pausing blocking pauses profiles too (safe search included). Default: accept; the pause is short.
- A device that uses its own encrypted DNS (Android "Private DNS", DoH in the browser) skips spikehog,
  profiles included. Default: the UI's kids-profile hint says to turn it off on that device.
- A settings change restarts the DNS server: about a second without answers (measured in the dind test),
  lists come back from the on-disk cache. Default: accept; the settings screen says so while it applies.
- Not built from the settings design yet: the update check. Default: after the first release, off by
  default.
- A backup restore replaces the panel's rules and settings but only adds or updates devices: devices the
  backup does not list keep their names and profiles. Default: accept; the confirmation says so.
- Clearing the journal leaves Blocky's statistics (kept in its memory) as they are. Default: accept; the
  confirmation says so.
- A device that just joined may get up to 5 s without its profile (the MAC lookup re-reads the neighbour
  table at most every 5 s after a miss). Default: accept.

## UI copy decided so far

- Kids profile (devices, step 6):
  - hint: «Дитячий: блокує вміст 18+ і вмикає безпечний пошук Google, YouTube, Bing і DuckDuckGo. Вимкніть на пристрої «Приватний DNS», інакше він обходить spikehog.»
  - `kidsGroups` empty: «У вашому config.yml немає групи для дитячих пристроїв — зараз діє лише безпечний пошук. Додайте spikehog-kids у clientGroupsBlock.»

- Device caches (step 6, the toast after a rule change, from `devicesMayCacheSec`):
  - block: «Заблоковано. Пристрої, що вже відкривали сайт, можуть бачити його ще до {N} хв — або перепідключіть Wi-Fi.»
  - unblock / allow: «Розблоковано. На пристроях запрацює протягом {N} хв; швидше — перепідключити Wi-Fi.»
  - `applied: false`: «Збережено. Застосується, щойно spikehog відповість» (and the list shows «застосовується…» while `applying`).
- Large lists on slow ARM: under qemu the threats list (834k domains) missed the 60 s download timeout and
  stayed empty until the next refresh. Default: check on a real Pi Zero / Pi 3 first; raise `downloads.timeout`
  for slow boards only if it fails there too.
- `--color-danger-fill` exists in `tokens.css` only. Default: add it to the Penpot token sets next time the
  file is open.
