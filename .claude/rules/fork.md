# Working in a Blocky fork

spikehog is a fork of [Blocky](https://github.com/0xERR0R/blocky). The `upstream` remote is Blocky; its
fixes arrive with `git fetch upstream && git merge upstream/main`. Every edit to a Blocky file is a future
merge conflict, so the boundary below is strict.

## The boundary

- spikehog's own files: `spikehog/**`, `.claude/**`, `CLAUDE.md`, `AGENTS.md`, `README.md`, `NOTICE`,
  `AI_PERSONAL_RULES.local.example.md`, `.github/workflows/spikehog-image.yml`, and the marked spikehog
  section at the end of the root `.gitignore`. Change these freely.
- Everything else is Blocky's (`README.blocky.md` is Blocky's README, renamed). Do not edit it to add a
  spikehog feature when the feature can live in `spikehog/`: a separate binary, a new package, config,
  a wrapper.
- When a Blocky file must change (wiring a new resolver into `createQueryResolver` in `server/server.go`,
  a bug that blocks spikehog): keep the edit as small as one call or one line, put the logic in a new
  file under `spikehog/`, and say in the reply that a Blocky file changed and why.
- Blocky files spikehog edits today: `server/server.go` (one chain entry for `spikehog/rulesresolver`,
  plus its import and the §4b notice); `go.mod` / `go.sum` (dependencies only: spikehog's own, such as
  the MCP go-sdk and go-webauthn, and indirect ones it promotes to direct). Keep this list current; check it with
  `git diff --stat upstream/main...HEAD -- . ':!spikehog' ':!.claude'`.
- That diff also shows Dependabot's version bumps in Blocky's workflows (and `actions.lock`), the renamed
  `README.blocky.md`, and the files listed as spikehog's own above; none of them is a spikehog feature edit.
- A fix to a bug in Blocky's own behaviour goes upstream as a PR too; say so to the user.
- The Go module path stays `github.com/0xERR0R/blocky`; spikehog packages import as
  `github.com/0xERR0R/blocky/spikehog/...`.
- Blocky's workflows (`.github/workflows/*` other than `spikehog-image.yml`) are not edited; ones that
  must not run in the fork are disabled in the GitHub Actions UI, as the README says.

## Upstream code as a reference

- Prefer Blocky's own API (`/api/...`), config keys and packages over re-implementing them; check the
  version in this repository (`docs/api/openapi.yaml`, `config/*.go`), not memory.
- Blocky's tests use Ginkgo/Gomega; spikehog's use the standard `testing` package. Do not convert either.

## Gitignore traps

Blocky's root `.gitignore` ignores `config.yml`, `dist/`, `bin/` and `package-lock.json` anywhere. spikehog
re-includes its own files in `spikehog/.gitignore`. A new spikehog file matching one of those patterns
needs a `!` line there — check with `git check-ignore -v <path>` before committing.

## Licensing

Apache-2.0. Keep `LICENSE` and `NOTICE`. A Blocky file that spikehog modifies gets a short note that it
was modified (Apache-2.0 §4b). New spikehog files need no header.
