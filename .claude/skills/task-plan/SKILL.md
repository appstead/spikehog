---
name: task-plan
description: >-
  Turn a task — a tracker ticket, an issue link or a pasted description — into an implementation plan
  grounded in the actual code: goal and acceptance criteria, affected areas, ordered small steps with
  files, tests and checks, open questions with recommended answers, risks and rollback. No code is
  changed. Use when the user says `tp <task>` (plan in the chat) or `tpmd <task>` (plan written to the
  plans directory), or asks to "plan this task", "how would you implement…", "break this down".
---

# `tp` / `tpmd` — task plan

**Planning only — no code, config or dependency changes.**

| Shorthand | Output |
|-----------|--------|
| `tp <task>` | the plan in the chat |
| `tpmd <task>` | `<plans dir>/<key-or-slug>.md` — plans dir from `CLAUDE.md` → Workflow settings (default `docs/plans/`) |

## 1. Get the task

- A tracker key or link: fetch it with the tool the project has (an MCP connector, `gh issue view`, the
  tracker's CLI) — description, acceptance criteria, comments, linked tasks.
- Cannot fetch → ask the user to paste it. Never plan from the key alone.

## 2. Understand it

- Restate the goal in one or two sentences, the acceptance criteria as checkable statements, and the
  non-goals.
- Find the code it touches: entry points, the flow end to end, similar existing features to copy,
  contracts that would change (API, schema, events, config), and the tests that cover the area today.
- Check the rules and invariants in `CLAUDE.md` that apply.

## 3. Write the plan

```markdown
# <KEY>: <title>

## Goal
<1–2 sentences>. **Acceptance:** <checkable statements>. **Not in scope:** <…>.

## Current state
<How it works today, with file references — only what the plan relies on.>

## Open questions
1. <Question> — **Recommended:** <answer>, because <reason>. (Blocking | Can default)

## Steps
1. <Small, verifiable step> — files: `<path>`, … — verify: <test / gate / manual check>
2. …

## Contracts and data
<Changed API / schema / events / config; migration and backward-compatibility notes; or "none".>

## Tests
<What will be pinned and where, per the testing policy.>

## Risks and rollback
- <Risk> → <mitigation>. Rollback: <how to undo>.

## Estimate
S | M | L — <one line why>. **Done when:** acceptance met, gates pass, docs/`CLAUDE.md` updated if the
structure changed.
```

Rules for the plan:

- Every step leaves the system working and is checkable on its own; a refactor needed first is its own
  step, before the feature (`refactoring.md`). Too big for one PR → say how to split it.
- Name real files and functions you have read; mark anything inferred as such.
- Each open question carries a recommended answer, so the user can reply "as recommended".
- Prefer the simplest approach that meets the acceptance criteria; list a bigger alternative only if it
  is genuinely worth considering, with the trade-off.

## 4. Hand back

`tp`: the plan in the chat. `tpmd`: the file path plus the goal, step count, estimate and blocking
questions in the chat. Start implementing only when the user says so.
