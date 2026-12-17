# AI agent kit — rules, skills and `CLAUDE.md` template

A reusable, language-agnostic set of agent rules and skills. Copy it into any project, fill in the
project facts once in `CLAUDE.md`, and every rule and skill adapts to them.

```
CLAUDE.md                          project facts + Workflow settings (template with <…> placeholders)
AI_PERSONAL_RULES.local.example.md example of personal, gitignored preferences
.claude/
  README.md                        this guide
  rules/
    ai-rules.md        always      priority, Karpathy rules, facts, scope, safety, reporting, language, time, perf, testing policy
    principles.md      always      SOLID / KISS / DRY / YAGNI / composition + per-language idioms
    refactoring.md     always      refactor ≠ feature, what is not refactoring
    git.md             always      commits, branches, history safety, attribution
    comments.md        source      why-only comments, ≤ 3 lines, comment syntax per language, untouchables
    security.md        source+ops  trust boundaries, injection, authz, secrets, crypto, SSRF, least privilege
    errors.md          source      never lose an error, context, expected vs unexpected, timeouts, retries
    testing.md         tests       quality bar, determinism, doubles, failing tests
    versioning.md      manifests   SemVer criteria, where each ecosystem keeps its version
  skills/
    switch-branch-commit/      sbc   uncommitted work → new branch → logical commits
    resolve-merge-conflicts/   rmc   resolve by intent, regenerate lockfiles, run gates, continue
    delete-merged-branches/    dmmb  merged / rebase-merged / squash-merged → confirm → delete
    code-audit/                ca    read-only audit → tracker-ready cards by priority
    write-tests/               wt    branch diff → plan → confirm → tests → run
    large-refactoring/         —     plan, Strangler Fig / branch by abstraction, per-step checklist
    init-kit/                  kit   scan the repository → fill CLAUDE.md, verify gates, list open questions
    task-plan/                 tp    ticket / description → grounded plan with recommended answers (tpmd: to file)
    bug-fix/                   fix   reproduce → failing test → root cause → minimal fix → verify → report
```

## Adopting it in a project

1. Copy `CLAUDE.md`, `AI_PERSONAL_RULES.local.example.md` and `.claude/` into the repository root.
2. Fill `CLAUDE.md` — run the `init-kit` skill (`kit`) to do it from the repository, or by hand: every `<…>` placeholder, then delete rows and sections that do not apply and the
   template comment at the top. The **Gates** table and **Workflow settings** matter most — the skills
   read them.
3. Add project-specific rules as new files in `.claude/rules/` (stack conventions, migrations, generated
   code, domain rules), with `paths:` frontmatter when they only matter for some files, and list each in
   the `CLAUDE.md` → Rules table.
4. Add `AI_PERSONAL_RULES.local.md` to `.gitignore`; each developer may copy the example and adapt it.
5. Optional: `ln -s CLAUDE.md AGENTS.md` for agents that read `AGENTS.md` (Codex, Aider, others).

## Design rules for this kit

- **Facts live in `CLAUDE.md`, behaviour lives in rules, procedures live in skills.** A skill never
  hard-codes a branch name, a directory, a command or a tracker; it reads `CLAUDE.md` → Workflow settings
  and Gates, with a sensible default when a value is absent.
- **`CLAUDE.md` stays short** (aim for < 150 lines): it is loaded into every session. Long material goes
  into a rule, a skill or `docs/`, with a pointer.
- **One rule file per concern**; rules are additive and must not contradict each other. A rule that
  overrides another says so and names its scope.
- **Path-scoped rules** use `paths:` frontmatter so they load only when relevant (`comments.md`,
  `testing.md`, `versioning.md`). Everything always-on must earn its place.
- **Skill descriptions** say what the skill does and *when to use it*, including its shorthand — that text
  is how the agent decides to invoke it.
- **Destructive or outward-facing steps** (deleting branches, pushing, posting) always stop for user
  confirmation inside the skill.

## Using the kit with other agents

| Agent | How |
|-------|-----|
| Claude Code | works as is: `CLAUDE.md`, `.claude/rules/`, `.claude/skills/` |
| Codex, Aider, others reading `AGENTS.md` | symlink `AGENTS.md` → `CLAUDE.md`; they read the rule files the Rules table points to |
| Cursor | symlink or copy rules into `.cursor/rules/` (`.mdc` with `globs` / `alwaysApply` frontmatter mirroring `paths:`) |
| JetBrains AI Assistant | symlink or copy into `.aiassistant/rules/` |

Keep one canonical copy (e.g. `.claude/`) and symlink the others, so the rules never drift.
