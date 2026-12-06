# 014 — Hydra token verification
Status: In progress
Phase: 1 · Requirements: FR-036, NFR-007 · ADRs: ADR-0089, ADR-0093, ADR-0095, ADR-0096

## Context and goal

Until now the task endpoints are open and every task belongs to the client `anonymous`
(ADR-0089, ADR-0093). This feature makes the API check the access token that Ory Hydra gave to a
machine client, so that only clients with the right scope can use it, and every task records its
real client.

## Scope

In scope:

- Verifying `Authorization: Bearer` JWT access tokens: signature with the JWKS of Hydra
  (cached), issuer, audience, expiry and scopes.
- Protecting `POST /tasks` with `tasks:write`, and `GET /tasks`, `GET /tasks/{id}`,
  `GET /tasks/{id}/executions` and `GET /task-types` with `tasks:read`.
- Using the client of the token (`client_id` claim) for new tasks and idempotency keys instead of
  `anonymous`.
- Answers 401 and 403 as RFC 9457 problems with `WWW-Authenticate`, and the security scheme in
  `api/openapi.yaml`.
- Settings for the issuer, JWKS address and audience; the README says how a client gets a token.

Out of scope:

- Dashboard users, roles, login and consent (specs 040 and later), and managing clients
  (FR-040).
- Rate limiting (spec 015).
- Changing tasks stored as `anonymous`; they stay visible to every client (ADR-0093).
- A test against the real Hydra (`make e2e`, Phase 7).

## User stories

- As a client developer, I want to call the API with the token of my client, so that only I and
  those I trust can submit tasks.
- As an operator, I want a client with only `tasks:read` to be unable to submit, so that
  monitoring tools cannot change anything.

## Acceptance criteria

- AC-014-01 — Given a valid token with `tasks:write`, when a task is submitted, then it is accepted and the task and its idempotency key belong to the `client_id` of the token.
- AC-014-02 — Given a valid token with `tasks:read`, when the three task queries and the task types are requested, then they answer as before.
- AC-014-03 — Given no `Authorization` header, or one that is not `Bearer <token>`, when any of those endpoints is requested, then the answer is 401 with a `WWW-Authenticate: Bearer` header, and nothing is stored.
- AC-014-04 — Given a token that is expired, not yet valid, signed with another key, altered, not signed (`alg` none or HMAC), from another issuer, or for another audience, when an endpoint is requested, then the answer is 401.
- AC-014-05 — Given a valid token without the scope the endpoint needs, when it is requested, then the answer is 403, naming the missing scope, and nothing is stored.
- AC-014-06 — Given a body that is too large or not valid, when the token is missing or wrong, then the answer is 401, before the body is read.
- AC-014-07 — Given the JWKS changes (key rotation), when a token signed with the new key arrives, then it is accepted without restarting; and when Hydra cannot be reached and no key is cached, then the answer is 503 and never a pass.
- AC-014-08 — Given the endpoints that are public (health and readiness), when they are requested without a token, then they still answer.
- AC-014-09 — Given any 401, 403 or 503, when the answer is read, then it is a problem without the token, the keys or internal details, and the logs never contain the token.
- AC-014-10 — Given the contract tests, when they run, then `api/openapi.yaml` declares the bearer scheme and the scopes of each operation, and the answers match it.

## Edge cases and errors

- Scopes come from the `scope` claim (space-separated text); `scp` as a list is accepted too.
- A token without `client_id` is refused (401).
- The clock allows a skew of 30 seconds for `exp` and `nbf`.
- The first request after start fetches the keys; they are refreshed when a token names an
  unknown key id, at most once every 10 seconds.
- The token is read once per request; the API never calls Hydra to introspect it.

## Non-functional notes

- Security: tokens are never logged or returned; only RS256 and ES256 are accepted (NFR-007).
- Performance: verification uses cached keys and adds no network call.
- Observability: the client id goes to the logs as `client_id`.

## Traceability
| AC | Requirement | Test(s) |
|---|---|---|
| AC-014-01 | FR-036, NFR-007 | `TestAC_014_01_ClientOfToken`, `TestVerifyAcceptsAGoodToken`, `TestSubmissionNeedsAClient` |
| AC-014-02 | FR-036, NFR-007 | `TestAC_014_02_ReadScope` |
| AC-014-03 | FR-036, NFR-007 | `TestAC_014_03_MissingToken`, `TestAuthenticate`, `TestMissingToken` |
| AC-014-04 | FR-036, NFR-007 | `TestAC_014_04_BadTokens`, `TestVerifyRefusesBadTokens`, `TestWrongToken` |
| AC-014-05 | FR-036, NFR-007 | `TestAC_014_05_Scopes`, `TestAuthorize`, `TestScopeMissing`, `TestUndeclaredRouteIsRefused` |
| AC-014-06 | FR-036, NFR-007 | `TestAC_014_03_MissingToken` (large invalid body and bad query) |
| AC-014-07 | FR-036, NFR-007 | `TestAC_014_07_KeysDown`, `TestKeyRotation`, `TestKeysUnavailable`, `TestBadKeySets`, `TestKeysUnavailable` (middleware), `TestLoadAuthDefaults`, `TestLoadAuthRejects` |
| AC-014-08 | FR-036, NFR-007 | `TestAC_014_08_PublicHealth` |
| AC-014-09 | FR-036, NFR-007 | `TestAC_014_09_NoLeaks`, `TestTheTokenIsNeverLogged` |
| AC-014-10 | FR-036, NFR-007 | `TestAC_014_10_ScopesMatchContract`, `TestScopesOfTheRoutes`, `TestAC_011_09_Contract` |

## Open questions
None. ADR-0095 (audience and test approach) was approved with this spec; ADR-0096 (503 problem) was added by the plan.
