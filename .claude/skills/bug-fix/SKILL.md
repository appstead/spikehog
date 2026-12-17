---
name: bug-fix
description: >-
  Fix a bug the disciplined way: reproduce it, pin it with a failing regression test, find and prove the
  root cause, make the minimal fix at the root, verify with the test, the original reproduction and the
  gates, and report root cause and side effects. Use when the user says `fix <bug>` with a description,
  an error, a stack trace or an issue link, or asks to "fix this bug", "why does X fail", "debug this".
---

# `fix` — bug fix

Invoking this skill is the request for a regression test, whatever the testing policy says.

## 1. Understand the symptom

- Expected vs actual behaviour, where it happens (environment, version, data, user role), since when.
- Collect the evidence: error message, stack trace, logs with request/correlation ids, the failing input.
- An issue or ticket link → fetch it with the project's tool; otherwise ask for what is missing.

## 2. Reproduce

- Find the smallest reliable reproduction: a unit-level call, a request, a script, a scene.
- Cannot reproduce → do not fix blind. Narrow it down (logs, added diagnostics, different data) or tell
  the user what information is needed.
- A regression with a known good version → `git bisect` with the reproduction as the test.

## 3. Pin it

Write the regression test first, at the lowest level that shows the bug, and watch it **fail for the
reported reason** (`testing.md`). If no automated test is possible, write the manual reproduction steps
down instead, and say why.

## 4. Find the root cause

- Trace the data and control flow from the symptom back to the first place the state goes wrong.
- Form a hypothesis and prove it (a log line, a debugger, a targeted assertion) before changing code.
- Distinguish the root cause from the symptom: a null check where the null shows up is usually a patch,
  not a fix — find why it is null.
- Look for the same pattern elsewhere; list other occurrences, but fix only those in scope.

## 5. Fix

- The minimal change that removes the cause, in the right layer. No refactoring, renaming or style changes
  mixed in (`refactoring.md`).
- If the right fix changes a public contract or needs a data repair or migration, stop and agree it with
  the user first.
- Remove temporary diagnostics before finishing.

## 6. Verify

- The regression test now passes, and fails again if the fix is reverted.
- The original reproduction no longer shows the bug.
- The gates pass (`CLAUDE.md` → Commands).

## 7. Report

**Root cause** (one or two sentences, with `path:line`) → **fix** → **side effects** and behaviour
changes → **test added** → **other occurrences** found → anything left (data to repair, follow-ups). Do
not commit or push unless asked; when asked, the commit type is `fix:`.
