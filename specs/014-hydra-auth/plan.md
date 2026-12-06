# 014 — Plan

## Modules and layers touched

`identity` (first code: domain, ports, app, adapters, `module.go`), `tasks` (adapters and
`module.go`: the scope of each route and the client of the request), `shared/kernel`,
`shared/api`, `shared/config`, `cmd/aion`, `api/`, `.go-arch-lint.yml`, `README.md`.

## Domain changes (entities, states, errors)

- `identity/domain`: `Principal{ClientID, Scopes}` with `HasScope(scope)`; the scopes
  `ScopeTasksRead = "tasks:read"` and `ScopeTasksWrite = "tasks:write"`.
- `shared/kernel`: new error kind `KindUnavailable` (503). `KindUnauthenticated` (401) and
  `KindForbidden` (403) already exist.

## Ports (new/changed interfaces)

- `identity/ports`: `TokenVerifier{Verify(ctx, rawToken) (Principal, error)}`. Errors: kind
  `unauthenticated` (any token problem) or `unavailable` (keys cannot be had).
- The key cache is private to the adapter, so it needs no port.

## Application

- `identity/app`: `Authenticator{verifier}` with `Authenticate(ctx, header string)`: the header
  has to be `Bearer <token>` (scheme case-insensitive, one token); returns the `Principal`.
  `Authorize(principal, scope)` returns a forbidden error naming the missing scope.
- No Hydra code, no JWT code: only the port.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

- `identity/adapters/jwt`: `Verifier` implements `TokenVerifier` with
  `github.com/golang-jwt/jwt/v5`, accepting only `RS256` and `ES256`; checks `iss`, `aud`
  (contains the configured one), `exp`, `nbf` (30 s skew) and a non-empty `client_id`. Scopes come
  from `scope` (text) or `scp` (list).
- `identity/adapters/jwt/jwks.go`: own small JWKS cache on the standard library (RSA and EC keys
  by `kid`). First use fetches (timeout 5 s, body at most 1 MiB); an unknown `kid` refreshes at
  most once every 10 s; keys stay cached while Hydra is down. No keys and Hydra unreachable gives
  `unavailable`. Keys of other types are ignored.
- `identity/adapters/http`: gin middleware `Require(requirements)`. For every route under
  `/api/v1` it looks up the scope in a table `{method, path} → scope`; a route that is not in the
  table is refused with 403 (fail closed). It answers 401 (with `WWW-Authenticate: Bearer`, and
  `error="invalid_token"` when a token was sent), 403 or 503 as problems, before the body or
  parameters are read, and stores the `Principal` in the gin context. Never logs the token.
  Health routes are outside `/api/v1`, so they stay public.
- `tasks/adapters/http`: `Scopes()` returns the table of its five routes (`POST /tasks` write,
  the rest read). `ReadSubmission` takes the client from the `Principal` instead of `anonymous`
  (the constant is deleted).
- Order of middlewares: request id/logging (existing) → `Require` → `ReadSubmission`.

## Data changes (migrations)

None. Tasks already stored as `anonymous` stay as they are (ADR-0093).

## API / contract changes (openapi.yaml, proto)

- `components.securitySchemes.bearerAuth` (`http`, `bearer`, `JWT`); global `security`
  `bearerAuth: [tasks:read]` is replaced per operation: `submitTask` `[tasks:write]`, the other
  four `[tasks:read]`; `security: []` removed from them.
- New responses `401` and `403` (and `503`) on those operations, with the `Problem` body, and
  `WWW-Authenticate` on 401.
- The contract test gives Schemathesis a valid token (`api/schemathesis.toml`
  `headers`/auth from the test) signed by the test issuer. Schemathesis also tries calls
  without a token; they must answer 401, which the contract declares.
- A test reads `api/openapi.yaml` and checks that the scope of every operation equals the table
  of `Scopes()` (AC-014-10), so a new route cannot be forgotten.

## Build and CI

- `.go-arch-lint.yml`: `identity-adapters` may use itself and `api-contract`, `shared-kernel`;
  `tasks-adapters` and the composition root may use `identity` (public `module.go`).
- Settings in `shared/config` (new `Auth`, read for the role `api` only): `AION_AUTH_ISSUER`
  (default `http://localhost:4444`), `AION_AUTH_JWKS_URL` (default issuer +
  `/.well-known/jwks.json`), `AION_AUTH_AUDIENCE` (default `aion-api`). Invalid URLs stop the
  start. Added to `.env.example` and README.
- `make lint`, `make test`, `make test-integration`, `make check-generate` unchanged.

## Dependencies added (exact versions, license)

- `github.com/golang-jwt/jwt/v5` v5.3.1 (MIT). Free, no network access of its own. No other
  dependency; the JWKS is read with the standard library. `go.yaml.in/yaml/v3` v3.0.6
  (Apache-2.0, already an indirect dependency) becomes direct, only for a test that compares the
  scopes with `api/openapi.yaml`.

## Observability (metrics, logs, spans)

- Log `client_id` on authenticated requests; refusals are logged at info with the reason class
  (`missing`, `malformed`, `expired`, `signature`, `issuer`, `audience`, `scope`, `keys`), never the
  token. No new metrics (spec 038).

## Test plan (unit / integration / contract / E2E per AC)

A test helper creates RSA and EC keys, serves a JWKS from `httptest`, and signs tokens.

- AC-014-01: `TestAC_014_01_ClientOfToken` (cmd/aion integration: submit with a token, stored
  `client_id` and idempotency key belong to it; a second client with the same key is separate).
- AC-014-02: `TestAC_014_02_ReadScope` (the five reads with `tasks:read`).
- AC-014-03: `TestAC_014_03_MissingToken` (no header, `Basic`, `Bearer` alone, two tokens, empty;
  `WWW-Authenticate`; nothing stored).
- AC-014-04: `TestAC_014_04_BadTokens` (table: expired, `nbf` in the future, other key, altered
  payload, `alg` none, HS256 signed with the public key, other issuer, other audience, no
  `client_id`, wrong `kid`), plus `TestVerifier` unit tests.
- AC-014-05: `TestAC_014_05_Scopes` (read token on submit, write token on reads, no scope; 403
  names the scope; nothing stored).
- AC-014-06: `TestAC_014_06_BeforeBody` (huge or invalid body with bad token gives 401).
- AC-014-07: `TestAC_014_07_KeyRotation` (new key served after start; Hydra down with and
  without cached keys; the refresh limit of 10 s with a fake clock).
- AC-014-08: `TestAC_014_08_PublicHealth` (cmd/aion).
- AC-014-09: `TestAC_014_09_NoLeaks` (problem bodies and captured logs hold no token, key or URL).
- AC-014-10: `TestAC_011_09_Contract` with a valid token, and `TestScopesMatchContract`.
- Existing tests that submit or read are updated to send a token; the helper makes this a
  one-line change.
- Coverage of `identity/app` and `identity/domain` stays ≥ 80 % (planned 100 %).

## Commits

1. `docs: add spec, plan, tasks and ADR-0095 for 014`
2. `test(identity): add token verification tests`
3. `feat(identity): verify Hydra access tokens`
4. `feat(tasks): require scopes on the task endpoints`

## Risks and rollback

- Hydra's real tokens may differ from the fake ones (claim names, `aud` as text or list): the
  verifier accepts both forms of `aud`, `scope` and `scp`. The real check is the Phase 7 e2e;
  the README documents a manual try with `make dev-deps`.
- Schemathesis may send tokens in other shapes and find a 500: fix the code, do not turn checks
  off without asking.
- Rollback: revert the PR; no data changes.
