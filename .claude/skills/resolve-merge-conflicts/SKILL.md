---
name: resolve-merge-conflicts
description: >-
  Resolve every conflict left in the working tree by a merge, rebase or cherry-pick, keeping the intent of
  both sides, then run the gates and continue the operation. Use when the user says `rmc`, or asks to
  "resolve conflicts", "fix the merge", "finish the rebase".
---

# `rmc` — resolve merge conflicts

1. **Find the state.** The operation in progress (merge, rebase or cherry-pick — `git status`) and the
   conflicted files (`git diff --name-only --diff-filter=U`).
2. **Understand both sides.** For each conflict, read the surrounding code and what each side changed and
   why (`git log --merge -p -- <file>`, or the commit being applied during a rebase).
3. **Resolve by intent.** Keep what both sides meant to achieve. Take one side wholesale
   (`--ours` / `--theirs`) only when the two changes are genuinely the same change. Remember that in a
   rebase, "ours" is the branch being rebased onto.
4. **Special files:**
   - Lockfiles: take one side, then regenerate with the package manager — never hand-merge them.
   - Generated files: regenerate from their source rather than editing.
   - Binary files, and delete-vs-modify or rename conflicts: ask unless the right answer is unambiguous.
5. **Clean up.** No conflict markers left: `git grep -nE '^(<<<<<<<|=======|>>>>>>>)( |$)' -- <files>`.
6. **Verify.** Run the gates (`CLAUDE.md` → Commands) for every project the conflicted files belong to.
   If a gate fails because of the resolution, fix it; if it was already failing before, say so.
7. **Continue** the operation: `git merge --continue`, `git rebase --continue` or
   `git cherry-pick --continue`. In a rebase, repeat for each stopped commit.

Report any conflict whose correct resolution is not obvious instead of guessing, and summarise how each
non-trivial conflict was resolved.
