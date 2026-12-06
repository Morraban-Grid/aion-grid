# ADR-0097 — Rate limit with a token bucket in Redis that fails open
Status: Accepted
Date: 2026-12-06
## Context
FR-046 asks for a per-client limit in Redis, and the settings say "50 requests per second, burst
100". SPEC 10.3 calls it a sliding window, which has no natural way to express a burst apart from
the rate. Redis is also a dependency that can fail.
## Decision
- Each client has a token bucket: capacity is the burst, it refills at the configured rate per
  second, and a request takes one token. One Lua script in Redis does the check and the update, and
  uses the Redis clock, so every API replica agrees.
- When Redis cannot be reached the request is allowed, a warning is logged and no `RateLimit-*`
  headers are sent. A failure of Redis does not stop the API.
- The limit applies after authentication and authorization, so it is counted per `client_id`.
  Requests that are refused with 401 or 403, and `/healthz` and `/readyz`, do not use tokens.
## Alternatives considered
A sliding window log or counter; refusing requests with 503 when Redis is down; a limit per IP.
## Consequences
A client can send up to the burst at once and then the rate. The limit is lost while Redis is down.
SPEC 10.3 says "sliding window"; the behavior it describes (rate and burst) is what is delivered.
