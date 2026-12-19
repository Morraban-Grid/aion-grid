# 041 — Login, consent and logout with Hydra
Status: In progress
Phase: 5 · Requirements: FR-036, FR-037, FR-044, FR-046, NFR-007 · ADRs: ADR-0137, ADR-0138

## Context and goal

Spec 040 stored the dashboard users. This feature lets them log in: the backend of the login, consent and logout screens
of Ory Hydra, the dashboard registered as a client, and the token of a user with the rights of its role (ADR-0138). The
screens come in specs 042 and 043.

## Scope

In scope:

- The routes under `/api/v1/auth`: `GET` and `POST /auth/login`, `GET` and `POST /auth/consent`, `POST /auth/logout`,
  `GET /auth/me`.
- The check of email and password, its rate limit, and the client of the admin API of Hydra.
- `aion admin dashboard-client`, the settings of Hydra and `make dev-deps`.
- The rights and the identity of a user token on the existing routes.
- The documentation.

Out of scope:

- The screens, the SPA and nginx (042, 043). Change and reset of passwords. OAuth2 machine clients (049).
- Closing the sessions of a user who is deactivated: the 15 minutes of the token bound it.

## User stories

- As a user of the dashboard, I want to log in with my email and password and stay logged in for a working day.
- As an administrator, I want a viewer to be able to read and not to change.
- As a security reviewer, I want login attempts limited, answers that do not tell which emails exist, and tokens that
  expire soon.

## Acceptance criteria

- AC-041-01 — Given the dashboard client, when `aion admin dashboard-client` runs, then Hydra has the public client
  `aion-dashboard` with PKCE, the redirect and logout addresses of `AION_DASHBOARD_URL`, the audience of the API and
  access tokens of 15 minutes; running it again updates it; a Hydra that does not answer ends with a non-zero code.
- AC-041-02 — Given a login challenge, then `GET /api/v1/auth/login` says whether Hydra already knows the user (`skip`).
- AC-041-03 — Given a right email and password of an active user, then `POST /api/v1/auth/login` accepts the challenge
  with the id of the user as subject, remembered for 8 hours, and answers `redirect_to`.
- AC-041-04 — Given a wrong password, an unknown email or an inactive user, then the answer is the same 401 and takes a
  hash in the three cases.
- AC-041-05 — Given `skip`, then `POST` with only the challenge accepts it when the user is still active and rejects it
  otherwise; without `skip` a `POST` without password is 422.
- AC-041-06 — Given more than 5 attempts with a password in a minute from one address for one email (in any case), then
  the next is 429 with `Retry-After`; if Redis does not answer, attempts pass.
- AC-041-07 — Given a consent challenge of `aion-dashboard` for an active user, then `GET /auth/consent` says the client
  and `POST` with `accept: true` grants the audience and the scopes of the role and the claim `role`; `accept: false`,
  another client or an inactive user are rejected in Hydra.
- AC-041-08 — Given a logout challenge, then `POST /api/v1/auth/logout` accepts it and answers `redirect_to`.
- AC-041-09 — Given these routes, then they need no token, take only JSON, refuse unknown fields, and send no CORS header.
  A challenge that Hydra does not know or has used is 404 or 409, and Hydra down is 503.
- AC-041-10 — Given a user token, then `GET /auth/me` answers `id`, `email` and `role` from the database, and 403 when
  the user is no longer active; a machine client gets 403.
- AC-041-11 — Given the token of a `viewer`, then the routes that read answer and those that change are 403; the token of
  an `admin` may do both. A machine client keeps only the scopes that Hydra gave it.
- AC-041-12 — Given a change made with a user token, then the audit log, the idempotency key and the rate limit have the
  id of the user, and the limit is 20 requests per second (`AION_RATE_LIMIT_USER`).
- AC-041-13 — Given the whole flow against a real Hydra (authorize, login, consent, code, token, logout), then the token
  opens the API with the role of the user.
- AC-041-14 — Given any answer or log, then it has no password, no token and no email.
- AC-041-15 — Given the README, `docs/ARCHITECTURE.md`, `docs/SPEC.md`, `.env.example` and `api/openapi.yaml`, then they
  describe the flow, the routes and the settings.

## Edge cases and errors

- A user deactivated between login and consent is rejected at consent.
- The address of a request is the one of the connection, unless it comes from a proxy of `AION_TRUSTED_PROXIES` (CIDR
  list, empty by default); only then `X-Forwarded-For` is read.
- A role changed during a remembered session reaches the next token.

## Non-functional notes

- The admin API of Hydra is called with the standard library; no new dependency is expected.
- The admin address of Hydra is never public: `AION_HYDRA_ADMIN_URL` (default `http://127.0.0.1:4445`).

## Traceability
| AC | Requirement | Test(s) |
|---|---|---|
| AC-041-01 | FR-037 | `TestAC_041_01_SaveClient`, `test_ac_041_01_dashboard_client`, `TestAC_041_13_TheWholeFlow` |
| AC-041-02 | FR-037 | `TestAC_041_03_Login`, `TestAC_041_03_Routes`, `TestAC_041_13_TheWholeFlow` |
| AC-041-03 | FR-037 | `TestAC_041_03_Login`, `TestAC_041_03_TheAdminAPI`, `TestAC_041_13_TheWholeFlow` |
| AC-041-04 | NFR-007 | `TestAC_041_04_EveryFailureLooksTheSame` |
| AC-041-05 | FR-037 | `TestAC_041_05_ARememberedLogin`, `TestAC_041_13_TheWholeFlow` |
| AC-041-06 | FR-046 | `TestAC_041_06_AttemptsAreLimited`, `TestAC_041_06_FiveAttemptsInAMinute`, `TestAC_041_09_WhatIsRefused` |
| AC-041-07 | FR-037, FR-044 | `TestAC_041_07_Consent`, `TestAC_041_03_TheAdminAPI`, `TestAC_041_13_TheWholeFlow` |
| AC-041-08 | FR-037 | `TestAC_041_08_LogoutAndFailures`, `TestAC_041_03_Routes`, `TestAC_041_13_TheWholeFlow` |
| AC-041-09 | NFR-007 | `TestAC_041_09_WhatIsRefused`, `TestAC_041_09_FailuresOfHydra`, `TestAC_041_09_SettingsOfTheSessions`, `TestAC_011_09_Contract`, `TestAC_014_10_ScopesMatchContract` |
| AC-041-10 | FR-037 | `TestAC_041_10_Me`, `TestAC_041_03_Routes`, `TestAC_041_13_TheWholeFlow` |
| AC-041-11 | FR-044 | `TestAC_041_11_ScopesOfARole`, `TestAC_041_13_TheWholeFlow` |
| AC-041-12 | FR-046 | `TestAC_041_12_AUserHasItsOwnRate`, `TestAC_040_09_UserClaims`, `TestAC_041_13_TheWholeFlow` |
| AC-041-13 | FR-037 | `TestAC_041_13_TheWholeFlow` |
| AC-041-14 | NFR-007 | `TestAC_041_13_TheWholeFlow`, `TestAC_041_09_WhatIsRefused` |
| AC-041-15 | FR-037 | `test_ac_041_15_the_documents_describe_the_login` |

## Open questions
- None.
