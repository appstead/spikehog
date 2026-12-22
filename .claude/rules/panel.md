---
paths:
  - "spikehog/panel/**"
  - "spikehog/cmd/**"
---

# spikehog panel

The panel (`spikehog/panel`, binary `spikehog/cmd/spikehog-panel`) is the only door to Blocky's API: a
password, sessions, and the endpoints the web UI needs. It runs as its own process next to Blocky.

## API shape

- `/api/session` names the platform (`layout.Platform`: `docker`, `macos` or `linux`); the UI shows that
  platform's maintenance commands (`web/src/lib/platform.ts`), never hard-coded docker ones.
- JSON only, under `/api/`. Errors are `{"error": "<stable_code>", "message": "<English text>"}`; the UI
  branches on `error`, never on `message`, and shows its own text.
- Every new endpoint goes inside the `requireSession` group unless it is part of logging in (`/api/login`,
  `/api/login/passkey/begin`, `/api/login/passkey`) or a standby's sync (`/api/sync`, below).
- `checkHost` (`hosts.go`) wraps every route but `/healthz`: keep new routes behind it.
- `/mcp` (`mcp.go`) is a door without a session: an access token from `tokens.go` (bearer), wrong
  tokens throttled by their own `LoginLimiter`, 404 while no token exists. Its tools call `Ops`, like the
  handlers; a tool error the assistant reads goes through `toolError`, which keeps internals in the log.
- `GET /api/sync` (`sync.go`) is the other: a standby spikehog's bearer token of scope `sync` (refused by
  `/mcp`, and the only scope it accepts), throttled by the same limiter; it answers the backup document
  (`Ops.Backup`). A standby (`standby.go`) pins the primary's CA at pairing, polls every 5 minutes and
  restores as a mirror; `standbyReadOnly` and `syncedTool` refuse its writes to what it copies.
- Writes are `POST` (or `PUT`/`DELETE`) with `Content-Type: application/json`; `sameOriginWrites` relies
  on that for CSRF protection — never add a write that accepts form data or a `GET` that changes state.
- Bodies are read with `readJSON` (size limit, unknown fields rejected). Validate ranges at the handler
  and answer `422` with a code.
- List endpoints are bounded: a limit with a maximum, a time window, or a cursor.

## Blocky access

- Only through the `Blocky` client (`blocky.go`) with its timeout; one method per Blocky endpoint.
- Blocky down → `502 blocky_unavailable`, logged once in `blockyError`. The panel itself keeps serving.
- The query log is read from SQLite read-only; Blocky owns the schema (`querylog/database_writer.go`).
  The one write is `QueryLog.Clear` (and `Compact`), on a short-lived connection of its own; add no other.
- Rules: `panel/rules.json` is the source of truth; `Rules.render` writes `/app/data/rules/*.txt` in the
  `spikehog/rulefile` format, and `spikehog/rulesresolver` (inside Blocky) applies them and writes the
  version it uses to `.applied` — change the format only in `rulefile`, for both sides. Never reload
  Blocky's lists for a rule change.
- Device profiles: `panel/devices.json` is the source of truth; `Rules.SetProfiles` writes
  `rules/profiles.txt` and joins it to the same version. MAC addresses come from `spikehog/neigh`
  (`Deps.Neighbours` in tests). `Ops.RunBackground` observes devices and syncs profiles once a minute;
  `GET /api/devices` only reads. Every profile write goes through `Ops.syncProfiles`.
- `config/` is mounted read-only; the panel never writes it. Settings Blocky reads at start go to
  `panel/settings.yml` (format and paths: `spikehog/blockyconf`), checked first with Blocky's own loader
  (`loadBlockyConfig`); custom upstreams must answer a test query first (`upstream_probe.go`: miekg/dns,
  not Blocky's `resolver` package, which doubles the panel's memory). `spikehog-dns` restarts Blocky with
  them. Local names are `customDNS.mapping` there (`localnames.go`: private addresses, one of the
  suffixes `checkHost` and the CA already trust); a save also reissues the HTTPS certificate. Never make
  the panel restart Blocky
  itself (no docker socket). `GET /api/lists` reads its denylist groups;
  a list refresh (`POST /api/lists/refresh`) runs in the background, one at a time, since Blocky answers
  only when every download is done.

## Data and secrets

- Panel state lives in `Config.PanelDir()` (`auth.json`, `tokens.json`, `rules.json`, `devices.json`,
  `settings.yml`, `preferences.json` — the panel's own choices, which restart nothing; `telegram.json` — the next Telegram update to read, for the
  bot it belongs to (`telegram_bot.go`: button presses come by `getUpdates`, outbound only); `notify.json` — the
  notification channels, whose secrets no answer, log or backup carries; `anomalies.json` — the findings
  of the anomaly passes and their mutes; `report.json` — when the weekly report last went out (`report.go`);
  `backups/` — the nightly backups (`nightly_backup.go`: the `GET /api/backup` document, one a day from
  03:00 local time, the last 7 kept; restored through `POST /api/backup`); `update-request` — the release `spikehog-update` is asked to install (`update.go`, native installs only;
  root reads it, so it holds one `X.Y.Z` and nothing else); `standby.json` — the primary a standby copies,
  its `sync` token and the pinned CA fingerprint; `setup-code` while no password is set), written with `writeFileAtomic` (fsynced) and mode `0600`.
- `<DataDir>/dhcp/` is shared with `spikehog-dhcp` (format in `spikehog/dhcpconf`, mode `0700`/`0600`): the
  panel writes `config.json` (reservations from the devices' fixed addresses, `Ops.syncReservations`) and
  `probe-request.json`; `spikehog-dhcp` writes `leases.json`, `status.json` and `probe.json`. Turning DHCP on
  needs a fresh probe that found no other server (`dhcp.go`); creating the directory is what makes
  `spikehog-dns` start `spikehog-dhcp`, so do it only on a platform with DHCP (`dhcpService.supported`).
- `tls/` holds the panel's own CA and certificate (`tlscert.go`). The CA key is a secret: never in a
  backup, an answer or a log; only its certificate (`GET /api/tls/ca.crt`, with a session) and its
  fingerprint leave the machine. Its name constraints keep it to local names and private addresses.
- The release check (`update.go`) is one request a day to the project's GitHub releases, without
  credentials or anything about the install; `updateCheckOff` in `preferences.json` stops it. The panel reads
  the updater's outcome from `<InstallDir>/update/status.json` (root's) and checks every field it shows.
- Cookies are `Secure` on a TLS request. "HTTPS only" and HSTS (`preferences.json`) can be turned on only
  over TLS, and the redirect (`https.go`) works only while the HTTPS server serves; `allow-http` undoes them.
- Passkeys (`passkeys.go`, `passkeys.json`): public keys only, each tied to the host name it was made on
  (the WebAuthn relying party is the request's own host, never an IP address; HTTPS or `localhost`). A passkey
  login goes through `LoginLimiter` like a password; adding one asks for the password again; `reset-password`
  deletes them; a backup does not carry them.
- Access tokens for AI assistants (`tokens.go`) are stored as SHA-256 hashes; the secret is shown once,
  in the `POST /api/tokens` answer. `reset-password` revokes them all.
- The password is a bcrypt hash; it is never logged, echoed or returned. Session tokens are stored as
  SHA-256 hashes; cookies are `HttpOnly`, `SameSite=Strict`.
- Password and setup-code checks go through `LoginLimiter.Attempt` (per client, IPv6 by /64, plus a
  global cap); keep it in front of any new password check. bcrypt runs at most two at a time (`Auth`).

## Web UI

- Source in `spikehog/panel/web/` (Preact + TypeScript, Vite), built into `spikehog/panel/ui/dist/`
  (gitignored; the image's `web` stage builds it), which `ui.go` embeds; without it the binary serves
  `ui/fallback/`. Design: the Penpot file "spikehog"; colours, spacing and radii only from
  `src/styles/tokens.css`, which mirrors its tokens (light/dark).
- One parse function per endpoint in `src/api/` turns `unknown` into typed data; screens never read raw
  JSON. User-facing text lives in `src/i18n`: `uk/` holds the keys, `en/` is typed from it (a missing key is a
  compile error). Components call `t(key, params)` or `tRich` at render time, never at module level (the
  language is set before the first render, and a change reloads the page). Plurals are catalog objects that
  `Intl.PluralRules` picks from (`{count}`). The language is `preferences.json`'s `language`, else the
  browser's (Ukrainian when it lists `uk`, else English); the first setup saves the browser's.
- No external CDNs, fonts or analytics: the CSP is `default-src 'self'`, and the panel must work offline
  in the LAN.

## Tests

Handler tests run the real router through `httptest` against a fake Blocky (`fakeBlocky` in
`server_test.go`) — extend that fake rather than mocking the client.
