# Refactoring

The Karpathy "surgical changes" rule (`ai-rules.md`) says *how much* to change; this says *how* to
refactor safely. A refactor too big for one commit or PR follows the `large-refactoring` skill.

**Never mix a refactor and a feature in one commit or PR.** Mixing hides bugs and blocks review.

- If a feature needs debt cleared first: refactoring commit (or PR) first, then the feature.
- Boy Scout rule — leave code better than you found it, but only inside the task's scope.
- Refactor for a concrete reason (the task needs it, or it blocks the next change), never "while at it".
- Behaviour is pinned before the refactor: existing tests, or characterization tests when there are none
  and the code is risky.
- Run the gates after each step; a red step is fixed before the next one starts.

## What is not refactoring

- A behaviour change — even a fix. That is a fix, in its own commit.
- New functionality presented as cleanup.
- A rename that does not improve readability.
- Reformatting a file you are not otherwise changing.
