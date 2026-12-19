# 041 — Plan

## Modules and layers touched

- `internal/identity`:
  - `domain`: the scopes of each role.
  - `ports`: `OAuthProvider` (the admin API of Hydra), `LoginLimiter`; `UserRepository` gets `ByEmail`.
  - `app`: `Sessions` (login, consent, logout, me).
  - `adapters/hydra` (standard library), `adapters/redis` (sliding window of attempts), `adapters/http` (the `/auth`
    routes, public ones in the table of requirements), `adapters/jwt` (the client of a user token is its subject).
- `internal/platform`: the rate limit takes a second rate for users.
- `internal/shared/config`: `AION_HYDRA_ADMIN_URL`, `AION_DASHBOARD_URL` (`http://localhost:5173`),
  `AION_TRUSTED_PROXIES`, `AION_RATE_LIMIT_USER` (`20:40`).
- `cmd/aion`: `admin dashboard-client`, the wiring, the trusted proxies of the router.
- `deploy`: `hydra.yml` (logout URL, top-level claim `role`), `make dev-deps` registers the client.
- `api/openapi.yaml` and the generated server.

## Domain changes (entities, states, errors)

No new entity. `ScopesOf(role)`. A requirement may be `Public` (no token).

## Ports (new/changed interfaces)

- `OAuthProvider`: `LoginRequest`, `AcceptLogin`, `RejectLogin`, `ConsentRequest`, `AcceptConsent`, `RejectConsent`,
  `AcceptLogout`, `SaveClient`.
- `LoginLimiter`: `Allow(ctx, key) (allowed, retryAfter, error)`.

## Application

- Login: read the challenge; with `skip`, look the subject up and accept or reject. Otherwise limit the attempt, look the
  email up, verify the hash (a fixed hash when there is no user, so that the time is the same) and accept with
  `remember_for` 28800.
- Consent: read the request; reject another client; look the subject up; grant the audience, the scopes of the role and
  `session.access_token.role`, without remembering the consent.
- Logout: accept the challenge. Me: the user of the subject, when active.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

- Routes of the spec. SQL: `GetUserByEmail`.
- Redis: `aion:login:<sha256 of address and email>`, a sorted set of the times of the last minute, updated by one script.

## Data changes (migrations)

None.

## Error handling and idempotency

Hydra: 404 → not found; 409 and 410 → conflict; anything else or no answer → unavailable. Its bodies are never shown.

## Observability (logs, metrics, spans)

Logs: the id of the user, the action and the reason of a refusal; never the email, the password or a challenge.

## Test strategy

| AC | Tests |
|---|---|
| 01–05, 07, 08, 10 | unit tests of `app` with fakes and of the Hydra adapter with a fake server |
| 02, 06, 09 | unit tests of the handler; the limiter against a real Redis |
| 11, 12 | unit tests of the scopes, the verifier and the rate limit; integration of the API |
| 13 | integration with PostgreSQL, Redis and a real Hydra, following the redirects with a cookie jar |
| 14 | the same tests check answers and logs |
| 15 | `tests/repo/test_login.py` |

## New dependencies (pinned versions and license)

None. The integration test uses the image `oryd/hydra:v26.2.0` of `docker-compose.yml`.

## Risks

- A real Hydra in the integration tests makes the run longer.
- The names of fields of the admin API: checked against the real Hydra by AC-041-13.
