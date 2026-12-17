---
paths:
  - "**/*.{ts,tsx,js,jsx,mjs,cjs,vue,svelte,astro}"
  - "**/*.{py,rb,php,pl,lua,gd,go,rs,java,kt,kts,scala,cs,fs,c,h,cc,cpp,hpp,swift,dart}"
  - "**/*.{sh,bash,ps1}"
---

# Error handling

## Never lose an error

- No empty `catch`, `except: pass`, `_ = err`, ignored `Result`, or a promise without a handler.
- Handle an error where something useful can be done about it; otherwise propagate it **with context**
  (what was being attempted, with which ids).
- Log each error once, where it is handled — not at every layer it passes through ("log or rethrow, not
  both").
- Never use exceptions for normal control flow.

| Language | Propagate with context |
|----------|------------------------|
| TypeScript / JS | `throw new Error("loading order 42", { cause: err })`; always `await` or return promises |
| Python | `raise OrderLoadError("order 42") from err` |
| Go | `return fmt.Errorf("load order %d: %w", id, err)`; check with `errors.Is` / `errors.As` |
| Rust | `?` with context (`anyhow::Context`, `thiserror` variants); no `unwrap` outside tests and proven invariants |
| Java / Kotlin / C# | chained exceptions (`new X(msg, cause)`); `try`-with-resources / `use` / `using` |
| C++ | exceptions or `std::expected` per project convention; RAII for cleanup |
| GDScript / scripting | check return values (`Error`, `null`); `push_error` with context; `assert` for invariants only |

## Expected vs unexpected

- **Expected** failures are part of the contract — validation, not found, conflict, forbidden, rate
  limited. Model them as typed errors or result values with a stable **code**, and handle them without
  stack traces in logs.
- **Unexpected** failures are bugs or infrastructure faults. Let them reach one top-level handler that
  logs everything (stack, correlation id) and returns a generic message.
- Assertions and panics are for broken invariants only, never for user input.

## What callers and users see

- Clients get a stable shape — a code, a short message, the correlation id; for HTTP APIs one format
  across the service (e.g. RFC 7807 Problem Details) with the right status code.
- Messages for users say what happened and what they can do; never internals (stack, SQL, hostnames,
  versions, file paths).
- Callers branch on error codes or types, never on message text.

## External calls and partial failure

- Every network, database or IPC call has a timeout, and cancellation propagates.
- Retry only transient failures of idempotent operations, with exponential backoff, jitter and a cap;
  writes that may be retried carry an idempotency key.
- Multi-step writes are atomic (a transaction) or compensated; never leave half-done state silently.
- Release resources on every path: `finally`, `defer`, `with`, `using`, RAII, `try`-with-resources.

## Concurrency and background work

- Errors in background jobs, workers, threads and event handlers are caught, logged with context and
  reported (retry, dead-letter queue, alert) — never left to kill the worker silently.
- Await or join everything you start; collect errors from parallel work instead of keeping only the
  first.
