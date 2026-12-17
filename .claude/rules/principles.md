# Engineering principles

Design principles for any language. Apply them when designing modules, reviewing abstractions or making
structural decisions. They are guides, not goals: the simplest design that solves today's task wins
(`ai-rules.md` → Karpathy rules).

## SOLID

**S — Single responsibility.** A module, class or function has one reason to change. If its name needs
"and" or "manager", it does too much. Keep I/O, business rules and presentation apart.

**O — Open/closed.** Add behaviour by adding code — a new implementation, a new variant, a new handler —
not by editing a working one with another `if`.

**L — Liskov substitution.** Every implementation of a contract honours the whole contract: same inputs
accepted, same guarantees given, no surprise exceptions. A partial implementation is a hidden bug.

**I — Interface segregation.** Many narrow contracts beat one wide one. A consumer depends only on what it
uses; a one-method interface is normal.

**D — Dependency inversion.** Business code depends on abstractions it owns; concrete adapters (database,
HTTP, filesystem, clock, random) are injected at the edges. This is what makes code testable and lets an
adapter be replaced without touching callers.

```text
bad:  OrderService creates PostgresOrderStore itself
good: OrderService(store: OrderStore)   — OrderStore is an interface; Postgres is one implementation
```

## KISS

- The simplest solution that fully solves the task is the correct one.
- If a colleague cannot follow it in 30 seconds, simplify it.
- No "flexibility" without a concrete, current need.
- Flat beats nested: early returns over deep `if` pyramids.

## DRY

- Every piece of *knowledge* — a rule, a formula, a constant, a contract — lives in one place.
- DRY is about knowledge, not syntax: two similar-looking blocks that mean different things stay separate.
- Do not abstract on the second occurrence by reflex; wait until the shared concept is clear (often the
  third).

## YAGNI

- Write what is needed now. No parameters, flags, hooks or layers "for the future".
- No wrapper around a library component "in case we swap it" unless the swap is planned.
- Delete dead code; version control remembers it.

## Composition and types

- Prefer composition over inheritance; inheritance deeper than two levels is a design smell.
- Expose the narrowest public surface; keep internals private by the language's means.
- Make illegal states unrepresentable: sum types / tagged unions / enums over flag combinations;
  exhaustive matching so a new variant breaks the build, not production.
- Value objects for domain quantities (money, ids, durations, coordinates) instead of bare primitives
  where mix-ups are costly.
- Pure functions for domain logic; side effects at the edges.

## Idioms by language

The same principles, expressed the way each ecosystem expects:

| Language | Contracts | Injection | Privacy | Closed variants |
|----------|-----------|-----------|---------|-----------------|
| TypeScript | `interface` / `type` | constructor or function params, DI token | `#field`, unexported module members | discriminated unions + `never` check |
| Python | `typing.Protocol`, `abc.ABC` | constructor params | leading `_`, module `__all__` | `Enum`, `match` with `assert_never` |
| Go | small interfaces at the consumer | struct fields / function params ("accept interfaces, return structs") | lower-case identifiers | typed consts + exhaustive `switch` (linter) |
| Rust | traits | generics or `dyn Trait` | `pub` only where needed | `enum` + exhaustive `match` |
| Java / Kotlin / C# | interfaces | constructor injection | `private` / `internal` | sealed classes / records / enums |
| C++ | abstract classes / concepts | constructor params, templates | `private`, anonymous namespaces | `std::variant` + `std::visit` |
| GDScript / Lua / scripting | duck-typed protocols, documented | exported properties, setup calls | leading `_` by convention | enums + `match` with a default that errors |
