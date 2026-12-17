---
name: switch-branch-commit
description: >-
  Move the current uncommitted work onto a new branch named after the task and commit it there, split
  into logical commits. Use when the user says `sbc`, or asks to "branch and commit", "put this on a new
  branch", "commit on a separate branch".
---

# `sbc` — switch branch + commit

1. **Read the work.** `git status` and `git diff` (staged and unstaged, plus untracked files). Name the
   task it implements. Leave out anything that looks like secrets, local config or build output — and say
   so.
2. **Create the branch** off the *current* branch, keeping the working tree: `git switch -c <name>`.
   Name per `CLAUDE.md` → Workflow settings (default `feat/<short-name>` for new behaviour,
   `fix/<short-name>` for a fix); it reflects the task, not the person. If that name exists, ask.
3. **Commit** following `.claude/rules/git.md`: one logical change per commit (unrelated edits become
   separate commits), the project's message format, `git diff --staged` re-read before each commit, no
   AI attribution unless the settings allow it, no `--no-verify`. If a hook fails, fix the cause and
   commit again.
4. **Stop there.** No push and no PR unless asked. Report the branch name and the commits created.
