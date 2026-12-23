---
paths:
  - "spikehog/panel/web/**/*.{ts,tsx,mts}"
  - "spikehog/panel/web/**/*.mjs"
---

# TypeScript

The panel's web UI (`spikehog/panel/web/`, Preact + TypeScript, built with Vite). Applies to every file
there, not only hot paths.

## Safety

- **Strict tsconfig** — `strict: true` minimum. Add `noUncheckedIndexedAccess` (index access may return
  `undefined`) and `exactOptionalPropertyTypes` (optional field ≠ explicit `undefined`).
- **No `any`.** `any` silently disables type checking across the entire call chain. Type external data —
  panel API responses, `localStorage`, URL parameters — as `unknown` and narrow it immediately at the
  boundary (one parsing function per endpoint). If you reach for `unknown` deeper inside, type the data at
  the boundary instead.
- **One intended type.** Every parameter, return value, API type and exported constant has an explicit,
  single intended type. No loose unions such as `string | boolean` when the contract can be one type —
  normalize at the boundary (parse, validate, map) so downstream code sees one type.
- **API errors by code.** Panel errors arrive as `{ error, message }`; model `error` as a union of the
  codes the server sends (`wrong_password`, `locked`, `blocky_unavailable`, …) and branch on it, never on
  `message`. The text the user sees lives in the UI's catalogs (`src/i18n`).
- **Exhaustive checks via `never`** — for discriminated unions, `switch` with a `default` branch assigning
  to a `never` variable. The compiler catches forgotten cases when new union variants are added.
- Prefer `interface` for object contracts that may be extended; `type` for unions, mapped types and
  function signatures (component props included).
- Prefer small helpers, early returns, `async/await`, config objects over boolean flag parameters, and
  `Readonly` where practical.

## Generics

- **No generic without real variance** — if always called with the same concrete type, it's premature
  abstraction (YAGNI).
- **Constrain generics** (`T extends X`) — bare `<T>` loses the type safety the generic was written for.
- **Branded types for domain values** — `type ClientIp = string & { __brand: 'ClientIp' }`,
  `type DomainName = string & { __brand: 'DomainName' }`: both are strings, but a domain must never land
  where a device address is expected.
- **Trust inference** — explicit `<T>` at call site is a signal the function signature is poorly designed.
- **3+ type parameters → split** — same as "function doesn't fit one screen", but for types.
