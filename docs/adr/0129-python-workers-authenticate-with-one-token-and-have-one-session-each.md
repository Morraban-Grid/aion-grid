# ADR-0129 — Python workers authenticate with one token and have one session each
Status: Accepted
Date: 2026-12-18
## Context
`docs/SPEC.md` §11 says that Python workers authenticate with a shared token in v1 and that the traffic is internal.
The contract has no field for it. The gateway must also know when a worker is gone, and the dashboard lists the
workers of both runtimes.
## Decision
- The token is `AION_GATEWAY_TOKEN` (required: the role does not start without it). The worker sends it in the
  metadata `authorization: Bearer <token>` of the call `Connect`. The gateway compares it in constant time and answers
  `UNAUTHENTICATED` to a missing or wrong one; it never logs it. No field is added to the `.proto`.
- A session is a stream after a valid `Register` (a UUID `worker_id`, at least one task type, a concurrency of 1 or
  more; otherwise `INVALID_ARGUMENT`). There is one session for each `worker_id`: a new `Connect` with the same id
  closes the old session, and the tasks of the old one end as `lost`.
- The gateway gives `AION_HEARTBEAT_INTERVAL` as `heartbeat_interval_seconds`. A worker is lost when its stream breaks
  (at once) or when it is silent for `AION_HEARTBEAT_INTERVAL × AION_HEARTBEAT_MISSES` (30 s by default).
- The gateway writes the worker in the same `workers` table as the Go workers (runtime `python`, queues `py.*`):
  `active` at `Register`, heartbeat time and running count at each `Heartbeat`, `draining` at `Draining`, `lost` when it
  is lost and `stopped` when its stream ends after `Draining` or `Shutdown`. The detector of the scheduler (spec 029)
  works on these rows as on the others.
## Alternatives considered
- mTLS now: v2 work (§11). - A token for each worker: more to manage for an internal network.
## Consequences
The Python SDK (spec 037) sends the token in the metadata. The port of the gateway must not be reachable from
outside the cluster. A change of the token needs a restart of the gateway and of the workers.
