# 007 — `aion` CLI and health endpoints

Status: In progress
Phase: 1 · Requirements: FR-045, NFR-007, NFR-010, NFR-012 · ADRs: ADR-0006, ADR-0008, ADR-0044, ADR-0045, ADR-0079

## Context and goal

One binary runs every role (§7.2). This feature gives it its role subcommands, lets each role start
and stop cleanly, and lets an operator ask whether it is alive and ready.

## Scope

In scope:

- Subcommands `aion api`, `aion scheduler`, `aion worker` and `aion gateway`. For now each one only
  serves its health endpoints and logs its start and stop.
- `GET /healthz` and `GET /readyz` for every role (`platform` module).
- Readiness checks of PostgreSQL and Redis for the four roles.
- Settings: `AION_HTTP_ADDR` (default per role, below), `AION_DATABASE_URL` and `AION_REDIS_URL`.
- Clean stop on `SIGTERM` and `SIGINT`.
- `make run ROLE=<role>`, which builds the connection settings from `.env`.
- The first integration tests with testcontainers, `make test-integration`, and a CI job for them
  that protects `main`.
- The coverage gate of 80% on `domain/` and `app/` packages, which starts to apply here.

| Role | Default `AION_HTTP_ADDR` |
|---|---|
| `api` | `127.0.0.1:8080` |
| `scheduler` | `127.0.0.1:8081` |
| `worker` | `127.0.0.1:8082` |
| `gateway` | `127.0.0.1:8083` |

Responses (JSON):

| Endpoint | Case | Status | Body |
|---|---|---|---|
| `/healthz` | process running | 200 | `{"status":"ok"}` |
| `/readyz` | all dependencies reachable | 200 | `{"status":"ok","checks":{"postgres":"ok","redis":"ok"}}` |
| `/readyz` | any unreachable, or stopping | 503 | `{"status":"unavailable","checks":{...}}` with `"unreachable"` for the failed ones |

Out of scope:

- `aion migrate` (spec 008) and `aion admin create` (spec 040).
- Any `/api/v1` route (spec 009), authentication and rate limiting.
- Checks of Hydra, SeaweedFS and Mailpit: added by the specs whose roles start to use them.
- What the roles will really do, metrics (spec 051), `make dev` and Dockerfiles (spec 016).

## User stories

- As an operator, I want each role to report liveness and readiness, so that it can be restarted or taken out of service.
- As the project owner, I want to start a role with one command, so that I can see it working.

## Acceptance criteria

- AC-007-01 — Given the binary, when it runs without a subcommand or with an unknown one, then it prints the available roles and exits with a non-zero code.
- AC-007-02 — Given a role, when it starts, then it listens on its address and logs its start as JSON with `service` and `role`.
- AC-007-03 — Given a running role, when `/healthz` is requested, then it answers 200 even if its dependencies are down.
- AC-007-04 — Given PostgreSQL and Redis reachable, when `/readyz` is requested, then it answers 200 with every check `ok`.
- AC-007-05 — Given a dependency unreachable or too slow, when `/readyz` is requested, then it answers 503 within a few seconds, naming the failed check.
- AC-007-06 — Given a running role, when it receives `SIGTERM` or `SIGINT`, then it finishes open requests, closes its connections and exits with code 0 within the shutdown grace.
- AC-007-07 — Given invalid or missing settings, or an address already in use, when a role starts, then it exits with a non-zero code and a message that names the problem without printing secrets.
- AC-007-08 — Given `domain/` and `app/` coverage below 80%, when CI runs, then it fails.

## Edge cases and errors

- A dependency that is down at start does not stop the role: it starts and reports not ready.
- Health responses never include error details, addresses or credentials.
- A second signal while stopping ends the process.

## Non-functional notes

- Security: health endpoints are public (§10.2) and listen on the local machine only by default.
- `AION_DATABASE_URL` and `AION_REDIS_URL` contain secrets: they have no default and are never logged.

## Traceability

| AC | Requirement | Test(s) |
|---|---|---|
| AC-007-01 | §7.2 | `TestAC_007_01_Usage` |
| AC-007-02 | §7.2, §14 | `TestAC_007_02_RoleStarts` |
| AC-007-03 | FR-045 | `TestAC_007_03_Liveness` |
| AC-007-04 | FR-045 | `TestAC_007_04_ReadyWithRealDependencies` |
| AC-007-05 | FR-045 | `TestAC_007_05_NotReady`, `TestAC_007_05_UnreachableDependencies` |
| AC-007-06 | NFR-012 | `TestAC_007_06_SignalsStopTheProcess`, `TestServeFinishesOpenRequests` |
| AC-007-07 | NFR-007 | `TestAC_007_07_StartFailures` |
| AC-007-08 | NFR-010 | `test_ac_007_08_coverage_gate` |

## Open questions

None.
