# ADR-0140 — A smaller first version
Status: Proposed
Date: 2026-12-19
## Context
With 41 specs done the engine works: API, queues, reliability, Go and Python workers, users and login. The rest of the
roadmap is mostly screens, observability and Kubernetes, and is too long for what the owner wants to spend.
## Decision
- Version 1.0 is reached in six steps, listed in `docs/ROADMAP.md`: 042, 043, 045, 063, 051 and 062.
- 045 also shows the queues and takes the unbuilt screens out of the navigation. 063 starts the whole system with one
  command and Docker Compose. 051 adds the metrics and one Grafana dashboard.
- The other specs move after 1.0: they are deferred, not dropped.
- Constitution: principle 8 asks for metrics, logs and traces; until 1.0 only metrics and structured logs are asked
  for. The goals of the overview about Kubernetes and traces also move after 1.0.
- The release says what it does not do: it claims none of the targets that are not tested.
## Alternatives considered
Finishing the whole roadmap; rewriting a smaller project from the start, which would throw away working code.
## Consequences
Not in 1.0: the screens of the overview, workers, DLQ, cron schedules, users and OAuth2 clients (FR-042); the
registration of machine clients through Aion (FR-040), which stays a command of Hydra; Kubernetes and autoscaling;
traces and central logs; load, chaos, end-to-end and accessibility tests. NFR-001 to NFR-005, NFR-011 to NFR-013 and
NFR-016 are not verified. DLQ, cron schedules, users and workers stay available through the API.
