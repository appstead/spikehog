# Git discipline

Branch names, commit format, default branch, remote and attribution policy come from `CLAUDE.md` →
Workflow settings. Procedures with several steps are skills: `switch-branch-commit` (`sbc`),
`resolve-merge-conflicts` (`rmc`), `delete-merged-branches` (`dmmb`).

## Commits

- One commit = one logical change. Never mix a refactor and a feature, or unrelated fixes, even small ones.
- Message: the project's commit format (Conventional Commits by default: `type: summary`, imperative,
  ≤ 72 characters; a body explains *why* when the diff does not).
- Reference the ticket the way the project's tracker expects, when there is one.
- Before committing, re-read exactly what goes in: `git diff --staged`. Stage files deliberately — no
  blind `git add -A` that sweeps in secrets, build output or unrelated edits.
- Never `--no-verify` without an explicit reason from the user. Hooks exist for a reason; if one fails,
  fix the cause.
- Attribution follows Workflow settings. With "none": no AI co-author or session trailers, and no mention
  of an AI assistant in commit messages, PR text or branch names.

## Branches and history

- Branch names reflect the task, not the person.
- Commit, push and open PRs only when the user asks.
- Never force-push or rewrite history on protected or shared branches. On your own branch, prefer
  `--force-with-lease` over `--force`.
- Never commit directly to a protected branch unless that is the project's stated workflow.
- Pull with rebase or merge as the project does — do not switch strategies on a shared branch.
- Large binaries go through the project's mechanism (Git LFS or similar), never straight into history.
