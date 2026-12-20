# 051 — Prometheus metrics and one Grafana dashboard
Status: In progress
Phase: 6 · Requirements: NFR-007, NFR-014 · ADRs: ADR-0140, ADR-0143, ADR-0144

## Context and goal

The system runs with one command (spec 063), but what it does can only be read in its logs. This feature makes each
role publish metrics and shows them in one dashboard.

## Scope

In scope:

- `/metrics` of `api`, `scheduler`, `worker` and `gateway`, with these metrics and those of the Go process:
  `aion_tasks_submitted_total`, `aion_tasks_completed_total`, `aion_task_duration_seconds`, `aion_queue_depth`,
  `aion_outbox_pending`, `aion_outbox_lag_seconds`, `aion_workers`, `aion_http_request_duration_seconds` and
  `aion_rate_limited_total`.
- Prometheus and Grafana in `make up`, with the dashboard "Aion-Grid".

Out of scope:

- Alerts, traces, central logs, the metrics of PostgreSQL, Redis and Hydra, and `/metrics` in the Python worker.
- `aion_task_queue_wait_seconds`, and the other dashboards of section 14.

## User stories

- As an operator, I want to see how many tasks pass, fail and wait, and how fast the API answers.

## Acceptance criteria

- AC-051-01 — Given a role, then `GET /metrics` on its server answers in the format of Prometheus with the metrics
  of the Go process; the address of the dashboard does not forward it.
- AC-051-02 — Given a submitted task, then `aion_tasks_submitted_total{type,priority}` of the API grows by one; a
  repeated idempotency key does not count.
- AC-051-03 — Given an attempt that ends, of a Go or a Python worker, then
  `aion_tasks_completed_total{type,outcome}` and `aion_task_duration_seconds{type}` count it once.
- AC-051-04 — Given the scheduler, then `aion_queue_depth{queue,state}`, `aion_workers{runtime,status}`,
  `aion_outbox_pending` and `aion_outbox_lag_seconds` say what there is now; a source that fails leaves its metrics
  out and the others stay.
- AC-051-05 — Given a request to the API, then `aion_http_request_duration_seconds{route,method,status}` counts it
  with the pattern of the route, never with its identifiers; a request over the limit also grows
  `aion_rate_limited_total`.
- AC-051-06 — Given any metric, then no label has an identifier of a task, a user or a client, a payload or a
  secret.
- AC-051-07 — Given `make up`, then Prometheus reads the four roles and Grafana shows the dashboard "Aion-Grid" on
  `http://localhost:3000` without a password, read only.
- AC-051-08 — Given the system with tasks run, then the panels of the dashboard have data.

## Edge cases and errors

- Only accepted tasks are counted, so the types are those registered.
- The stream of events, `/metrics`, `/healthz` and `/readyz` are not measured as requests.
- `AION_GRAFANA_PORT` in `.env` moves the port of Grafana when 3000 is taken.
- A request to a path that does not exist has the route `unmatched`.
- Measuring never fails an operation.
- Editing in Grafana asks for the user `admin` and the password of `.env`.

## Traceability
| AC | Requirement | Test(s) |
|---|---|---|
| AC-051-01 | NFR-007 | `internal/platform/adapters/metrics/metrics_test.go` `TestAC_051_01_TheGoProcessAndTheTasks`; `cmd/aion/metrics_integration_test.go` `TestAC_051_TheRolesPublishTheirMeasures`; `tests/stack/test_stack.py` `test_ac_051_01_the_dashboard_address_does_not_forward_the_metrics` |
| AC-051-02 | NFR-014 | `internal/tasks/app` `TestAC_051_02_ASubmittedTaskIsCountedOnce`; `cmd/aion/metrics_integration_test.go` `TestAC_051_TheAPIMeasuresRequestsAndSubmissions` |
| AC-051-03 | NFR-014 | `internal/tasks/app` `TestAC_051_03_AnEndedAttemptIsCountedOnce`, `TestAC_051_03_ALostAttemptIsCounted`; `cmd/aion/metrics_integration_test.go` |
| AC-051-04 | NFR-014 | `internal/platform/adapters/metrics/metrics_test.go` `TestAC_051_04_AGaugeWhoseSourceFailsIsLeftOut`; `cmd/aion/metrics_integration_test.go` `TestAC_051_TheRolesPublishTheirMeasures` |
| AC-051-05 | NFR-014 | `internal/platform/adapters/metrics/metrics_test.go` `TestAC_051_05_06_TheRouteIsAPatternAndTheLimitIsCounted`; `cmd/aion/metrics_integration_test.go` `TestAC_051_TheAPIMeasuresRequestsAndSubmissions` |
| AC-051-06 | NFR-007 | `internal/platform/adapters/metrics/metrics_test.go` `TestAC_051_05_06_TheRouteIsAPatternAndTheLimitIsCounted`; `cmd/aion/metrics_integration_test.go` `TestAC_051_TheRolesPublishTheirMeasures` |
| AC-051-07 | NFR-007 | `tests/repo/test_compose.py` `test_ac_051_07_one_dashboard_from_files`; `tests/stack/test_stack.py` `test_ac_051_07_grafana_shows_the_dashboard_to_read` |
| AC-051-08 | NFR-014 | `tests/stack/test_stack.py` `test_ac_051_08_every_panel_has_data` |

## Open questions
- None.
