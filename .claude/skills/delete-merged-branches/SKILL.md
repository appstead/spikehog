---
name: delete-merged-branches
description: >-
  Find every branch whose work is already in the default branch — merged normally, rebase-merged or
  squash-merged — list it, and after the user confirms delete it locally and on the remote. Use when the
  user says `dmmb`, or asks to "delete merged branches", "clean up branches", "prune old branches".
---

# `dmmb` — delete merged branches

Deleting branches is destructive and the remote part affects everyone: **nothing is deleted before the
user confirms the list.**

## 1. Settings

From `CLAUDE.md` → Workflow settings: default branch `D`, remote `R`, protected branches. If absent:
`R` = `origin`; `D` = `git symbolic-ref --short refs/remotes/R/HEAD` without the `R/` prefix, falling back
to `main`, then `master`; protected = `D`, `main`, `master`, `develop`, `release/*`.

## 2. Collect candidates

`git fetch R --prune`, then for each local branch and each `R/*` branch:

| Detected as | Test |
|-------------|------|
| merged | listed by `git branch --merged D` (local) or `git branch -r --merged R/D` (remote) |
| rebase-merged | `git cherry D <branch>` prints no `+` line — every commit is already in `D` by patch id |
| squash-merged | every file the branch changed since the merge base is identical in `D`: `git diff --quiet D <branch> -- $(git diff --name-only $(git merge-base D <branch>) <branch>)` |

A squash-merged branch whose files were changed again in `D` afterwards fails the last test and is kept —
a safe false negative.

## 3. Exclude

- `D`, protected branches, the current branch.
- Branches checked out in any worktree (`git worktree list`).
- Any branch with a commit or file content not yet in `D` by the tests above.
- Remote branches that only differ in name from a kept local branch.

## 4. Confirm

Show one table: branch, local / remote, how it was detected, last commit date and author. Ask for
confirmation; ask separately for the remote deletions. Apply exactly what was confirmed.

## 5. Delete

- Local: `git branch -d <branch>` — Git refuses an unmerged one. Use `-D` only for branches verified as
  rebase- or squash-merged in step 2.
- Remote: `git push R --delete <branch>`.
- Report what was deleted, what was kept, and why.
