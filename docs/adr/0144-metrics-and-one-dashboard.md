# ADR-0144 — Metrics of each role and one Grafana dashboard
Status: Accepted
Date: 2026-12-20
## Context
The first version asks for metrics and structured logs (ADR-0140). Section 14 of the architecture lists the metrics.
## Decision
- Each role of `aion` answers `/metrics` on the server where it answers its health, which the dashboard does not
  forward.
- What describes the whole system (queues, outbox, workers) is measured by the scheduler only, so that it is
  counted once.
- The Python worker has no `/metrics`: the Go code that receives its results counts its tasks.
- Prometheus and Grafana start with `make up`. Grafana is on `127.0.0.1:3000`; anyone there can look, and editing
  asks for a password kept in `.env`.
- One dashboard, provisioned from files. No alert rules.
## Alternatives considered
A second command for the two tools; a metrics port of its own; metrics pushed by the Python worker.
## Consequences
`make up` uses more memory. Alerts, the five dashboards of section 14, traces and central logs stay for after 1.0.
