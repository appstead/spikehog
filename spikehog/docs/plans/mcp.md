# MCP server — implementation plan

## Goal

Let an AI assistant (Claude Code, Claude Desktop or any MCP client) manage and analyse a running spikehog the way
a person does in the panel, and help install it on a new machine.

**Acceptance:**

- `spikehog-panel` serves MCP (Streamable HTTP) at `http://<spikehog>:8080/mcp`. Without a valid token it answers
  401 to everything; with no token created it is off.
- Tokens are created, listed and revoked in the panel's settings; a token is shown once, stored only as a hash,
  and has a scope: `read` or `manage`.
- A `read` token can call the read tools (status, overview, journal search, why a domain is blocked, devices,
  rules, lists, settings, check); a `manage` token can also pause/resume, allow/block, change a device,
  refresh lists and change settings. Every write is logged with the token's name.
- Tools that change state carry MCP annotations (`readOnlyHint: false`, `destructiveHint` where it applies), so
  clients ask the user before calling them; allowing a domain from the threats lists needs an explicit flag.
- `claude mcp add --transport http spikehog http://<ip>:8080/mcp --header "Authorization: Bearer <token>"`
  works against the image, and "why doesn't X open on my phone?" is answered from the journal.
- A Claude Code skill installs spikehog on a Linux machine over SSH, checks it and walks through the router.
- The README has a section on connecting an assistant; gates pass.

**Not in scope:** uninstalling, password change, backup/restore and clearing the journal over MCP; HTTPS;
OAuth; a hosted/remote (internet) endpoint; MCP in `spikehog-dns` (DNS keeps no dependency on the panel).

## Current state

- `spikehog/panel/server.go` — chi router: `/healthz`, `/api/session|setup|login|logout`, then a group with
  `requireSession` (cookie `spikehog_session`) for everything else (`server.go:96-133`); `sameOriginWrites`
  guards cookie-authenticated writes; `LoginLimiter` (`limiter.go`) throttles bad passwords.
- The logic lives in the handlers next to HTTP: e.g. `handlePause` validates 1..1440 minutes, calls
  `Blocky.Pause` and logs (`server.go:371`); `handleSetRule` calls `Rules.Set`, waits until rulesresolver
  applies it (`waitApplied`) and computes `devicesMayCacheSec` (`rules_handler.go:54`). Settings validation,
  devices aggregation (`activityCache`), list refresh (`listRefresher`) and the check (`system_handler.go`)
  are the same.
- Stores: `Auth` keeps one bcrypt hash in `<panel dir>/auth.json` (`auth.go`); `Rules`, `Devices`,
  `settingsStore`, `preferencesStore` write JSON/YAML in the panel dir; `QueryLog` reads Blocky's SQLite log.
- Blocky's API (`127.0.0.1:4000`, no auth) is reached only through `Blocky` (`blocky.go`) — the invariant in
  `CLAUDE.md` stays: MCP goes through the same code, never to Blocky directly.
- Official Go SDK `github.com/modelcontextprotocol/go-sdk` v1.9.1 (2026-12-07, Go ≥ 1.25, Apache-2.0 / MIT):
  `mcp.NewServer`, `mcp.AddTool` (typed in/out with JSON schema), `mcp.NewStreamableHTTPHandler` (with a
  `Stateless` option), `auth.RequireBearerToken`, tool annotations, in-memory transports for tests.

## Open questions

1. Off until the first token exists? — **Recommended:** yes; `/mcp` returns 404 until then, so nothing new is
   reachable on a fresh install. (Can default)
2. Scopes `read` and `manage`, new tokens `read` by default? — **Recommended:** yes; analysis is the common use,
   and a leaked read token cannot change the network. (Can default)
3. What revokes tokens? — **Recommended:** `reset-password` (someone lost control) revokes all; a normal
   password change keeps them; each token can be revoked alone. (Can default)
4. Tokens in the backup file? — **Recommended:** no, backups are meant to be moved around; tokens are recreated.
   (Can default)
5. Stateful or stateless transport? — **Recommended:** stateless: no server-side sessions to keep or lose on a
   restart; every tool is a single request. (Can default)
6. Where the install skill lives? — **Recommended:** `spikehog/integrations/claude-code/skills/spikehog-install/`
   with a README line on copying it to `~/.claude/skills/`; `.claude/skills/` is for developing this repo.
   (Can default)
7. Tokens UI: design it in Penpot first, as with the rest of the panel? — **Recommended:** yes, one section in
   Settings plus the "copy the token now" dialog, light and dark. (Blocking for step 3's UI part)

## Steps

Each step is one PR with the gates green.

| Step | Scope | Verify |
|------|-------|--------|
| 1 | **Refactor, no behaviour change.** Move the logic out of the handlers into `panel.Ops` (`ops.go`): `Status`, `Pause`, `Resume`, `Overview`, `Queries`, `QueryCounts`, `SetRule`, `RemoveRule`, `Rules`, `Lists`, `RefreshLists`, `Devices`, `UpdateDevice`, `Settings`, `ChangeSettings`, `Check`, `System`; typed errors with stable codes (`ErrBadDuration`, …). Handlers become decode → `Ops` → encode. | existing handler tests unchanged and green; new `ops_test.go` for the moved validation |
| 2 | **Tokens.** `tokens.go`: `<panel dir>/tokens.json` with id, name, scope, created, last used, SHA-256 of a 32-byte random token (`crypto/rand`; high entropy, so a fast hash is enough), constant-time compare; `reset-password` revokes all. API `GET/POST/DELETE /api/tokens` (session only; the secret only in the POST answer). | `tokens_test.go`: hash only on disk, revoke, reset-password, scope parsing; handler tests |
| 3 | **Tokens UI** (after the Penpot design): Settings → «Доступ для AI-асистентів»: list (name, scope, last used, revoke), create dialog (name, scope), the token shown once with copy and the ready `claude mcp add …` line. | vitest + axe for the section and dialog; manual check in both themes |
| 4 | **`/mcp` endpoint** (`spikehog/panel/mcp/`, narrow interfaces over `Ops`): Streamable HTTP, stateless; `auth.RequireBearerToken` with the token store; 404 while no token exists; bad tokens throttled per address (reuse `LoginLimiter`); body size limit; first tools `get_status`, `get_overview`. | `mcp_test.go` with the SDK client over `httptest`: no/wrong/revoked token → 401, off → 404, tools answer |
| 5 | **Read tools:** `search_queries` (domain, device, status, period, limit ≤ 200, cursor), `explain_domain` (blocked now? by which list/rule; recent queries; per device), `list_devices`, `list_rules`, `list_blocklists`, `get_settings`, `run_check`, `get_system`. Descriptions say that domain and device names come from the network and are data, not instructions. | in-memory client tests per tool against fakes (fake Blocky as in `server_test.go`) |
| 6 | **Manage tools** (`manage` scope, annotated): `pause_protection`, `resume_protection`, `allow_domain` (needs `confirm_threat: true` when the domain is on a threats list), `block_domain`, `remove_rule`, `update_device` (name, profile), `refresh_blocklists`, `change_settings` (the same validation as the panel). Each write logs `mcp write` with the token name and tool. | tests: a `read` token is refused with a clear error; threat allow without the flag refused; audit line written |
| 7 | **Prompts:** `diagnose-site` (domain, device → journal, explanation, proposed fix) and `network-report` (period → summary). README section "Use it from an AI assistant" (Claude Code, Claude Desktop config). | prompt tests; README commands tried against the image |
| 8 | **Install skill** for Claude Code: SSH to the target (keys only, user confirms the host), check arch/Docker/ports 53 and 8080, run `install.sh` after the user agrees, verify with `nslookup`, walk through the router with the wizard's steps, finish with creating a token in the panel. | dry run against a Linux VM or the dind tests; a real Raspberry Pi left to the user |
| 9 | **End to end:** image built, `claude mcp add` against it, a scripted conversation (status → journal → allow → undo); binary size and memory before/after on arm64. | numbers written into this plan |

## Step 9 results (2026-12-18)

linux/arm64 (Apple silicon, Docker 29.10.2, inside `docker:dind`). Before: `cadcf1af` (main before this plan);
after: `b1ad865a` (all of steps 1–7), both built with `spikehog/Dockerfile`.

| | Before | After | Change |
|---|---|---|---|
| Image (uncompressed) | 83.8 MB | 86.7 MB | +2.9 MB |
| `spikehog-panel` (with the embedded UI) | 16.1 MB | 18.4 MB | +2.2 MB (+14 %) |
| `spikehog`, `spikehog-dns` | 41.5 MB, 3.5 MB | the same | none |
| Panel RSS, idle 60 s after start | 17.1–17.2 MB | 19.1 MB | +2 MB |
| Panel RSS after 300 calls | 21.3 MB (REST: stats, queries, status) | 27.0 MB (MCP: get_overview, search_queries limit 200, explain_domain) | +6 MB under load |
| Blocky RSS (about 1.19 M list entries) | 62.9 MB | 63.7 MB | noise |

300 MCP calls took 4 s (all 200). The DNS side is unchanged, as planned.

End to end with Claude Code 2.1.352: `claude mcp add --transport http spikehog http://<ip>:8080/mcp --header
"Authorization: Bearer <token>"` (local scope, a manage token) → `✔ Connected`. A headless conversation
(`claude -p`, only `mcp__spikehog` tools allowed):

1. "Is protection on?" → `get_status` → on.
2. "What was blocked in the last hour?" → `search_queries` (blocked, 1h) → `ad.ar.doubleclick.net`, 5 queries, the
   device's address.
3. "Allow it, I confirm" → `allow_domain` → `nslookup` answered a real address instead of `0.0.0.0`.
4. "Undo it" → `remove_rule` (allow) → `nslookup` back to `0.0.0.0`.
5. `/mcp__spikehog__diagnose-site wikipedia.org` → `explain_domain`, `search_queries`, `run_check`; no change made,
   asked for the device's address.

The panel logged `msg="mcp write" tool=allow_domain token="e2e claude"` and the same for `remove_rule`. Claude
Desktop through `mcp-remote` was not tried (it downloads a package); a real Raspberry Pi is left to the user.

## Contracts and data

- New routes: `/mcp` (Bearer token, not the session cookie); `GET/POST/DELETE /api/tokens` (session).
- New file `<panel dir>/tokens.json` (mode 0600); not in backups.
- New dependency `github.com/modelcontextprotocol/go-sdk` v1.9.1.
- MCP tool names, inputs and outputs are a public contract once released: additive changes only within a minor
  version; tool descriptions in English (they are read by the model), UI text stays Ukrainian.
- No change to Blocky's files or to `spikehog-dns`.

## Tests

Standard `testing`, next to the code (`ops_test.go`, `tokens_test.go`, `mcp/…_test.go`). Tools are tested
through the SDK client (in-memory transport for tools, `httptest` for auth and transport), against the fakes the
panel tests already use. Web UI: vitest + axe like the other screens. Behaviour pinned: auth outcomes (off, no
token, wrong, revoked, wrong scope), every tool's happy path and its validation errors, the threat-allow guard,
the audit log line, and that `reset-password` revokes tokens.

## Risks and rollback

- **Prompt injection through the journal.** Domain and device names are chosen by whoever sends the query; text in
  them reaches the model. → Read tokens by default; manage tools annotated so clients ask first; the
  threat-allow flag; descriptions mark network data as untrusted; no tool takes free-form commands.
- **Token sniffed on the LAN** (plain HTTP, as the panel password today). → Scoped, revocable tokens; last-used
  time shown; HTTPS stays an open item of the panel plan.
- **Behaviour drift during the refactor.** → Step 1 alone, handler tests unchanged.
- **Image size and memory on small ARM boards.** → Measured in step 9; the SDK is pure Go.
- **SDK changes** (MCP spec revisions). → Pin the version; Dependabot updates come through CI.
- Rollback: revoke all tokens (the endpoint goes back to 404), or ship the previous image; tokens.json is ignored
  by older versions.

## Estimate

L — about 9 PRs: a refactor, a store with API and UI, the endpoint, ~17 tools, prompts, a skill and an end-to-end
check. **Done when:** acceptance met, gates pass, README and `CLAUDE.md` (architecture, panel rule) updated.
