---
paths:
  - "**/package.json"
  - "**/pyproject.toml"
  - "**/setup.cfg"
  - "**/Cargo.toml"
  - "**/go.mod"
  - "**/pom.xml"
  - "**/build.gradle*"
  - "**/*.csproj"
  - "**/Directory.Build.props"
  - "**/*.gemspec"
  - "**/composer.json"
  - "**/pubspec.yaml"
  - "**/project.godot"
  - "**/VERSION"
  - "**/CHANGELOG.md"
---

# Versioning

The project's policy — SemVer bumped by hand, a patch bump by a hook, or no versioning — is in
`CLAUDE.md` → Workflow settings. In a repository with several independently released projects, each has
its own version: a change to one does not bump another.

## SemVer (`MAJOR.MINOR.PATCH`)

- **patch** — bug fix, internal refactor, dependency bump, performance work: nothing a consumer has to
  notice.
- **minor** — new backward-compatible capability: a new endpoint, an optional field, a new command or
  export, a new page.
- **major** — a breaking change: something removed or renamed, a changed response or file format, a
  stricter requirement — anything that forces consumers to change.

"Consumers" means whatever depends on the project's public surface: API clients, importers of a library,
users of a CLI, save files or data formats of an app or game.

Pre-1.0 (`0.y.z`) SemVer allows breaking changes in a minor bump; still bump by the criteria above, and
reserve `1.0.0` for the first stable public contract.

## Where the version lives

| Ecosystem | Source of truth |
|-----------|-----------------|
| Node.js | `package.json` → `version` |
| Python | `pyproject.toml` → `[project] version` (or the dynamic source it names) |
| Rust | `Cargo.toml` → `[package] version` |
| Go | git tags `vX.Y.Z`; a major ≥ 2 also changes the module path (`/v2`) |
| Java / Kotlin | `pom.xml` `<version>` or `build.gradle` `version` |
| .NET | `<Version>` in the `.csproj` or `Directory.Build.props` |
| Ruby / PHP / Dart | `*.gemspec` · `composer.json` (or tags) · `pubspec.yaml` |
| Godot | `project.godot` → `config/version` |

## Rules

- The bump goes in the same commit as the change that warrants it.
- If a hook bumps the patch automatically, a minor or major bump is made by hand in that commit; the hook
  must leave an already-staged version change alone.
- Keep `CHANGELOG.md` in step when the project has one: the entry describes the consumer-visible change.
- Never edit a lockfile's version fields by hand — regenerate it with the package manager.
