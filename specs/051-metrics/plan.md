# 051 — Plan

## Modules and layers touched

- `internal/platform`: the registry, `/metrics`, the measure of HTTP requests and the gauges read at scrape time.
- `internal/tasks/app` and `internal/tasks/ports`: a port to count submitted and ended tasks.
- `internal/tasks/adapters/postgres`: the pending messages of the outbox and the age of the oldest.
- `cmd/aion`: joins the measures to the modules; only the scheduler gives the gauges.
- `deploy/observability/`: the settings of Prometheus and Grafana and the dashboard.
- `deploy/compose/docker-compose.yml`, `generate-env.sh`, `Makefile`.

## Domain changes (entities, states, errors)

None.

## Ports (new/changed interfaces)

- `tasks/ports.Metrics`: `Submitted(type, priority)` and `Ended(type, outcome, duration)`, with a version that does
  nothing, so that measuring never changes what a use case does.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

- `GET /metrics` beside `/healthz` of each role; not part of `api/openapi.yaml`.
- One query of `sqlc` for the outbox.

## Data changes (migrations)

None.

## Error handling and idempotency

- A gauge whose source fails or takes more than 2 seconds is left out of that answer and logged once.
- An ended attempt is counted after its transaction, only by the one that ended it.

## Observability (logs, metrics, spans)

The metrics of the spec. No spans.

## Test strategy

| AC | Tests |
|---|---|
| 02, 03 | unit tests of the use cases with a stand-in of the port |
| 01, 04, 05, 06 | unit tests of the adapters; integration tests that read `/metrics` of each role |
| 07, 08 | `tests/repo` (files and ports) and `tests/stack` against `make up` |

## New dependencies (pinned versions and license)

| Dependency | Version | License |
|---|---|---|
| `github.com/prometheus/client_golang` | v1.25.0 | Apache-2.0 |
| image `prom/prometheus` | v3.17.0 | Apache-2.0 |
| image `grafana/grafana` | 13.4.0 | AGPL-3.0, used as it is |

## Risks

- Labels with many values would make Prometheus heavy: types not registered become `unknown` and routes are
  patterns.
- `make up` needs a few hundred MB more and the port 3000 free.
