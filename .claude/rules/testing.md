---
paths:
  - "**/*{test,spec,Test,Tests,Spec}*"
  - "**/test/**"
  - "**/tests/**"
  - "**/__tests__/**"
  - "**/testdata/**"
  - "**/fixtures/**"
  - "**/e2e/**"
---

# Tests

When to write tests at all is the project's testing policy (`ai-rules.md` → Testing policy). This file is
about what a good test is.

## Quality bar

- A test pins **why behaviour matters**, not that code runs. Its name states the rule it protects:
  "a submitter cannot approve their own draft", not "returns 403".
- Test through the public contract of the unit, not its private helpers or internal call order.
- One reason to fail per test; arrange → act → assert, visibly separated.
- Assert outcomes precisely — values, error type or code, state change — not just "no exception".
- Assert errors by their contract (type, code, status), not by message wording.

## Edge cases worth a test, when relevant

Empty and missing input (empty collections, `null` / `None` / `nil`), boundaries (0, 1, max, both ends of
a range — inclusive or exclusive), invalid input, pagination edges, time zones and DST, rounding and money
scale, ordering of results, concurrent access, and the error path of every external call.

## Determinism

- Fixed clock (UTC), seeded randomness, no real network or external services, no dependence on test
  order or on other tests' data.
- No sleeps — wait for a condition, with a timeout.
- Each test creates what it needs and cleans up after itself.
- A flaky test is a bug: report it, do not retry it until green.

## Doubles

- Fake the boundaries you own — repository interface, clock, HTTP client wrapper, filesystem port.
- Do not mock the unit under test, and do not mock deep into third-party internals.
- Prefer simple fakes and real value objects over elaborate mock setups.
- Code that cannot be tested without real infrastructure goes to the project's integration-test lane, if
  it has one; otherwise say so instead of faking the database.

## Placement and style

- Placement and naming follow `CLAUDE.md` → Workflow settings → Test placement, and the neighbouring
  tests: same framework, fixtures, helpers and naming.
- Shared test helpers live where the project keeps them — no copy-pasted setup across files.

## Failing tests

- Never delete, skip or loosen a failing test to get green.
- A red test that exposes a real bug in the code under test is a finding: report it; fix the code only if
  that is in scope.
- Coverage is a signal, not a target — no assertion-free tests to raise a number.
