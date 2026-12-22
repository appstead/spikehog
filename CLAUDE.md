# AI Agent Instructions

Guidance for AI coding agents (Claude Code, Codex, Cursor, Aider, Copilot, JetBrains AI, …) in this
repository. `AGENTS.md` is a symlink to this file — edit only `CLAUDE.md`.

## Project

spikehog is a network-wide DNS blocker (ads, trackers, phishing, malware) for a home network. It runs in
Docker on any always-on Linux machine (Raspberry Pi, NAS, mini-PC) and becomes the network's DNS server.
It is a fork of [Blocky](https://github.com/0xERR0R/blocky) with full history, plus a password-protected
web panel. What matters most: DNS keeps answering (if spikehog is down, the whole network loses the
internet), low memory on small ARM boards, safe defaults for non-technical users.

| | |
|---|---|
| Languages | Go 1.27 (`go.mod`) · POSIX `sh` (installer) · TypeScript + Preact + Vite for the web UI (`spikehog/panel/web/`) |
| Frameworks | Blocky (DNS resolver chain) · chi router · gorm + pure-Go SQLite (`glebarez/sqlite`) · Ginkgo/Gomega in Blocky's tests |
| Data and infrastructure | SQLite query log `/app/data/querylog.db` · list cache `/app/data/lists` · panel state `/app/data/panel/` (incl. `settings.yml`) · panel-written rule files `/app/data/rules/` · config Blocky runs with `/app/data/blocky/` (written by `spikehog-dns`) · Docker (`scratch` image, host networking) · GHCR |
| Repository shape | Blocky's Go module at the root (upstream code) + spikehog's own code in `spikehog/` |

UI design (screens, states, onboarding, mobile, design system with light/dark tokens): the Penpot file
"spikehog". Plans for the panel: `spikehog/docs/plans/`.

## Commands

Run from the repository root.

| Command | Purpose |
|---------|---------|
| `go mod download` | Install Go dependencies |
| `docker build -f spikehog/Dockerfile -t spikehog:dev .` | Build the image |
| `docker run --rm -p 5399:53/udp -p 8099:8080 spikehog:dev` | Run it; then `dig @127.0.0.1 -p 5399 <name>` |
| `SPIKEHOG_DATA_DIR=/tmp/sh go run ./spikehog/cmd/spikehog-panel` | Run the panel alone — http://localhost:8080 (Blocky API expected at `127.0.0.1:4000`) |
| `cd spikehog/panel/web && npm ci && npm run dev` | The web UI with hot reload — http://localhost:5173, `/api` proxied to the panel on :8080 |
| `cd spikehog/panel/web && npm run build` | Build the UI into `spikehog/panel/ui/dist` (gitignored), which the next `go build` embeds |
| `SPIKEHOG_SRC=$PWD/spikehog SPIKEHOG_IMAGE=spikehog:dev sh spikehog/install.sh` | Installer against the local image (Linux; `SPIKEHOG_FORCE=1` elsewhere) |
| `sh spikehog/build-archive.sh <version> <darwin\|linux> <arch> dist` | Native archive (after `npm run build`); `SPIKEHOG_SRC=$PWD/spikehog SPIKEHOG_ARCHIVE=dist/<archive> sh spikehog/install.sh` installs it (on Linux add `SPIKEHOG_NATIVE=1`) |
| `make fmt` | gofmt + goimports |

**Gates** — rules and skills say "run the gates" and mean this list, for every part the change touched.

| Gate | Command |
|------|---------|
| lint | `golangci-lint run ./spikehog/...` (repository `.golangci.yml`) · Blocky code: `make lint` |
| compile | `go build ./... && go vet ./spikehog/...` |
| test | `go test -race ./spikehog/...` · one test: `go test ./spikehog/panel -run TestLoginLockout` · Blocky code: `make test` |
| web | `cd spikehog/panel/web && npm run check` (tsc, eslint, vitest) and `npm run build` |
| shell | `sh -n spikehog/install.sh && shellcheck -s sh spikehog/install.sh` (and `spikehog/build-archive.sh`, `spikehog/update.sh`, `spikehog/macos/*.sh`, `spikehog/integrations/**/*.sh`) · `sh spikehog/install_test.sh && sh spikehog/update_test.sh && sh spikehog/macos/install_test.sh && sh spikehog/integrations/claude-code/skills/spikehog-install/preflight_test.sh` |
| build | `docker build -f spikehog/Dockerfile -t spikehog:dev .` |

Upstream CI (`makefile.yml`) runs build, test, race, docker-build, e2e-test, goreleaser, lint and
generate-check on the whole module; `spikehog-image.yml` runs the test, web and
shell gates (`checks`) and `govulncheck ./spikehog/...` with the Go version pinned in `spikehog/Dockerfile`, and
builds the multi-arch image.

Environment: no `.env`. The panel reads `SPIKEHOG_PANEL_LISTEN` (`:8080`), `SPIKEHOG_BLOCKY_URL`
(`http://127.0.0.1:4000`), `SPIKEHOG_DATA_DIR` (`/app/data`), `SPIKEHOG_CONFIG_DIR` (`/app/config`,
read-only; both default to `/opt/spikehog/…` in macOS builds and Linux builds with `-tags native`, `spikehog/layout`), `SPIKEHOG_DNS_ADDR` (`127.0.0.1:53`, the setup check's DNS probe) and `SPIKEHOG_PANEL_HOSTS`
(extra host names the panel answers to, comma-separated; see `panel/hosts.go`) and `SPIKEHOG_PANEL_TLS_LISTEN`
(`:8443`, or `off`; the panel's HTTPS with its own CA, `panel/tlscert.go`). `spikehog-dns` reads
`SPIKEHOG_CONFIG_DIR` and `SPIKEHOG_DATA_DIR` too; both sides find the rule files in
`$SPIKEHOG_DATA_DIR/rules` (`rulefile.DirIn`). The installer reads `SPIKEHOG_VERSION` (files and image
from one release), `SPIKEHOG_REF`, `SPIKEHOG_IMAGE`, `SPIKEHOG_SRC`, `SPIKEHOG_ALLOW_PUBLIC`, `SPIKEHOG_NATIVE`
(Linux without Docker) and `SPIKEHOG_ARCHIVE`; the macOS one also `SPIKEHOG_PANEL_PORT`. Blocky reads
`spikehog/config/config.yml`.

## Architecture

```
api/ cache/ cmd/ config/ lists/ querylog/ resolver/ server/ …   Blocky — upstream code
spikehog/
  config/              config.yml (Blocky settings), allowlist.txt, denylist.txt
  Dockerfile           multi-arch scratch image
  docker-compose.yml   the service(s), host networking, data volume
  install.sh           one-command installer (POSIX sh): Docker, or native with systemd; on macOS it hands over to macos/install.sh
  update.sh            spikehog-update: installs the release the panel asks for on a native install, as root; rolls back;
                       its `apply` does the installers' reinstalls too
  build-archive.sh     the native release archives (macOS, Linux)
  macos/               native macOS install: install.sh, launchd plists
  linux/               native Linux install: the systemd units, incl. spikehog-update.path (install.sh installs them)
  panel/               web panel: auth, sessions, Blocky client, HTTP API, embedded UI (ui/dist, else ui/fallback)
  panel/web/           the UI's source: Preact + TypeScript, Vite; tokens.css from the Penpot tokens
  cmd/spikehog-panel/  panel binary: serve · healthcheck · reset-password · setup-code · ca-fingerprint · allow-http · verify-release
  cmd/spikehog-dns/    the entrypoint: runs Blocky (the spikehog binary next to it), restarts it on new settings;
                       starts spikehog-dhcp once data/dhcp exists (not on macOS), or itself as `spikehog-dns dhcp`
                       where that binary is missing
  cmd/spikehog-dhcp/   the DHCP server process (dhcpd); serves only while the panel's settings say so
  dhcpd/               DHCP server: pool, handler, socket (IP_PKTINFO, no raw sockets), probe for other servers
  dhcpconf/            files in data/dhcp shared by the panel (config, probe requests) and spikehog-dhcp (leases, status)
  releasekey/          the project's public release key (release-key.pem, empty until there is one) and the check of
                       a release's signature, for spikehog-update
  atomicfile/          durable file write (temp file, fsync, rename) shared by the panel and dhcpconf
  blockyconf/          the panel's settings.yml on top of config.yml: format, paths, marker, crash record,
                       supervisor
  rulefile/            rule files shared by the panel (writes) and rulesresolver (reads)
  rulesresolver/       Blocky resolver for the panel's rules and device profiles, above blocking (server/server.go)
  neigh/               the host's neighbour table (IP → MAC: netlink, or the routing table on macOS)
  oui/                 MAC address → brand, for unnamed devices: oui.txt from the IEEE registry (oui/gen, brands.txt)
  layout/              default config and data directories (/app in the image, /opt/spikehog native), and the platform
  integrations/        for AI assistants: claude-code/skills/spikehog-install (SKILL.md + preflight.sh, POSIX sh)
  docs/                plans/ and audits/ of this fork
.github/workflows/spikehog-image.yml   spikehog's gates (`checks`), image build, native archives, signed
                                       GitHub release; every other workflow is Blocky's
```

**Invariants**

- **Blocky's files stay unedited unless a feature cannot work otherwise.** `git merge upstream/main` must
  stay conflict-free. Details: `.claude/rules/fork.md`.
- **Blocky's HTTP API is reached only through the panel.** It has no auth (anyone could switch blocking
  off), so it listens on localhost; every panel endpoint except `/healthz`, `/api/session`, `/api/setup`,
  `/api/login` and `/api/login/passkey[/begin]` (WebAuthn, `panel/passkeys_handler.go`) requires a session; `/mcp` (for AI assistants) requires an access token instead, and
  does not exist while no token does; `GET /api/sync` (a standby's copy of its primary, `panel/sync.go`) takes
  only a token of scope `sync`, which `/mcp` refuses. The first password needs the one-time setup code
  (`panel/setup-code`), and every route but `/healthz` refuses unknown `Host` names (DNS rebinding).
  Reference: `spikehog/panel/server.go`, `spikehog/panel/mcp.go`, `spikehog/panel/hosts.go`.
- **DNS keeps working when the panel fails.** The panel is a separate process; nothing in the DNS path
  depends on it. The same holds for DHCP: `spikehog-dhcp` is a child of `spikehog-dns`, never of the panel.
- **The DHCP server is off until a probe finds no other DHCP server** (`panel/dhcp.go`); two servers break
  the network.
- **`install.sh` stays POSIX `sh`.** It runs as `curl … | sh` on Alpine, Debian, NAS systems and macOS.
- **The `scratch` image has no shell.** Healthchecks and maintenance are subcommands of the binaries
  (`spikehog healthcheck`, `spikehog-panel reset-password`).

## Workflow settings

| Setting | Value |
|---------|-------|
| Default branch | `main` |
| Remote | `origin` (appstead/spikehog — not created yet) · `upstream` = Blocky, fetch and merge only |
| Protected branches | `main` |
| Branch names | `feat/<short-name>`, `fix/<short-name>` |
| Commit format | Conventional Commits — `type: summary`; types `feat` `fix` `refactor` `perf` `test` `docs` `build` `ci` `chore` |
| AI attribution in commits and PRs | none |
| Issue tracker and key | GitHub `#123` |
| Testing policy | `with-change` — every behaviour change ships with tests |
| Test placement | next to the source (`x_test.go`); standard `testing` in `spikehog/`, Ginkgo in Blocky's packages |
| Coverage checker | none |
| Versioning | SemVer git tags `spikehog-vX.Y.Z` (the image workflow publishes `X.Y.Z`, `X.Y`, `latest`) |
| Reports and plans | `spikehog/docs/audits/` · `spikehog/docs/plans/` |
| Human language | English for code, comments, logs, commits and PRs; UI text in Ukrainian and English, through `spikehog/panel/web/src/i18n` (`uk` holds the keys) |

## Rules

`.claude/rules/*.md`. Claude Code loads each rule by itself; a rule with `paths:` frontmatter loads only
while matching files are in play. Other agents: read the matching rule files before starting a task.

| Rule | Loaded | Covers |
|------|--------|--------|
| `ai-rules.md` | always | Rule priority, Karpathy rules, facts over guesses, scope, safety, honest reporting, language, time, performance basics, testing policy |
| `principles.md` | always | SOLID, KISS, DRY, YAGNI, composition — with per-language idioms |
| `refactoring.md` | always | Never mix refactor and feature; what is not refactoring |
| `git.md` | always | Commits, branches, history safety, attribution |
| `fork.md` | always | Upstream boundary, merging Blocky, licensing, gitignore traps |
| `comments.md` | source files | Why-only comments, length limit, per-language syntax, what never to touch |
| `security.md` | source, Docker, IaC, CI, env files | Trust boundaries, injection, authz, secrets, crypto, SSRF, uploads, least privilege |
| `errors.md` | source files | Never lose an error, context, expected vs unexpected, client-facing shape, timeouts and retries |
| `testing.md` | test files | Test quality bar, determinism, doubles, placement, failing tests |
| `versioning.md` | version manifests | SemVer criteria, where each ecosystem keeps its version |
| `panel.md` | `spikehog/panel/**`, `spikehog/cmd/**` | Panel API shape, auth, Blocky access, data files, UI build |
| `installer.md` | `spikehog/install.sh`, `spikehog/build-archive.sh`, `spikehog/macos/**`, `spikehog/linux/**`, Dockerfile, compose | POSIX sh, idempotence, testing on Linux and macOS, image layout |
| `typescript.md` | `spikehog/panel/web/**/*.{ts,tsx,mts,mjs}` | Strict tsconfig, no `any`, parse at the boundary, API error codes, `never` checks, generics, branded types |

Personal, machine-only preferences (gitignored, optional — priority 2 in `ai-rules.md`):
@AI_PERSONAL_RULES.local.md

## Skills and shorthands

`.claude/skills/<name>/SKILL.md`. A shorthand typed by the user runs its skill.

| Shorthand | Skill | Does |
|-----------|-------|------|
| `sbc` | `switch-branch-commit` | Move uncommitted work onto a new branch and commit it there; no push, no PR |
| `rmc` | `resolve-merge-conflicts` | Resolve merge / rebase / cherry-pick conflicts keeping both sides' intent, then run the gates |
| `dmmb` | `delete-merged-branches` | Find branches already in the default branch (incl. squash / rebase merges); delete after confirmation |
| `ca [path]` | `code-audit` | Read-only audit → tracker-ready cards in the reports directory |
| `wt` | `write-tests` | Write the tests the current branch is missing — plan first, then write and run |
| `kit` | `init-kit` | Fill this `CLAUDE.md` by scanning the repository; open questions listed with recommended answers |
| `tp <task>` · `tpmd <task>` | `task-plan` | Implementation plan for a ticket or description — in the chat, or written to the plans directory |
| `fix <bug>` | `bug-fix` | Reproduce → failing regression test → root cause → minimal fix → verify → report |
| — | `large-refactoring` | Plan and run a multi-step refactor (Strangler Fig, safety checklist) |

Project aliases: `sha` = `ca spikehog/`, `spa` = `ca spikehog/panel/`.
