---
paths:
  - "**/*.{ts,tsx,js,jsx,mjs,cjs,vue,svelte,astro}"
  - "**/*.{py,rb,php,pl,lua,go,rs,java,kt,kts,scala,cs,fs,c,h,cc,cpp,hpp,swift,dart}"
  - "**/*.{sh,bash,ps1,sql,graphql,proto}"
  - "**/{Dockerfile,*.dockerfile,docker-compose*.yml,compose*.yml}"
  - "**/*.{tf,tfvars}"
  - "**/{.env*,*.env}"
  - "**/.github/workflows/*"
---

# Security

Secure by default. When a requirement and a security control conflict, ask — never weaken the control to
make something work (`ai-rules.md` → Safety).

## Trust boundaries and input

- Treat everything crossing a boundary as untrusted: request data, headers, files, messages, env-supplied
  URLs, data from other services, LLM output.
- Validate at the boundary against an allowlist schema (type, length, range, format); parse into typed
  values once, then work with those.
- Encode output for its context: HTML, SQL, shell, URLs, logs, CSV/Excel (formula injection).

## Injection

- SQL / NoSQL: parameterized queries or the ORM's bound parameters; never build queries by string
  concatenation, including `ORDER BY` columns — map them through an allowlist.
- Shell: no shell string built from input; call the program with an argument array.
- Paths: resolve and check that the result stays inside the allowed root (no `../` traversal); never
  use user input as a file name directly.
- Templates, regex, XML: no user-controlled templates; bounded regexes (ReDoS); XML parsers with external
  entities disabled.
- Deserialization: never unsafe deserializers on untrusted data (`pickle`, `yaml.load`, Java native
  serialization, `BinaryFormatter`); use data-only formats with schema validation.

## Authentication and authorization

- Every entry point (route, RPC, queue consumer, admin action, file download) checks authorization on the
  server side. Deny by default.
- Check object-level access (this user may act on *this* record), not only the role — prevents IDOR.
- Sessions and tokens: short-lived, revocable, compared in constant time; cookies `HttpOnly`, `Secure`,
  `SameSite`; CSRF protection for cookie-authenticated state changes.
- Passwords: a slow adaptive hash (Argon2id, scrypt, bcrypt) — never a plain or fast hash.

## Secrets

- Secrets come from the environment or a secret manager — never source code, config committed to the
  repository, URLs, logs, error messages or test fixtures.
- `.env` files stay out of version control; `.env.example` holds names and dummy values only.
- A secret that reached the repository or a log is compromised: say so, it must be rotated — removing it
  from history is not enough.

## Cryptography and randomness

- Vetted libraries and current algorithms only; never home-made crypto.
- Security tokens, ids and nonces from a CSPRNG (`crypto.randomBytes`, `secrets`, `crypto/rand`), never
  `Math.random` / `random`.
- TLS verification stays on; no `verify=False`, `rejectUnauthorized: false` or `InsecureSkipVerify`
  outside an explicit local-only test.

## Outbound requests and files

- Server-side requests to user-supplied URLs (SSRF): allowlist hosts and schemes, block internal and
  metadata addresses, no blind redirects.
- Uploads: size and type limits checked server-side, stored outside the web root under generated names,
  scanned or re-encoded when they are served back.

## Exposure and limits

- Errors to clients carry no stack traces, queries, internal hosts or versions (`errors.md`).
- Rate limits and size limits on authentication, expensive endpoints and anything a user can repeat.
- CORS: explicit origins, never `*` with credentials. Security headers and a CSP for web apps.
- Logs and analytics: no secrets, tokens or unnecessary personal data; mask what must appear.

## Least privilege and supply chain

- Database users, API tokens, cloud roles, CI tokens and containers get only the permissions they need;
  containers run as non-root.
- Dependencies from the official registry, pinned through the lockfile; a new dependency is justified,
  maintained and license-compatible. Report known-vulnerable versions you notice.
- CI workflows: pinned action versions, minimal token permissions, no secrets exposed to untrusted
  pull-request code.
