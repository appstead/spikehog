---
paths:
  - "**/*.{ts,tsx,js,jsx,mjs,cjs,vue,svelte,astro}"
  - "**/*.{py,pyi,rb,php,pl,lua,gd,r,jl}"
  - "**/*.{go,rs,c,h,cc,cpp,cxx,hpp,hh,m,mm,swift,zig}"
  - "**/*.{java,kt,kts,scala,groovy,cs,fs,dart}"
  - "**/*.{sh,bash,zsh,ps1,sql,graphql,proto}"
  - "**/*.{css,scss,less,html}"
---

# Code comments

A comment explains **why** — a non-obvious constraint, invariant, ordering or race, security reason,
unit, bound, or external contract. It never restates what the code already says.

## Length and format

- **At most 3 lines of text.** If it does not fit, it carries too much: cut it, or move the explanation
  to `docs/` and leave a one-line pointer.
- 1 line → the language's line comment. 2–3 lines → its block or doc form, when it has one.
- Lines are counted inside the delimiters; keep each under ~120 characters.

| Family | Line | Block / doc |
|--------|------|-------------|
| C-like: TS/JS, Go, Rust, Java, Kotlin, C#, C/C++, Swift, Dart | `//` | `/* … */`; doc: `/** … */` (JSDoc, Javadoc, KDoc), `///` (Rust, C#), `//` above the declaration (Go doc) |
| Python | `#` | docstring `"""…"""` for modules, classes, functions |
| Ruby, Shell, Perl, R, PowerShell, YAML, TOML | `#` | consecutive `#` lines (`<# … #>` in PowerShell) |
| GDScript | `#` | `##` doc comments above the declaration |
| SQL, Lua, Haskell | `--` | `/* … */` (SQL), `--[[ … ]]` (Lua) |
| HTML, XML, Vue/Svelte templates | — | `<!-- … -->` |
| CSS family | — | `/* … */` (`//` too in SCSS/Less) |

## What to write

- The reason, then stop. One fact per comment.
- Units, scale, currency, inclusive/exclusive range ends, time zone.
- Why an order matters, what races, what would break if the line were removed.
- External contracts: a wire format, another service's behaviour, a database or hardware constraint.
- Doc comments on exported API when the contract is not obvious from the signature; keep parameter and
  return tags only when they add something the types do not.

## What not to write

- What the code or the name already says.
- History and narration — "previously", "after the refactor", incident stories, plan steps. That belongs
  in the commit message or PR.
- Usage walkthroughs and ticket stories; a ticket id is fine only when it identifies the reason for a rule.
- Commented-out code — delete it.
- Section banners (`// ------ Foo ------`) and decorative separators.

## Never touch

- Tool directives and pragmas: linter suppressions (`eslint-disable`, `# noqa`, `//nolint`,
  `#[allow(…)]`, `@SuppressWarnings`, `# pylint: disable`), type-checker escapes (`@ts-…`,
  `# type: ignore`), coverage (`istanbul` / `c8 ignore`, `# pragma: no cover`), formatter guards
  (`prettier-ignore`, `fmt: off`), build constraints (`//go:build`, `#!`, `/// <reference`), license headers.
- Generated files (anything marked generated, or listed as generated in `CLAUDE.md`).
- `TODO` / `FIXME` keep their text and owner/ticket — shorten only if over 3 lines.

## Language

The project language from `CLAUDE.md` → Workflow settings (English by default).
