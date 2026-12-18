# spikehog code audit — 2026-12-18

Scope: `spikehog/` (the fork's own code), `.github/workflows/spikehog-image.yml`, and the spikehog edit in
`server/server.go`. Blocky's upstream code is out of scope.

## Summary

| Id | Title | Priority | Type | Estimate |
|----|-------|----------|------|----------|
| SH-H1 | Gate the first-run password setup and refuse public exposure | High | Security | M |
| SH-H2 | Check custom upstreams before Blocky runs on them, or roll back | High | Bug | M |
| SH-H3 | Make installer downloads fail instead of writing empty config files | High | Bug | S |
| SH-H4 | Stop an IP-only device from taking over a new MAC at its old address | High | Bug | S |
| SH-M1 | Close the kids-profile fail-open window after a neighbour-table miss | Medium | Security | M |
| SH-M2 | Keep `rules.json` and the rule files consistent when rendering fails | Medium | Bug | S |
| SH-M3 | Move device observation and the profile sync off `GET /api/devices` | Medium | Bug | M |
| SH-M4 | Resolve the rules directory in one place for the panel and the resolver | Medium | Bug | S |
| SH-M5 | Make `writeFileAtomic` durable across power loss | Medium | Bug | S |
| SH-M6 | Harden the password and token limiter | Medium | Security | M |
| SH-M7 | Build with a patched, pinned Go toolchain and run govulncheck in CI | Medium | Security | S |
| SH-M8 | Install files and the image from the same version | Medium | Bug | S |
| SH-M9 | Make `uninstall` reachable, and touch systemd-resolved only after the pull | Medium | Bug | S |
| SH-M10 | Recognise a running spikehog when port owners are not visible | Medium | Bug | S |
| SH-M11 | Cap the journal list in live mode | Medium | Performance | S |
| SH-M12 | Stop a live poll from wedging "Завантажити ще" | Medium | Bug | S |
| SH-M13 | Keep the header pause menu in step with the real protection status | Medium | Bug | M |
| SH-M14 | Show the date in journal rows for the 24 h and 7 d windows | Medium | Bug | S |
| SH-M15 | Stop device saves from reverting a profile changed elsewhere | Medium | Bug | M |
| SH-M16 | Test the critical web flows: pause, journal paging, rule removal, `useLoad` | Medium | Tech debt | M |
| SH-L1 | Stop treating any quick Blocky exit as proof the settings are bad | Low | Bug | S |
| SH-L2 | Report a clean `docker stop` as success; check `os.ErrProcessDone` | Low | Bug | S |
| SH-L3 | Relay SIGUSR1 to Blocky and handle SIGHUP in `spikehog-dns` | Low | Bug | S |
| SH-L4 | Detect rule-file replacement by file identity, not only mtime and size | Low | Bug | S |
| SH-L5 | Warn once, not every second, while a rule file cannot be read | Low | Tech debt | S |
| SH-L6 | Pass only the managed keys of `settings.yml` to Blocky | Low | Security | S |
| SH-L7 | List `go.mod`/`go.sum` among the Blocky files spikehog edits | Low | Tech debt | S |
| SH-L8 | Serialise the profile snapshot with `SetProfiles` | Low | Bug | S |
| SH-L9 | Order the activity query before its `LIMIT` | Low | Bug | S |
| SH-L10 | Stop `GET /api/settings` writing a scratch config directory | Low | Performance | S |
| SH-L11 | Test the one-at-a-time list refresh | Low | Tech debt | S |
| SH-L12 | Measure journal counts and search on a large log | Low | Performance | S |
| SH-L13 | Check port 8080 in the installer | Low | Bug | S |
| SH-L14 | Say "could not check" instead of "port 53 is free" | Low | Bug | S |
| SH-L15 | Parse the gateway and LAN address robustly | Low | Bug | S |
| SH-L16 | Fail clearly on docker-compose v1 older than 1.27 | Low | Bug | S |
| SH-L17 | Pin workflow actions by SHA and narrow the token | Low | Security | S |
| SH-L18 | Keep pre-release tags off `:latest` | Low | Bug | S |
| SH-L19 | Tighten the install skill's SSH and temp-file handling | Low | Security | S |
| SH-L20 | Guard rule removal and "Дозволити" against double clicks | Low | Bug | S |
| SH-L21 | Use the Setup password rules in Settings too | Low | Bug | S |
| SH-L22 | Give web API requests a timeout | Low | Bug | S |
| SH-L23 | Say "DNS is down" only for `blocky_unavailable` | Low | Bug | S |
| SH-L24 | Recover journal live mode after the log is cleared | Low | Bug | S |
| SH-L25 | Handle an invalid journal filter taken from the URL | Low | Bug | S |
| SH-L26 | Handle a failed logout | Low | Tech debt | S |

Counts: Critical 0 · High 4 · Medium 16 · Low 26.

## Scope and method

**Read.** `CLAUDE.md` and the rules `panel.md`, `security.md`, `errors.md`, `fork.md`, `installer.md`,
`typescript.md`, `testing.md`, `principles.md`, `ai-rules.md`. In full:
- `spikehog/panel`: `server.go`, `auth.go`, `sessions.go`, `limiter.go`, `tokens*.go`, `mcp.go`,
  `mcp_manage.go`, `backup.go`, `config.go`, `preferences.go`, `ui.go`.
- `spikehog/cmd/spikehog-panel/main.go`.

Four parallel read-only passes covered the rest:
- **DNS path:** `rulesresolver`, `rulefile`, `blockyconf`, `neigh`, `cmd/spikehog-dns`, the
  `server/server.go` edit, `config/config.yml`.
- **Panel domain:** rules, devices, querylog, settings, lists, ops, the Blocky client.
- **Installer and delivery:** `install.sh`, Dockerfile, compose, `integrations/`, the image workflow.
- **Web UI:** `spikehog/panel/web/src`.

Every card's key locations were re-read before the card was written.

**Tools run.**

| Check | Result |
|-------|--------|
| `go vet ./spikehog/...` | clean |
| `golangci-lint run ./spikehog/...` | 0 issues |
| `go test -race -count=1 ./spikehog/...` | pass. Coverage: rulesresolver 92%, rulefile 88%, blockyconf 84%, neigh 87% |
| `govulncheck ./spikehog/...` | 16 reachable standard-library vulnerabilities with the local go1.27.1 (SH-M7) |
| `npm run check` (tsc, eslint, vitest) | pass, 96 tests |
| `npm audit --omit=dev` | 0 vulnerabilities |

**Not run or not covered.**
- shellcheck and hadolint are not installed; `install.sh` and `preflight.sh` were checked with `sh -n` and
  read by hand.
- No image was built, and nothing ran on Linux or in a container. Kernel neighbour behaviour, PID 1
  signal handling and power-loss behaviour are reasoned from code and documentation, and the cards say so.
- GHCR was not queried, so which version `:latest` holds today is unconfirmed.
- No benchmarks were run on ARM hardware.
- Blocky's own packages were not audited.

**Checked and found sound.**
- **Panel auth:** every API route except login and setup sits behind `requireSession`. Tokens and
  sessions come from `crypto/rand` and are stored as SHA-256 hashes, with constant-time compares. bcrypt
  runs at cost 12. The 72-byte bcrypt limit is enforced.
- **Panel requests:** CSRF is covered by JSON-only writes plus the Origin check. The CSP is strict. Error
  bodies are generic.
- **MCP:** every write tool goes through `mcpWrite`, which checks the token's scope.
- **Query log:** SQL uses bound parameters and is opened read-only.
- **Rule input:** input is normalised before it reaches rule files (`[a-z0-9-_.]` only), so it cannot
  inject lines.
- **DNS path:** rule swaps are atomic. A broken rule file keeps the current rules, and invalid settings
  fall back to `config.yml`.
- **Blocky boundary:** the Blocky API binds `127.0.0.1:4000`. The edit to `server/server.go` matches
  `fork.md`.
- **Installer:** it is POSIX, and its body is one `case`, so a truncated `curl | sh` runs nothing. It
  keeps the user's config on a reinstall.
- **Image:** `scratch`, running as `USER 100`.
- **Web UI:** no XSS sinks. The token secret is held only in component state.

---

## High

#### [SH-H1] Gate the first-run password setup and refuse public exposure

- **Type:** Security
- **Priority:** High
- **Labels:** `audit`, `spikehog`, `security`, `installer`, `panel`
- **Estimate:** M

**Problem.** `POST /api/setup` is public and accepts the first password anyone sends. Between
`compose up` and the owner's first visit, whoever reaches `:8080` owns the panel. That means blocking,
the query log, device profiles and MCP tokens.

There are three ways to reach it:
- **The LAN:** any guest or IoT device on the network.
- **DNS rebinding:** a page the owner opens during that window. `sameOriginWrites` compares `Origin`
  with the request's own `Host`, so a rebound name passes, and the panel never checks `Host`. Blocky's
  rebinding protection does not help yet, because the LAN still resolves through the router at that point.
- **A public address:** the installer advertises "VPS" as a target. Both containers use host networking,
  and the panel and DNS bind every interface. On a VPS, or on a host with a global IPv6 address, that
  also makes port 53 an open recursive resolver, which can be abused for amplification and gets hosts
  suspended.

**Locations**
- `spikehog/panel/server.go:101,168-191`: `handleSetup` has no secret and no limiter.
- `spikehog/panel/auth.go:88-98`: `Setup` refuses only once a hash exists.
- `spikehog/panel/server.go:473-479`: the Origin check uses `r.Host`; nothing validates `Host`.
- `spikehog/panel/config.go:13`: the panel listens on `:8080`.
- `spikehog/config/config.yml:110`: `dns: 53` listens on every interface, with no client ACL.
- `spikehog/docker-compose.yml:11,25`: `network_mode: host`.
- `spikehog/install.sh:3`: "VPS" is listed. Lines 166 and 268-269 print the URL and ask the user to set
  the password later.

**Suggested fix**
1. Make setup require a one-time code. The panel creates it on first start and keeps it in
   `panel/setup-code` (0600). The installer prints it (`docker compose exec panel … setup-code`), and so
   does the container log.
2. Refuse requests whose `Host` is neither an IP literal, `localhost`, a `*.local` / `*.lan` name, nor a
   name the user configured. This blocks DNS rebinding for every endpoint.
3. Drop "VPS" from the installer header. Warn, and ask for consent, when `LAN_IP` is not in RFC 1918
   space or the ULA range.

**Acceptance criteria**
- [ ] `POST /api/setup` without the right code answers 403 and stores no password; this is pinned by a
      handler test.
- [ ] A request with `Host: evil.example` is refused; there is a test for it.
- [ ] The installer refuses, or asks, on a host whose `LAN_IP` is public.

#### [SH-H2] Check custom upstreams before Blocky runs on them, or roll back

- **Type:** Bug
- **Priority:** High
- **Labels:** `audit`, `spikehog`, `dns`, `settings`
- **Estimate:** M
- **Confidence:** low. No upstream that never answers was tried against Blocky. Running
  `upstreams.init.strategy: fast` with one dead custom upstream would confirm it.

**Problem.** A custom upstream such as a mistyped `192.168.1.250`, or `tcp-tls:` to a host without DoT,
is checked only for format and by Blocky's config loader. The settings are saved and Blocky restarts with
them. Because of `strategy: fast`, Blocky starts anyway, so it does not exit and the supervisor never
rolls back. It then answers SERVFAIL for every query, and the whole network loses the internet.

The panel stays up, so a user who understands what happened can undo the change. A non-technical user
has no internet in which to find out. The same change is open to an MCP assistant through
`change_settings`. This breaks the invariant "DNS keeps answering".

**Locations**
- `spikehog/panel/settings_handler.go:270-290`: servers are checked only with `config.ParseUpstream`.
- `spikehog/config/config.yml:14-16`: `strategy: fast`.
- `spikehog/blockyconf/supervise.go:91-105`: the only rollback trigger is an exit within `QuickExit`.

**Suggested fix**
1. Panel: before saving custom servers, send each one a real query (for example `example.com A`) with a
   short timeout, using Blocky's upstream client for DoH and DoT. Answer `422 bad_upstream` when none
   answers.
2. Optionally, in the supervisor: after a restart with new settings, probe `127.0.0.1:53` for about 20 s.
   If resolution worked before but fails now, restart on `config.yml` alone and `Reject` the settings
   with a reason.

**Acceptance criteria**
- [ ] `PUT /api/settings` with an upstream that never answers returns `422 bad_upstream`, with a handler
      test using an unresponsive fake upstream.
- [ ] If the supervisor probe is added: a supervisor test with a fake probe shows the rollback and the
      `rejected` marker.

#### [SH-H3] Make installer downloads fail instead of writing empty config files

- **Type:** Bug
- **Priority:** High
- **Labels:** `audit`, `spikehog`, `installer`
- **Estimate:** S

**Problem.** `fetch` pipes `curl -fsSL … | $SUDO tee "$2"`. POSIX `sh` has no `pipefail`, so the
pipeline's status is `tee`'s. A 404 (for example a wrong `SPIKEHOG_REF`), a DNS error or a dropped
connection writes an empty or partial file and counts as success.

What follows:
- On a fresh install, `clientLookup:` is appended to the empty `config.yml`. Blocky then starts with no
  blocklists and without `ports.http: 127.0.0.1:4000` (so the panel cannot reach it), or fails on broken
  YAML.
- A rerun keeps the broken files, because existing `config/*` is "kept". This breaks the installer's
  idempotence rule.

**Locations**
- `spikehog/install.sh:185,187`: the pipelines through `tee`.
- `spikehog/install.sh:196`: `docker-compose.yml` is fetched the same way.
- `spikehog/install.sh:200-206`: existing files are kept.
- `spikehog/install.sh:210-214`: the append to `config.yml`.

**Suggested fix.** Download into a temporary file in `$SPIKEHOG_DIR` (`mktemp`) with
`curl -fsSL -o "$tmp"` or `wget -qO "$tmp"`. Check the exit status and that the file is non-empty, then
`mv` it into place. On failure, `die` and name the URL.

**Acceptance criteria**
- [ ] With `SPIKEHOG_REF=nonexistent`, the installer exits non-zero, names the URL and leaves no
      `config/*.yml` behind.
- [ ] A rerun with a valid ref then installs correct files.
- [ ] `sh -n` and `shellcheck -s sh` pass.

#### [SH-H4] Stop an IP-only device from taking over a new MAC at its old address

- **Type:** Bug
- **Priority:** High. A parental control moves silently to the wrong machine.
- **Labels:** `audit`, `spikehog`, `panel`, `devices`
- **Estimate:** S

**Problem.** A device known only by its IP (MAC `""`) keeps its last address forever, because
`trimAddresses` always keeps one address. When a new MAC later appears at that IP, `observe` simply
gives the old record that MAC. Nothing checks when the old device was last at that address.

Example:
1. A tablet was recorded without a MAC as `.20`, named "Kid tablet" and given the kids profile.
2. Weeks later DHCP gives `.20` to a parent's laptop.
3. The laptop becomes "Kid tablet", with safe search and the 18+ groups blocked.
4. The real tablet comes back as a new device with the standard profile.

Devices without a MAC are common: MACs are read from the neighbour table as it is now, but they are
applied to 24 hours of activity.

**Locations**
- `spikehog/panel/devices.go:226-228`: `owner.MAC, dev, dirty = s.MAC, owner, true`.
- `spikehog/panel/devices.go:229-231` and `merge` at `:267-273`: a MAC device inherits the name and
  profile.
- `spikehog/panel/devices.go:292-301`: `trimAddresses` always keeps one address.
- `spikehog/panel/devices_handler.go:131-138`: a MAC is attached only if the device is in the neighbour
  table at that moment.

**Suggested fix.** Adopt or merge only when the owner was at `s.IP` within `onlineWindow` of `s.First`.
Otherwise create a new device and let it own the address, which `owners()` already supports.

**Acceptance criteria**
- [ ] A new test: a kids device known only by IP, then a new MAC seen at that IP after the window, gives
      two devices. The new one is unnamed with the standard profile, and `ProfileEntries` no longer
      lists the IP.
- [ ] `TestDeviceNameFollowsItsMACToANewAddress` and `TestADeviceKnownByAddressJoinsItsMACDevice` still
      pass.

---

## Medium

#### [SH-M1] Close the kids-profile fail-open window after a neighbour-table miss

- **Type:** Security
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `dns`, `profiles`
- **Estimate:** M
- **Confidence:** low. This depends on kernel neighbour behaviour, which was not observed on Linux. Run
  `ip monitor neigh` with a new temporary IPv6 address and watch the first queries.

**Problem.** A new IPv6 privacy address or a fresh DHCP lease often has no neighbour entry when its first
query arrives. The cache stores the read time, and every lookup for the next `MissRefresh` (5 s) returns
`""`. During that time the device gets the default profile: no `adult` group and no safe search.

That covers the burst when a phone wakes up or a browser opens. Those answers then stay in the device's
caches for up to `caching.maxTime` (15 min).

**Locations**
- `spikehog/neigh/cache.go:48-50`: a miss newer than `MissRefresh` returns `""` without a re-read.
- `spikehog/neigh/cache.go:63-68`: the read time is stored even when the read misses.
- `spikehog/rulesresolver/resolver.go:119-122`: no MAC means the default profile.

**Suggested fix.** Re-read on a miss when the last read is older than about 250 ms, since a home-sized
dump costs well under a millisecond. Better still, keep the table live from netlink neighbour events
(`RTNLGRP_NEIGH`), which also takes dumps off the query path.

**Acceptance criteria**
- [ ] A `Cache` test: the entry appears 300 ms after the first miss, and a lookup 300 ms later returns
      the MAC.
- [ ] A manual check on Linux: the second query from a new address already carries the kids client name.

#### [SH-M2] Keep `rules.json` and the rule files consistent when rendering fails

- **Type:** Bug
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `panel`, `rules`
- **Estimate:** S

**Problem.** `save()` writes `rules.json`, the source of truth, first, and then renders three rule files
one by one.

If the render fails (for example a full SD card or wrong permissions):
- `Set`, `Remove` and `Replace` restore only the in-memory map, and the API answers 500.
- `rules.json` already holds the "failed" change. After a restart, `LoadRules` renders it, so a block or
  allow the user was told failed takes effect.
- A partial render leaves Blocky applying half a move until some later save.

**Locations**
- `spikehog/panel/rules.go:321-338`: `save` writes `rules.json`, then calls `render()`.
- `spikehog/panel/rules.go:197-205`: `Set` rolls back memory only. `Remove` (`:239-243`) and `Replace`
  (`:300-304`) do the same.
- `spikehog/panel/rules.go:363-373`: `render` writes the files one at a time.

**Suggested fix.** After restoring memory, call `save()` again with the old state, best-effort, and log
if that fails too. Alternatively, render first and write `rules.json` last, re-rendering from memory on
failure.

**Acceptance criteria**
- [ ] A test that makes rendering fail (a directory where `rules/denylist.txt` should be): after `Set`
      returns an error, `rules.json`, `List()`, the rule files and a fresh `LoadRules` all show the old
      state.

#### [SH-M3] Move device observation and the profile sync off `GET /api/devices`

- **Type:** Bug
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `panel`, `devices`
- **Estimate:** M
- **Depends on:** `SH-H4` (fix the adoption rule before running it on a timer)

**Problem.** `Observe` and `SetProfiles` run only inside `Ops.Devices`, which is called from
`GET /api/devices`, the Overview and MCP reads.

So a MAC-less kids device that moves to a new IP is unfiltered until someone opens the Devices screen.
Its old IP keeps the kids profile for whichever device receives it next. It also means a GET writes
`devices.json` and `profiles.txt`, against `panel.md`'s "no GET that changes state" rule. That is not a
CSRF risk, because the cookie is SameSite=Strict.

**Locations**
- `spikehog/panel/devices_handler.go:141-148`: `Observe` and `SetProfiles` run inside the read.
- `spikehog/panel/ops.go:157` and `spikehog/panel/mcp_read.go:88`: the other callers.
- `spikehog/panel/devices.go:634-637`: devices without a MAC get a profile for every IP they own.

**Suggested fix.** Add a panel ticker, about once a minute, tied to the server context: activity, then
`Observe`, then the profile sync, with errors logged. `GET /api/devices` then only reads.

**Acceptance criteria**
- [ ] With no HTTP traffic, an IP change of a MAC-less kids device reaches `profiles.txt` within one
      tick.
- [ ] A handler test shows `GET /api/devices` leaves the mtime of `devices.json` unchanged.
- [ ] The ticker stops on shutdown, and a test checks for goroutine leaks.

#### [SH-M4] Resolve the rules directory in one place for the panel and the resolver

- **Type:** Bug
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `dns`, `panel`
- **Estimate:** S

**Problem.** The two sides find the rules directory differently:
- The resolver reads `$SPIKEHOG_RULES_DIR`, falling back to a hard-coded `/app/data/rules`.
- The panel writes to `$SPIKEHOG_DATA_DIR/rules`.

With a non-default `SPIKEHOG_DATA_DIR`, which `CLAUDE.md` documents, the panel writes where the resolver
never looks. Rules and kids profiles are then silently never applied. The only symptom is "not applied"
after `WaitApplied` times out.

**Locations**
- `spikehog/rulefile/rulefile.go:49-56`: `Dir()` uses the environment variable or `DefaultDir`.
- `spikehog/panel/rules.go:535`: `Dir: filepath.Join(cfg.DataDir, "rules")`.

**Suggested fix.** Add one function, for example `rulefile.DirIn(dataDir)`, built from
`SPIKEHOG_DATA_DIR`, and use it on both sides. Drop or document `SPIKEHOG_RULES_DIR`.

**Acceptance criteria**
- [ ] With only `SPIKEHOG_DATA_DIR=/x` set, both sides use `/x/rules`, pinned by a unit test.

#### [SH-M5] Make `writeFileAtomic` durable across power loss

- **Type:** Bug
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `panel`, `reliability`
- **Estimate:** S
- **Confidence:** low. This depends on the filesystem: ext4's `auto_da_alloc` covers rename-over-existing
  in most cases, while f2fs, btrfs and others do not guarantee it. A power-cut test on a Pi would
  confirm it.

**Problem.** The temp file is renamed into place without `fsync` of the file or its directory. Home
boards lose power often.

A zero-length or old file after a power cut matters in two ways:
- `LoadAuth`, `LoadRules` and `LoadDevices` refuse to start on a corrupt file, so the panel stays down
  until someone repairs it by hand. DNS keeps running.
- A lost `auth.json` reopens first-run setup (see SH-H1).

**Locations**
- `spikehog/panel/auth.go:214-243`: `writeFileAtomic`, used by every panel state file.
- `spikehog/cmd/spikehog-panel/main.go:107-134`: any load error stops the panel from starting.

**Suggested fix.** Call `tmp.Sync()` before `Close`. After `Rename`, open the directory and `Sync()` it.
The write rate is low: `tokens.go` already throttles last-use writes to spare SD cards.

**Acceptance criteria**
- [ ] `writeFileAtomic` syncs the file and the directory, and a unit test still covers the replace path.
- [ ] A manual check: a power cut right after a rule change leaves valid `rules.json` and `auth.json`.

#### [SH-M6] Harden the password and token limiter

- **Type:** Security
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `panel`, `auth`
- **Estimate:** M

**Problem.** `LoginLimiter` keys on the client address only, with a fixed one-minute lockout after five
failures. This causes three problems:
- **Unlimited guessing from many addresses.** An attacker on the LAN can rotate IPv6 privacy addresses
  (or several IPv4 ones) and guess without limit.
- **CPU starvation on small boards.** Each guess is a bcrypt verify at cost 12, about 0.3–1 s of CPU on a
  Pi. Parallel guesses from many addresses compete with Blocky for the CPU on small boards, which slows
  DNS.
- **Unbounded memory.** The `clients` map is never pruned, apart from `Succeed`. The same applies to
  `mcpLimiter`, which records wrong MCP tokens from any address.

**Locations**
- `spikehog/panel/limiter.go:8-11`: five failures, then a one-minute lockout.
- `spikehog/panel/limiter.go:51-73`: per address only, with no global cap.
- `spikehog/panel/limiter.go:15-20`: the map is never pruned.
- `spikehog/panel/server.go:200-239`: login. Password change is at `:262-306`.
- `spikehog/panel/mcp.go:60-85`: the MCP gate.

**Suggested fix**
1. Key IPv6 addresses by their /64 prefix.
2. Add a global limiter, for example at most N password checks per minute across all clients, and a
   semaphore of 1–2 concurrent bcrypt verifications.
3. Make the lockout grow (1, 5, 15 minutes and so on).
4. Prune expired entries, and cap the map size.

**Acceptance criteria**
- [ ] Tests:
  - two IPv6 addresses in the same /64 share one budget;
  - the global cap refuses the N+1th check within the window;
  - expired entries are pruned.
- [ ] No more than two bcrypt verifications run at once, verified with a counter in a test.

#### [SH-M7] Build with a patched, pinned Go toolchain and run govulncheck in CI

- **Type:** Security
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `supply-chain`, `ci`
- **Estimate:** S
- **Confidence:** low for released images. They build on the floating `golang:alpine`, so the toolchain
  in each published image is unknown. Running `go version -m` on the published binaries would confirm it.

**Problem.** `govulncheck ./spikehog/...` with go1.27.1 (the version in `go.mod` and on the local
machine) reports 16 reachable standard-library vulnerabilities. They are fixed in go1.27.2–1.27.5.

Two of them affect code paths the panel uses:
- **GO-2026-6859:** a race in `MaxBytesReader` that can crash an HTTP/1 server. `readJSON` and
  `readBackup` use `MaxBytesReader`.
- **GO-2026-6609:** no limit on the size of parsed `Range` headers. The UI file server is affected.

The Dockerfile uses the floating `golang:alpine` and `node:24-alpine` tags. Builds are therefore not
reproducible, and nothing stops a release from being built on an old toolchain. No CI step runs
govulncheck.

**Locations**
- `spikehog/Dockerfile:10,18`: the floating base images.
- `.github/workflows/spikehog-image.yml`: no vulnerability scan.
- `govulncheck` output: GO-2026-7052, 7051, 7049, 7038, 6859, 6809, 6617, 6613, 6612, 6611, 6610,
  6609, 6608, 6607, and others.

**Suggested fix**
1. Pin `golang:1.27.5-alpine@sha256:…` and `node:24-alpine@sha256:…`, and let Dependabot update them.
2. Add a `govulncheck ./spikehog/...` step to `spikehog-image.yml`.
3. Do not edit `go.mod`, which is Blocky's file (`fork.md`); pin the toolchain in the Dockerfile.

**Acceptance criteria**
- [ ] Both `FROM` lines carry a version and a digest.
- [ ] CI fails on a reachable vulnerability.
- [ ] `go version -m` on the published `spikehog-panel` shows go ≥ 1.27.5.

#### [SH-M8] Install files and the image from the same version

- **Type:** Bug
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `installer`, `release`
- **Estimate:** S
- **Confidence:** low. The GHCR contents of `:latest` were not checked.

**Problem.** The installer fetches its files from `main` but pulls `ghcr.io/appstead/spikehog:latest`,
and `:latest` moves only on `spikehog-v*` tags. The only tag, `spikehog-v0.1.0`, is 27 commits behind
`main` and has no `/mcp` and no `integrations/`.

So users who follow the README or the install skill get an image without the AI-assistant section the
docs describe. Later, `main`'s `config.yml` or compose file can use keys the older image rejects, and a
fresh install would then fail to start DNS.

**Locations**
- `spikehog/install.sh:19,24`: files come from `main`; the image is `:latest`.
- `.github/workflows/spikehog-image.yml:49`: `latest` moves only on tags.
- `spikehog/integrations/claude-code/skills/spikehog-install/SKILL.md:138-142` and `README.md:100-136`:
  both describe MCP tokens.

**Suggested fix.** Release after each feature merge, or pin the installer's file ref and the default
image to the same release tag (for example a `SPIKEHOG_VERSION` set when releasing). Docs should say
which version a feature needs.

**Acceptance criteria**
- [ ] A fresh install fetches its files and the image from one version.
- [ ] Every feature the README and the skill describe exists in that image.

#### [SH-M9] Make `uninstall` reachable, and touch systemd-resolved only after the pull

- **Type:** Bug
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `installer`
- **Estimate:** S

**Problem.** Three gaps break `installer.md`'s rule that `uninstall` undoes every system change:
- **No local copy to run.** Users are told to run `sh install.sh uninstall`, but `curl | sh` saves no
  `install.sh`.
- **Port 53 is freed before the pull.** `check_port53` disables the systemd-resolved stub and relinks
  `/etc/resolv.conf` before `start()` pulls the image. A failed pull leaves the host with the stub off
  and nothing running.
- **`uninstall` needs Docker first.** It calls `check_docker` before restoring resolved, so a host without
  Docker cannot be restored.

**Locations**
- `spikehog/install.sh:275`: prints `sh install.sh uninstall`.
- `spikehog/install.sh:316-319`: `check_port53` runs before `install_files` and `start`.
- `spikehog/install.sh:283,292-300`: `uninstall` calls `check_docker` before it restores resolved.

**Suggested fix**
1. Save `install.sh` to `$SPIKEHOG_DIR` and print `sh /opt/spikehog/install.sh uninstall`.
2. Run `$COMPOSE pull` before freeing port 53.
3. In `uninstall`, skip the compose steps when Docker is unavailable, but still restore resolved.

**Acceptance criteria**
- [ ] After a failed pull, resolved is untouched.
- [ ] `/opt/spikehog/install.sh` exists after an install.
- [ ] `uninstall` restores resolved on a host without Docker.

#### [SH-M10] Recognise a running spikehog when port owners are not visible

- **Type:** Bug
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `installer`, `integrations`
- **Estimate:** S

**Problem.** When `sudo` asks for a password (or the installer runs without root), `ss -p` cannot show
owner names. spikehog's own containers then appear as `unknown`, and the `^spikehog` / `^blocky`
filters do not match them.

On a reinstall or upgrade, preflight answers `blocked` and points the user to "another DNS server
(Pi-hole, AdGuard Home, dnsmasq?)" that does not exist. The installer's port check is wrong in the same
way.

**Locations**
- `spikehog/integrations/claude-code/skills/spikehog-install/preflight.sh:18-29,76-103`.
- `spikehog/install.sh:58-60,106-114,144`.

**Suggested fix.** When the owner is `unknown` and `docker ps` shows `spikehog` / `spikehog-panel`
running, count ports 53 and 8080 as spikehog's. Otherwise report "port in use, owner unknown" without
naming other products.

**Acceptance criteria**
- [ ] On a host with spikehog running and a password-protected `sudo`, preflight answers `ready` with an
      `existing_install` line.

#### [SH-M11] Cap the journal list in live mode

- **Type:** Performance
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `web`, `journal`
- **Estimate:** S

**Problem.** Live mode is on by default. Every 5 s it puts new rows on top of the list and never drops
old ones. The list resets only when a whole page of 50 arrives in one tick.

At a normal home rate of a few queries per second, a tab left open grows without bound. At 2 queries
per second that is about 57,000 `<tr>` after 8 hours, which hurts phones most.

**Locations**
- `spikehog/panel/web/src/screens/journal/Journal.tsx:96-103`: the merge `[...fresh, ...prev.items]`.
- `spikehog/panel/web/src/screens/journal/Journal.tsx:61`: live mode is on by default.
- `spikehog/panel/web/src/screens/journal/Journal.tsx:290`: every item is rendered.

**Suggested fix.** After a merge, keep only the newest N rows (for example 500), and set `next` to the id
of the last row kept. The cursor is exclusive (`rowid < cursor`), so "Завантажити ще" keeps working.

**Acceptance criteria**
- [ ] A fake-timer test with 10 new rows per tick: after 100 ticks there are at most N rows, and
      "Завантажити ще" asks for `cursor=<last kept id>`.

#### [SH-M12] Stop a live poll from wedging "Завантажити ще"

- **Type:** Bug
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `web`, `journal`
- **Estimate:** S

**Problem.** `loadMore` and the live poll share `seq`. If a live tick fires while an older page is still
loading, `loadMore` discards its own answer, and `more: true` is never reset. The button then stays
disabled until the filter changes, and the click is lost with no toast. On a Pi with a 7-day window this
is likely.

**Locations**
- `spikehog/panel/web/src/screens/journal/Journal.tsx:158-166`: `loadMore` takes `++seq.current` and
  drops its answer on a mismatch.
- `spikehog/panel/web/src/screens/journal/Journal.tsx:89`: the live load also takes `++seq.current`.
- `spikehog/panel/web/src/screens/journal/Journal.tsx:102`: the live merge keeps `more: true`.

**Suggested fix.** Give `loadMore` its own sequence (or an `AbortController`), and apply the live merge on
top of the latest state. At the very least, reset `more` whenever an answer is dropped, or pause live
polling while `more` is true.

**Acceptance criteria**
- [ ] A test with a slow cursor request and a live tick in between ends with the older rows added and the
      button enabled.

#### [SH-M13] Keep the header pause menu in step with the real protection status

- **Type:** Bug
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `web`, `protection`
- **Estimate:** M

**Problem.** `PauseMenu` loads the status once, and again only on this tab's own `statusChanged` event.
This causes three failures:
- **A timed pause looks permanent.** When a pause ends on the server, the header still shows "Захист на
  паузі" while the sidebar card says active.
- **Other clients' changes never show.** Pauses from another device or an MCP assistant do not appear.
- **One error hides the control.** An error at mount sets the status to `null`, which renders nothing,
  with no retry.

On phones there is no sidebar card, so this menu is the only protection indicator there.

**Locations**
- `spikehog/panel/web/src/shell/PauseMenu.tsx:23-35`: loads once, plus on the event; an error sets `null`.
- `spikehog/panel/web/src/shell/PauseMenu.tsx:68-70`: `null` renders nothing.
- `spikehog/panel/web/src/shell/ProtectionCard.tsx:40`: polls every 15 s.

**Suggested fix.** Use one shared status hook or store that polls every 15 s and also reacts to
`statusChanged`, and use it in both components. Show "unknown" instead of hiding the control.

**Acceptance criteria**
- [ ] A test: after a 5-minute pause, the fake `/api/status` flips back to enabled, and the header shows
      "Захист активний" within one poll.
- [ ] A 502 at mount, followed by a successful poll, brings the control back.

#### [SH-M14] Show the date in journal rows for the 24 h and 7 d windows

- **Type:** Bug
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `web`, `journal`, `time`
- **Estimate:** S

**Problem.** Rows show only `HH:MM:SS`, in local time. In the default 24-hour window, "23:50:12" can mean
yesterday or today. In the 7-day window, rows from different days look the same. Someone checking when a
device reached a phishing domain can read the wrong day.

**Locations**
- `spikehog/panel/web/src/screens/journal/Journal.tsx:362`: `timeOfDay(e.time)`.
- `spikehog/panel/web/src/lib/format.ts:33-37`: `timeOfDay`.

**Suggested fix.** Show the day (for example "вчора 23:50", or a short date) on rows that are not from
today. Put the full local date and time in `<time dateTime>` and `title`.

**Acceptance criteria**
- [ ] A row from yesterday shows a day marker, and a row from today shows only the time.
- [ ] The formatter has unit tests.

#### [SH-M15] Stop device saves from reverting a profile changed elsewhere

- **Type:** Bug
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `web`, `panel`, `devices`
- **Estimate:** M

**Problem.** The Devices screen sends name, kind and profile together, taken from a snapshot up to 30 s
old, and the server replaces the whole record.

If another tab or an MCP assistant switches a device to "Дитячий", a rename from a stale tab sends
`profile: "standard"`. The kids profile is then removed without notice.

**Locations**
- `spikehog/panel/web/src/screens/devices/Devices.tsx:36-38`: `settingsOf` copies the snapshot.
- `spikehog/panel/web/src/screens/devices/Devices.tsx:244,337`: profile and rename saves send all three
  fields.
- `spikehog/panel/devices_handler.go:100-104`: `deviceBody` requires every field.

**Suggested fix.** Make `PUT /api/devices` partial, keeping fields that are absent (pointer fields, as
`updateDeviceInput` already does for MCP). Have the UI send only the field that was edited.

**Acceptance criteria**
- [ ] A handler test: a rename without `profile` keeps `kids`.
- [ ] A UI test: a rename sends no `profile`.

#### [SH-M16] Test the critical web flows: pause, journal paging, rule removal, `useLoad`

- **Type:** Tech debt
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `web`, `tests`
- **Estimate:** M

**Problem.** The testing policy is `with-change`, but SH-M11–SH-M13 and SH-L20 all sit in untested
paths:
- No test covers a successful pause or resume. `api/pause` appears only in a 401 test.
- No test covers journal paging or the live merge.
- No test covers rule removal or undo.
- `useLoad`, which every screen uses, has no test for out-of-order answers or poll errors.

**Locations**
- `spikehog/panel/web/src/app.test.tsx:67`: the only test that touches `api/pause`.
- `spikehog/panel/web/src/screens/journal/Journal.test.tsx:80-96`: tests only "holds still while a row
  is open".
- `spikehog/panel/web/src/screens/lists/Lists.test.tsx:69`: tests adding a rule only.
- `spikehog/panel/web/src/lib/useLoad.ts`: no tests.

**Suggested fix.** Add tests for:
- the ProtectionCard toggle and the timed countdown;
- the PauseMenu choices;
- the journal live merge, load more, and the reset;
- rule removal, undo and "Повернути";
- `useLoad` ignoring a stale answer and keeping data on a poll error.

**Acceptance criteria**
- [ ] The tests exist and `npm run check` passes.
- [ ] Each test fails on the bug it pins (SH-M11–SH-M13) before that bug is fixed.

---

## Low

#### [SH-L1] Stop treating any quick Blocky exit as proof the settings are bad

- **Type:** Bug · **Priority:** Low · **Labels:** `audit`, `spikehog`, `dns`, `supervisor` · **Estimate:** S
- **Confidence:** low. Not run.

**Problem.** Any exit within `QuickExit` (30 s) of starting with the panel's settings is recorded as
`Reject`, even when the cause had nothing to do with them. Examples are port 53 busy at boot, or an OOM
kill.

If the follow-up start on `config.yml` then works, the user's valid settings stay off until they change
a setting or restart the container. The panel meanwhile shows "stopped right after starting with these
settings".

**Locations**
- `spikehog/blockyconf/supervise.go:91-101`.
- `spikehog/blockyconf/prepare.go:37`.

**Suggested fix.** In `Prepare`, validate the merged config with Blocky's `validate` command, and reject
only on a validation failure. If validation passes, retry the settings once after a back-off.

**Acceptance criteria**
- [ ] A supervisor test: a quick exit whose config passes validation is not marked rejected and is
      retried.

#### [SH-L2] Report a clean `docker stop` as success; check `os.ErrProcessDone`

- **Type:** Bug · **Priority:** Low · **Labels:** `audit`, `spikehog`, `dns` · **Estimate:** S

**Problem.** `exec.CommandContext` makes `Wait` return `context.Canceled` once the context ends, even
when Blocky exits 0. So every `docker stop` logs `ERROR "the DNS server stopped"` and exits 1.

`stop` also checks for `syscall.ESRCH`, but `os.Process.Signal` returns `os.ErrProcessDone` when the
process has already exited. In that case it returns early and loses Blocky's real exit error.

**Locations**
- `spikehog/cmd/spikehog-dns/main.go:54-58,70-72`.
- `spikehog/blockyconf/supervise.go:108-113`.

**Suggested fix.** On the context-done path, treat `context.Canceled`, exit 0 and SIGTERM as success.
Check `os.ErrProcessDone`, and always drain `exited`.

**Acceptance criteria**
- [ ] A test with a fake `Process` whose `Stop` returns `os.ErrProcessDone`: `stop` returns the `Wait`
      error.
- [ ] `docker stop` exits 0 with no error log.

#### [SH-L3] Relay SIGUSR1 to Blocky and handle SIGHUP in `spikehog-dns`

- **Type:** Bug · **Priority:** Low · **Labels:** `audit`, `spikehog`, `dns`, `image` · **Estimate:** S
- **Confidence:** low. Not run as PID 1 in a container.

**Problem.** `spikehog-dns` is PID 1 and subscribes only to SIGINT and SIGTERM:
- Blocky's documented `docker kill -s SIGUSR1` (dump config and stats) never reaches Blocky.
- SIGHUP ends `spikehog-dns` (the Go runtime's default for SIGHUP), and with it Blocky, without a graceful
  shutdown.

**Locations**
- `spikehog/cmd/spikehog-dns/main.go:42`.
- `server/server_config_trigger.go:14` (Blocky's SIGUSR1 handler).

**Suggested fix.** Relay SIGUSR1 to the child. Relay or ignore SIGHUP.

**Acceptance criteria**
- [ ] `docker kill -s SIGUSR1 spikehog` prints Blocky's configuration.
- [ ] SIGHUP does not restart the container.

#### [SH-L4] Detect rule-file replacement by file identity, not only mtime and size

- **Type:** Bug · **Priority:** Low · **Labels:** `audit`, `spikehog`, `dns` · **Estimate:** S
- **Confidence:** low. This needs two same-size writes within the filesystem's timestamp granularity.

**Problem.** `fileStamp` compares only mtime and size. Two writes of the same length within one timestamp
tick are missed: for example `abc.com` changed to `abd.com`, within about 4 ms on ext4 or 2 s on FAT or
exFAT data disks. The second write is then never loaded, and `.applied` keeps the old version.

**Locations**
- `spikehog/rulesresolver/resolver.go:40-43,306-308,334-341`.

**Suggested fix.** Add the inode (`Stat_t.Ino`) or ctime to `fileStamp`, or hash the contents; the files
are small.

**Acceptance criteria**
- [ ] A test replaces a file with same-size content, resets its mtime with `os.Chtimes`, and sees the new
      rules within one poll.

#### [SH-L5] Warn once, not every second, while a rule file cannot be read

- **Type:** Tech debt · **Priority:** Low · **Labels:** `audit`, `spikehog`, `dns`, `logging` · **Estimate:** S

**Problem.** A read failure returns before the stamps are updated, so the 1-second ticker warns again
every second: 86,400 lines a day. Compose sets no log rotation, so the log grows without bound on small
boards. The "keep the current rules on a read error" branch is also untested.

**Locations**
- `spikehog/rulesresolver/resolver.go:284-295,311-318`.
- `spikehog/docker-compose.yml` has no `logging:` section.

**Suggested fix.** Remember the failing stamps and the last error. Warn when the error appears or
changes, and log at Info when it clears. Optionally add `logging: {options: {max-size: 10m}}` to
compose.

**Acceptance criteria**
- [ ] A test with an unreadable file over several polls: one warning, the current rules kept, and the
      new rules loaded once the file becomes readable.

#### [SH-L6] Pass only the managed keys of `settings.yml` to Blocky

- **Type:** Security · **Priority:** Low · **Labels:** `audit`, `spikehog`, `dns`, `settings` · **Estimate:** S

**Problem.** `Prepare` checks `settings.yml` with the lenient `ParseSettings`, which ignores unknown
keys, but then copies the raw bytes into `zz-panel.yml`. A hand-edited file with
`ports: {http: 0.0.0.0:4000}` would override `config.yml` and expose Blocky's unauthenticated API to the
LAN, breaking an invariant.

This needs write access to the data volume, so it is defence in depth.

**Locations**
- `spikehog/blockyconf/prepare.go:59-67`.
- `spikehog/blockyconf/settings.go:56-58`.

**Suggested fix.** Write `ParseSettings(raw).Marshal()` into the merged directory. Keep hashing the raw
file, so the watch logic is unchanged.

**Acceptance criteria**
- [ ] A `Prepare` test: an unmanaged key in `settings.yml` does not appear in `merged/zz-panel.yml`.

#### [SH-L7] List `go.mod`/`go.sum` among the Blocky files spikehog edits

- **Type:** Tech debt · **Priority:** Low · **Labels:** `audit`, `spikehog`, `fork` · **Estimate:** S

**Problem.** `git diff upstream/main HEAD` outside spikehog's own paths shows `server/server.go`, which is
documented, and also `go.mod` / `go.sum`: the MCP go-sdk, plus `x/crypto` and `glebarez/go-sqlite`
promoted to direct dependencies. `fork.md` lists only `server/server.go`, yet `go.mod` is the file most
likely to conflict when merging upstream.

**Locations**
- `.claude/rules/fork.md` ("Blocky files spikehog edits today").

**Suggested fix.** Add `go.mod` / `go.sum` (dependencies only) to that list.

**Acceptance criteria**
- [ ] The list matches `git diff --stat upstream/main HEAD` outside spikehog's paths.

#### [SH-L8] Serialise the profile snapshot with `SetProfiles`

- **Type:** Bug · **Priority:** Low · **Labels:** `audit`, `spikehog`, `panel`, `devices` · **Estimate:** S
- **Confidence:** low. The window is short, and the next `GET /api/devices` repairs it.

**Problem.** Callers take a `ProfileEntries()` snapshot, then call `SetProfiles`, under two separate
locks. A GET's stale snapshot can land after a PUT that set "kids", and remove its entry. The PUT still
answers `applied: true`.

**Locations**
- `spikehog/panel/devices_handler.go:146,284`.
- `spikehog/panel/backup.go:177`.
- `spikehog/panel/rules.go:381-411`.

**Suggested fix.** Add one `Ops.syncProfiles()` that holds a mutex across the snapshot and the write, and
use it in all three places.

**Acceptance criteria**
- [ ] A concurrent test under `-race` always ends with the kids MAC in `profiles.txt`.

#### [SH-L9] Order the activity query before its `LIMIT`

- **Type:** Bug · **Priority:** Low · **Labels:** `audit`, `spikehog`, `panel`, `querylog` · **Estimate:** S

**Problem.** `GROUP BY client_ip LIMIT 1000` has no `ORDER BY`. With more than 1000 client addresses in a
day (for example IPv6 privacy addresses), an arbitrary 1000 are kept. The others are never observed,
listed or profiled.

**Locations**
- `spikehog/panel/querylog.go:422-433`.

**Suggested fix.** Add `ORDER BY last_id DESC` inside the subquery, before `LIMIT`.

**Acceptance criteria**
- [ ] A test with a lowered cap and N+1 clients includes the most recently active one.

#### [SH-L10] Stop `GET /api/settings` writing a scratch config directory

- **Type:** Performance · **Priority:** Low · **Labels:** `audit`, `spikehog`, `panel`, `settings` · **Estimate:** S

**Problem.** Every settings read, and every MCP `get_settings`, runs Blocky's loader through `loadWith`.
That creates a temp directory, writes 2 files, and removes them again, which wears SD cards for a read.
`ChangeSettings` runs the loader three times.

**Locations**
- `spikehog/panel/settings_handler.go:145-157,292-314`.
- `spikehog/panel/blocky_check.go:16-39`.

**Suggested fix.** Cache the view, keyed by hashes of `config.yml` and `settings.yml`. Run the loader
only when validating a change.

**Acceptance criteria**
- [ ] Repeated GETs with unchanged files create nothing on disk.
- [ ] The settings tests pass.

#### [SH-L11] Test the one-at-a-time list refresh

- **Type:** Tech debt · **Priority:** Low · **Labels:** `audit`, `spikehog`, `panel`, `tests` · **Estimate:** S

**Problem.** No test checks that a second refresh during a running one answers `running: true` without
calling Blocky again. A regression would run several full downloads on a Pi.

**Locations**
- `spikehog/panel/lists_handler.go:60-86`.
- `spikehog/panel/lists_test.go:111-147`.

**Suggested fix.** Make the fake Blocky's refresh block on a channel, then send two POSTs.

**Acceptance criteria**
- [ ] `refreshes == 1`, both answers have `running: true`, and `finishedAt` is set after the channel is
      released.

#### [SH-L12] Measure journal counts and search on a large log

- **Type:** Performance · **Priority:** Low · **Labels:** `audit`, `spikehog`, `panel`, `querylog` · **Estimate:** S
- **Confidence:** low. Not measured.

**Problem.** `question_name LIKE '%q%'` and the counts in the threat condition scan the whole window,
which can be 7 days. Blocky's schema has no index on `client_ip` or `question_name`, and the panel cannot
add one. On a busy network running on a Pi, each search keystroke could take seconds.

**Locations**
- `spikehog/panel/querylog.go:279-282,497-503`.
- `querylog/database_writer.go:59-64`.

**Suggested fix.** Benchmark with about 1 million rows. If that is slow, cache counts per filter and
minute, the way `activityCache` does.

**Acceptance criteria**
- [ ] A benchmark figure is recorded, and either a cache is added or the result is documented as
      acceptable.

#### [SH-L13] Check port 8080 in the installer

- **Type:** Bug · **Priority:** Low · **Labels:** `audit`, `spikehog`, `installer` · **Estimate:** S

**Problem.** Only port 53 is checked. If another app holds 8080, the panel crash-loops and the installer
fails after a 3-minute `wait_healthy`, without naming the cause.

**Locations**
- `spikehog/install.sh:142-158,232,236-248`.

**Suggested fix.** Give `port53_listeners` a port parameter, and stop before `compose up`, naming the
process that holds 8080.

**Acceptance criteria**
- [ ] With 8080 busy, the installer stops early and names the process.

#### [SH-L14] Say "could not check" instead of "port 53 is free"

- **Type:** Bug · **Priority:** Low · **Labels:** `audit`, `spikehog`, `installer` · **Estimate:** S

**Problem.** Without `ss` or `netstat`, or with an old `ss` that rejects `-H`, the listener output is
empty, and the installer reports port 53 as free. Preflight already says `unchecked` in that case.

**Locations**
- `spikehog/install.sh:106-114,145`.

**Suggested fix.** Tell "no tool, or the tool failed" apart from "no listeners", and warn in the first
case.

**Acceptance criteria**
- [ ] On a host without `ss` or `netstat`, the installer warns that it could not check port 53.

#### [SH-L15] Parse the gateway and LAN address robustly

- **Type:** Bug · **Priority:** Low · **Labels:** `audit`, `spikehog`, `installer` · **Estimate:** S

**Problem.** Two cases go wrong:
- **Gateway.** `awk '{print $3}'` assumes the route reads `default via X`. For `default dev wg0` it
  yields `wg0`, which is then written as `clientLookup.upstream`.
- **LAN address.** With a full-tunnel VPN on the host, `LAN_IP` is the VPN address, and the user is told
  to put it in the router's DHCP settings. That would cut DNS for the whole network.

**Locations**
- `spikehog/install.sh:166-167`.
- `preflight.sh:105-108`.

**Suggested fix.** Take the field after `via`. Take `LAN_IP` from the interface of that default route,
and warn when it is not private or not on the gateway's subnet.

**Acceptance criteria**
- [ ] Tests or documented manual cases for `default via`, `default dev` and multipath routes.

#### [SH-L16] Fail clearly on docker-compose v1 older than 1.27

- **Type:** Bug · **Priority:** Low · **Labels:** `audit`, `spikehog`, `installer` · **Estimate:** S
- **Confidence:** low. This rests on compose 1.27 being the first release that made `version:` optional.

**Problem.** Any `docker-compose` binary is accepted, but `docker-compose.yml` has no `version:` key, so
older releases (Debian 11 ships 1.25) reject it at `pull`.

**Locations**
- `spikehog/install.sh:96-97`.

**Suggested fix.** Require version 1.27 or later, or the v2 plugin, with a plain message.

**Acceptance criteria**
- [ ] On compose 1.25 the installer stops and suggests `docker-compose-plugin`.

#### [SH-L17] Pin workflow actions by SHA and narrow the token

- **Type:** Security · **Priority:** Low · **Labels:** `audit`, `spikehog`, `ci` · **Estimate:** S

**Problem.** The workflow's third-party actions and its token are both wider than they need to be:
- Actions use mutable tags (`@v5`, `@v3`, `@v6`), and `packages: write` is granted to the whole
  workflow, including `pull_request` runs that execute PR code (`npm ci`, `make build`).
- Checkout keeps credentials, because `persist-credentials` is left at its default.

A moved tag could push the `:latest` image that every installer pulls.

**Locations**
- `.github/workflows/spikehog-image.yml:16-18,28,30,34,40,63`.

**Suggested fix**
1. Pin every `uses:` by commit SHA, with a version comment, and let Dependabot update them.
2. Set `permissions: contents: read` at the top, and grant `packages: write` only to the push job.
3. Set `persist-credentials: false` on checkout.

**Acceptance criteria**
- [ ] Every `uses:` is a 40-character SHA.
- [ ] PR runs have no `packages: write`.

#### [SH-L18] Keep pre-release tags off `:latest`

- **Type:** Bug · **Priority:** Low · **Labels:** `audit`, `spikehog`, `ci`, `release` · **Estimate:** S

**Problem.** `latest` is enabled for any `refs/tags/spikehog-v*`, so `spikehog-v1.0.0-rc1` would become
`:latest` for every user. The unanchored `type=match` patterns would also map it to `:1.0.0` and `:1.0`.
In addition, the build passes the version as `v1.2.3` while the image tag is `1.2.3`.

**Locations**
- `.github/workflows/spikehog-image.yml:47-49,55`.

**Suggested fix.** Use `type=semver`, or anchor the patterns with `$`. Enable `latest` only for
`^refs/tags/spikehog-v\d+\.\d+\.\d+$`, and strip the `v` in the Version step.

**Acceptance criteria**
- [ ] Pushing `spikehog-v1.0.0-rc1` publishes only `:1.0.0-rc1`.

#### [SH-L19] Tighten the install skill's SSH and temp-file handling

- **Type:** Security · **Priority:** Low · **Labels:** `audit`, `spikehog`, `integrations` · **Estimate:** S

**Problem.** The skill has four gaps:
- **Predictable temp path.** The installer is downloaded to the fixed `/tmp/spikehog-install.sh` and run
  as root. Another local user can plant or swap it.
- **Missing timeout.** Some SSH calls lack `-o ConnectTimeout=10`, which the skill's own rule requires.
- **Unvalidated target.** `<target>` is not validated, so a value starting with `-` becomes an ssh option.
- **Uninstall copy in `/tmp`.** Uninstall depends on `/tmp` surviving a reboot.

**Locations**
- `spikehog/integrations/claude-code/skills/spikehog-install/SKILL.md:23,34-38,88-100,148`.

**Suggested fix**
1. Download into `$(mktemp -d)` or the install directory.
2. Validate the target against `^[A-Za-z0-9._-]+@[A-Za-z0-9.:-]+$` and pass `--` before it.
3. Use the same SSH options on every call.
4. Run uninstall from the copy in `/opt/spikehog` (see SH-M9).

**Acceptance criteria**
- [ ] The skill has no fixed `/tmp` path.
- [ ] Every ssh call carries both options.
- [ ] Targets are validated.

#### [SH-L20] Guard rule removal and "Дозволити" against double clicks

- **Type:** Bug · **Priority:** Low · **Labels:** `audit`, `spikehog`, `web` · **Estimate:** S

**Problem.** The trash button and the Overview "Дозволити" button have no busy state:
- A double click on the trash button shows a success toast followed by the error toast for
  `rule_not_found`.
- A double click on "Дозволити" shows two success toasts whose undo buttons fight each other.

**Locations**
- `spikehog/panel/web/src/screens/lists/Lists.tsx:211-230,315`.
- `spikehog/panel/web/src/screens/overview/Overview.tsx:222-232`.
- `spikehog/panel/web/src/ui/ruleActions.ts:63-68`.

**Suggested fix.** Track in-flight domains and disable their buttons. Treat `rule_not_found` on removal
as already removed.

**Acceptance criteria**
- [ ] Two fast clicks send one request.

#### [SH-L21] Use the Setup password rules in Settings too

- **Type:** Bug · **Priority:** Low · **Labels:** `audit`, `spikehog`, `web` · **Estimate:** S

**Problem.** The Settings screen counts UTF-16 units and has no upper bound. A 40-letter Cyrillic
password (80 bytes, over the 72-byte bcrypt limit) gets the wrong advice, "щонайменше 10 символів".
`passwordProblem` already handles both limits and is used by Setup, so the rule is duplicated (DRY).

**Locations**
- `spikehog/panel/web/src/screens/settings/Settings.tsx:457,478-479`.
- `spikehog/panel/web/src/lib/password.ts:13-25`.

**Suggested fix.** Reuse `passwordProblem` in Settings.

**Acceptance criteria**
- [ ] An 80-byte password shows the "too long" text, and no request is sent.

#### [SH-L22] Give web API requests a timeout

- **Type:** Bug · **Priority:** Low · **Labels:** `audit`, `spikehog`, `web` · **Estimate:** S

**Problem.** `fetch` runs without a `signal`. When a phone drops off Wi-Fi, buttons can stay busy
("Входимо…", pause, restore) for minutes. `errors.md` requires a timeout on every network call.

**Locations**
- `spikehog/panel/web/src/api/client.ts:81-89`.

**Suggested fix.** Pass `AbortSignal.timeout(15_000)`, with a longer timeout for restore, and map the
abort to the `network` code.

**Acceptance criteria**
- [ ] A fetch that never resolves rejects with `network` after the timeout.

#### [SH-L23] Say "DNS is down" only for `blocky_unavailable`

- **Type:** Bug · **Priority:** Low · **Labels:** `audit`, `spikehog`, `web` · **Estimate:** S

**Problem.** Any error other than `unauthorized`, including `network`, makes the card say spikehog's DNS
is down and that sites will not open. That is usually false when only the panel is unreachable. Toggle
failures also replace the card instead of showing a toast.

**Locations**
- `spikehog/panel/web/src/shell/ProtectionCard.tsx:32-33,61-62,77-79`.

**Suggested fix.** Show the DNS-down state only for `blocky_unavailable`. Use `errorText` for other
errors, and report toggle failures with a toast.

**Acceptance criteria**
- [ ] Tests: `network` shows the "no connection to the panel" text, and a 502 `blocky_unavailable` shows
      the DNS-down card.

#### [SH-L24] Recover journal live mode after the log is cleared

- **Type:** Bug · **Priority:** Low · **Labels:** `audit`, `spikehog`, `web`, `journal` · **Estimate:** S
- **Confidence:** low. This rests on SQLite rowids restarting in a table without `INTEGER PRIMARY KEY`.

**Problem.** After `DELETE FROM log_entries`, new rowids start again from low numbers. A live tab keeps
only ids above its current top, so it shows the deleted rows forever and no new ones.

**Locations**
- `spikehog/panel/web/src/screens/journal/Journal.tsx:98-99`.
- `spikehog/panel/querylog.go:140`.

**Suggested fix.** When the newest id on the page is lower than the current top, replace the list instead
of merging.

**Acceptance criteria**
- [ ] A test where the live page returns lower ids replaces the list.

#### [SH-L25] Handle an invalid journal filter taken from the URL

- **Type:** Bug · **Priority:** Low · **Labels:** `audit`, `spikehog`, `web`, `journal` · **Estimate:** S

**Problem.** A stale link such as `/journal?client=tv` gets `bad_filter` from the server. The journal then
shows a generic error whose "try again" can never succeed.

**Locations**
- `spikehog/panel/web/src/screens/journal/Journal.tsx:41-47,271`.
- `spikehog/panel/queries_handler.go:139-151`.

**Suggested fix.** Validate `client` and the length of `q` in `filterFromURL`, or offer a reset when the
server answers `bad_filter`.

**Acceptance criteria**
- [ ] `/journal?client=tv` shows all devices, or offers a reset.

#### [SH-L26] Handle a failed logout

- **Type:** Tech debt · **Priority:** Low · **Labels:** `audit`, `spikehog`, `web` · **Estimate:** S

**Problem.** `try { await logout() } finally { onLoggedOut() }`, called as `void leave()`, has no
`catch`. A network failure becomes an unhandled rejection, and the user is not told that the session may
still be valid.

**Locations**
- `spikehog/panel/web/src/shell/Shell.tsx:42-48,63`.

**Suggested fix.** Catch the error, show `errorText` in a toast, then call `onLoggedOut()`.

**Acceptance criteria**
- [ ] A failed `/api/logout` produces no unhandled rejection and shows a toast.
