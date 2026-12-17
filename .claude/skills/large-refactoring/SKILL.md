---
name: large-refactoring
description: >-
  Plan and execute a large, multi-step refactor — replacing a module, migrating away from legacy code or a
  framework, changing an architectural layer, or any change too big for one commit or PR. Covers the
  Strangler Fig and branch-by-abstraction patterns and a step-by-step safety checklist (behaviour pinned
  first, small commits, gates after every step, a rollback path). Use when such a refactor is requested or
  being planned.
---

# Large refactoring

A small refactor needs only `.claude/rules/refactoring.md`. This skill is for changes that do not fit one
commit or PR.

## 1. Plan before touching code

Write the plan to the plans directory from `CLAUDE.md` → Workflow settings (default `docs/plans/`) and
agree it with the user:

- **Goal and non-goals** — what will be true at the end, and what deliberately stays as it is.
- **Seams** — where old and new can coexist: an interface, a module boundary, a route, a feature flag.
- **Steps** — each one shippable on its own, leaving the system working and the gates green.
- **Safety net** — which tests pin today's behaviour, and which characterization tests are missing.
- **Rollback** — how to undo each step (revert the commit, flip the flag, route back).
- **Done criteria** — including deleting the old path.

## 2. Patterns

**Strangler Fig** — never rewrite everything at once:

1. Build the new code next to the old.
2. Move callers to the new code step by step.
3. Delete the old code only when nothing uses it and the new code is verified.

**Branch by abstraction** — put an interface in front of the old implementation, switch callers to the
interface, add the new implementation behind it, switch over (behind a flag if risky), remove the old one.

**Parallel run** — for risky logic (calculations, data transforms), run old and new side by side and
compare outputs before switching.

## 3. Safety checklist, every step

- [ ] Behaviour pinned by tests before the step; characterization tests added where coverage is missing.
- [ ] One commit = one structural change; no behaviour change mixed in — a behaviour change is a bug.
- [ ] The gates (`CLAUDE.md` → Commands) pass after the step; never stack a step on a red one.
- [ ] Public contracts unchanged, or the change is called out and versioned (`versioning.md`).
- [ ] Data migrations reversible or backed up, and run separately from code switches.
- [ ] The plan is updated: what is done, what is next, anything learned.

## 4. Finish

The refactor is done when the old path is deleted, the flags are removed, the docs and `CLAUDE.md`
invariants describe the new structure, and the gates pass.
