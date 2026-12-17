# Git discipline

Branch names, commit format, default branch, remote and attribution policy come from `CLAUDE.md` →
Workflow settings. Procedures with several steps are skills: `switch-branch-commit` (`sbc`),
`resolve-merge-conflicts` (`rmc`), `delete-merged-branches` (`dmmb`).

## GitHub account

This repository lives in the `appstead` organization and is worked on **only** as the personal account
`yurii-bondar` ("Yurii Bondar"). The machine also has a work identity and a work `gh` account; neither may
appear in this repository.

- Commit identity is set in the repository's local config; check it before committing
  (`git var GIT_AUTHOR_IDENT`):
  `Yurii Bondar <45495475+yurii-bondar@users.noreply.github.com>`. The global identity is the work one —
  after a fresh clone set both `user.name` and `user.email` with `git config --local` first.
- Before any `gh` command or push, switch with the user's `gh-p` alias. Aliases are not loaded in
  non-interactive shells, so run what it stands for:
  `gh auth switch --user yurii-bondar && gh auth status`.
- The switch is global for `gh`. When done, tell the user; `gh-w` returns to the work account.
- `git push` goes over SSH (`git@github.com:appstead/spikehog.git`); `ssh -T git@github.com` must greet
  `yurii-bondar`. Never use the work SSH host alias from `~/.ssh/config` here.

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
