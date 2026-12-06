# 015 — Rate limiting
Status: In progress
Phase: 1 · Requirements: FR-046 · ADRs: ADR-0077, ADR-0082, ADR-0097

## Context and goal

Any client with a valid token can now call the API as fast as it wants. This feature limits how
many requests each client can make, so that one client cannot use up the API for the others. A
client that goes over the limit gets a clear 429 answer that says when to try again.

## Scope

In scope:

- A limit per `client_id` on the endpoints under `/api/v1`, with the rate and burst of
  `AION_RATE_LIMIT_CLIENT` (default 50 requests per second, burst 100).
- A token bucket kept in Redis, shared by all API replicas (ADR-0097).
- The answer 429 as an RFC 9457 problem (`urn:aion:problem:rate_limited`) with `Retry-After`.
- The headers `RateLimit-Limit`, `RateLimit-Remaining` and `RateLimit-Reset` on the answers of
  limited endpoints.
- The 429 answer and the headers in `api/openapi.yaml`, and the README.

Out of scope:

- A limit for dashboard users (20 requests per second) and the login limit (specs 040 and later).
- The metric `aion_rate_limited_total` (observability specs); this feature logs instead.
- A limit per IP, and different limits per client or per endpoint.

## User stories

- As an operator, I want each client limited on its own, so that one noisy client cannot slow
  the others down.
- As a client developer, I want to know how many requests I have left and when to retry, so that
  my code can slow down by itself.

## Acceptance criteria

- AC-015-01 — Given a client within its limit, when it calls a task endpoint, then the answer is the normal one and carries `RateLimit-Limit` (the burst), `RateLimit-Remaining` and `RateLimit-Reset`.
- AC-015-02 — Given a client that has used its whole burst, when it calls again, then the answer is 429 with a problem `urn:aion:problem:rate_limited`, a `Retry-After` of at least 1 second, and nothing is stored.
- AC-015-03 — Given a client that was limited, when the time in `Retry-After` has passed, then its requests are accepted again, and the bucket refills at the configured rate and never beyond the burst.
- AC-015-04 — Given two clients, when one is limited, then the other is not affected.
- AC-015-05 — Given two API instances that share the same Redis, when a client calls both, then they count against one limit.
- AC-015-06 — Given Redis cannot be reached, when a client calls, then the request is accepted, a warning is logged and no `RateLimit-*` headers are sent.
- AC-015-07 — Given requests without a token, with a wrong token or without the scope, or calls to `/healthz` and `/readyz`, when they arrive, then they do not use tokens of any bucket (401 and 403 as in spec 014).
- AC-015-08 — Given a limited client that sends a body that is too large or not valid, when it is over the limit, then the answer is 429, before the body is read.
- AC-015-09 — Given `AION_RATE_LIMIT_CLIENT` is set (for example `5:9`), when the API starts, then that rate and burst are used.
- AC-015-10 — Given the contract tests, when they run, then `api/openapi.yaml` declares the 429 answer with its headers for each limited operation, and the answers match it.

## Edge cases and errors

- A client that goes idle gets a full bucket again; its key in Redis expires after the time that
  a full refill takes, so idle clients leave nothing behind.
- `Retry-After` is a whole number of seconds, rounded up, never 0.
- `RateLimit-Reset` is the number of seconds until the bucket is full again.
- The 429 problem and the logs never contain the token. The log entry has the `client_id`.
- The order of the checks is: token (401), scope (403), limit (429), then body and parameters
  (413, 422).

## Non-functional notes

- Performance: one Redis call per request, a single script, no read-then-write race.
- Security: a limited request costs the API almost nothing (NFR-007 against abuse).
- Observability: refusals are logged at info with `client_id`; Redis failures at warn.

## Traceability
| AC | Requirement | Test(s) |
|---|---|---|
| AC-015-01 | FR-046 | `TestAC_015_01_Headers`, `TestHeadersOfAnAllowedRequest`, `TestTheBurstIsAllowedAndThenRefused` |
| AC-015-02 | FR-046 | `TestAC_015_02_OverTheLimit`, `TestARefusedRequest`, `TestRetryAfterIsAtLeastOneSecond` |
| AC-015-03 | FR-046 | `TestAC_015_03_Refill`, `TestTheBucketRefillsAtTheRateAndNeverBeyondTheBurst`, `TestTheKeyExpires` |
| AC-015-04 | FR-046 | `TestAC_015_04_ClientsAreSeparate`, `TestEachKeyHasItsOwnBucket` |
| AC-015-05 | FR-046 | `TestAC_015_05_SharedBetweenInstances`, `TestConcurrentCallsNeverTakeMoreThanTheBurst` |
| AC-015-06 | FR-046 | `TestAC_015_06_RedisDown`, `TestAllowFailsOpen`, `TestAllowGivesUpWaiting`, `TestStoreDownLetsTheRequestPass`, `TestAnUnreachableRedisIsAnError` |
| AC-015-07 | FR-046 | `TestAC_015_07_NoTokensForRefusedRequests`, `TestRequestWithoutAClientIsNotCounted` |
| AC-015-08 | FR-046 | `TestAC_015_08_BeforeTheBody` |
| AC-015-09 | FR-046 | `TestAC_015_09_Settings` |
| AC-015-10 | FR-046 | `TestAC_015_10_ContractDeclares429`, `TestAC_011_09_Contract` |

## Open questions
- None.
