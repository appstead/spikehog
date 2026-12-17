---
name: init-kit
description: >-
  Fill CLAUDE.md for this repository by scanning it: languages and frameworks, package managers, run
  commands, the gates CI runs, directory layout, git conventions (default branch, branch and commit
  patterns, tracker keys), test framework and placement, versioning. Verifies the commands, leaves
  `<…>` only where the repository cannot answer, and lists those as questions. Use when the user says
  `kit`, or asks to "set up / initialise / fill CLAUDE.md", "adopt the AI kit", "onboard the agent".
---

# `kit` — fill `CLAUDE.md` from the repository

Every value must come from the repository or from the user — **never invent one**. A value that cannot be
confirmed stays `<…>` and becomes a question in the hand-back.

## 0. Starting point

- `CLAUDE.md` is the kit template (has `<…>` placeholders) → fill it.
- `CLAUDE.md` is already project-specific → do not rewrite it: fill only the missing sections (Gates,
  Workflow settings, Rules, Skills) and show the diff before writing.
- No `CLAUDE.md` → ask whether to copy the kit in first.

## 1. Inventory

- Tracked files: `git ls-files` (or `find`, skipping `node_modules`, `vendor`, `.venv`, `target`, `dist`,
  `build`, generated folders). Count by extension → languages.
- Manifests and lockfiles → ecosystems and package managers: `package.json` + lockfile type, workspaces;
  `pyproject.toml` / `requirements*.txt` / `uv.lock` / `poetry.lock`; `go.mod`; `Cargo.toml`;
  `pom.xml` / `build.gradle*`; `*.csproj` / `*.sln`; `Gemfile`; `composer.json`; `pubspec.yaml`;
  `project.godot`; `CMakeLists.txt`; `Makefile` / `justfile` / `Taskfile.yml`.
- Repository shape: one project, a workspace monorepo, or several independent projects (one manifest per
  directory, no root workspace).
- Runtime and services: `Dockerfile`, `docker-compose*.yml`, `.env.example`, infrastructure folders.
- Existing docs: `README*`, `CONTRIBUTING*`, `docs/`, ADRs — they may already state invariants.

## 2. Commands and gates

- **CI config is the source of truth for the gates and their order**: `.github/workflows/*`,
  `.gitlab-ci.yml`, `Jenkinsfile`, `.circleci/`, `azure-pipelines.yml`, `bitbucket-pipelines.yml`.
- Then local hooks: `.husky/`, `.pre-commit-config.yaml`, `lefthook.yml`.
- Then task runners: `package.json` scripts, Makefile/justfile/Taskfile targets, `pyproject` tool
  sections, `Cargo` aliases.
- No CI → propose gates from the ecosystem's standard tools that are configured in the repository, and
  say they are proposed.
- Find the single-test command (e.g. `npm test -- <path>`, `pytest <path>`, `go test ./pkg -run X`).

## 3. Git conventions

- Default branch and remote: `git remote`, `git symbolic-ref refs/remotes/origin/HEAD`.
- Branch naming: patterns in `git branch -a` (`feat/`, `fix/`, `feature/`, ticket prefixes).
- Commit format: `git log --format=%s -100` — Conventional Commits? ticket keys (`ABC-123`, `#123`)?
- AI attribution currently used (`Co-Authored-By` trailers in `git log --format=%B -50`); ask what the
  team wants rather than copying it.
- Protected branches: from CI triggers and release branches; confirm with the user.

## 4. Tests, versioning, language

- Test framework from config; placement from where existing test files live; integration / e2e lanes.
- Coverage checker, if a script or CI step reports changed code without tests.
- Versioning: the version field in manifests, `git tag --sort=-v:refname | head`, `CHANGELOG.md`, bump
  scripts or hooks.
- Human language of code, comments and commits from the code itself; user-facing text and i18n setup
  (`locales/`, `i18n/`, `*.po`, `messages.*.json`).
- Testing policy is a team decision — ask (`on-request` or `with-change`), suggesting the one the history
  suggests.

## 5. Architecture

- A layout tree two levels deep, one line per directory that matters, with what it holds.
- Invariants only when confirmed by docs, lint rules, code structure or the user — each with its reason and
  a reference file. Propose likely ones as questions instead of writing them as facts.

## 6. Verify

Run each gate once, read-only, and record the outcome. Ask first if a gate needs services, credentials,
network access beyond the package registry, or will clearly take long. A gate that already fails is
recorded as a pre-existing failure, not fixed.

## 7. Write and hand back

- Fill `CLAUDE.md`; delete rows and sections that do not apply and the template comment; keep it under
  ~150 lines. The Rules table lists exactly the files present in `.claude/rules/`.
- Offer — do not do without a yes — `ln -s CLAUDE.md AGENTS.md`, adding `AI_PERSONAL_RULES.local.md` to
  `.gitignore`, and project rules for the stack (framework conventions, generated code, migrations).
- Hand back: what was filled and from where, gate results, and the open questions numbered, each with a
  recommended answer.
