# 005 — Local dependencies with Docker Compose

Status: In progress
Phase: 0 · Requirements: NFR-007, NFR-014, NFR-015 · ADRs: ADR-0023, ADR-0027, ADR-0035, ADR-0036, ADR-0048, ADR-0062, ADR-0068, ADR-0074, ADR-0075, ADR-0076

## Context and goal

Aion-Grid needs a database, a broker, an identity server, object storage and a mail server. This
feature starts all of them locally with one command, so that later specs can build against them.

## Scope

In scope:

- `deploy/compose/docker-compose.yml` with PostgreSQL 18, Redis 8, Ory Hydra v26.2.0 (ADR-0075), SeaweedFS and
  Mailpit, on the ports of §17. The PostgreSQL port can be changed with
  `AION_DEV_POSTGRES_PORT` (ADR-0076).
- PostgreSQL databases `aion` and `hydra` on the same instance.
- Hydra configuration in `deploy/hydra/`: JWT access tokens, its schema migrations, and the login
  and consent URLs of the dashboard (`http://localhost:5173/auth/...`).
- The SeaweedFS bucket `aion-files`.
- `make dev-deps` (start and wait until healthy), `make dev-deps-down` (stop, keeping data),
  `make dev-deps-reset` (stop and delete data) and `make test-deps` (checks against the running
  services).
- A CI job `dev-deps` that starts the services and runs `make test-deps`, added to the checks that
  protect `main`.
- Random local passwords and keys, generated into `.env` by `make dev-deps` when missing; existing values are never overwritten (ADR-0074).
- `.env.example` and README updates.

Out of scope:

- The observability services (Phase 6) and `make dev` (needs the application roles).
- The login and consent screens themselves (specs 041 and 043).
- Database tables (spec 008), OAuth2 clients and users (specs 014 and 040).
- Kubernetes (Phase 7).

## User stories

- As the project owner, I want one command that starts every dependency, so that I do not install them one by one.
- As Claude Code, I want predictable local services, so that later specs can be tested against them.

## Acceptance criteria

- AC-005-01 — Given Docker is running, when `make dev-deps` runs, then it returns only after the five services are healthy; running it again also succeeds.
- AC-005-02 — Given the services, when PostgreSQL is queried, then it is version 18 and has the databases `aion` and `hydra`.
- AC-005-03 — Given the services, when Redis is queried, then it is version 8 and answers.
- AC-005-04 — Given the services, when Hydra is queried, then the public (4444) and admin (4445) APIs are ready and a client-credentials token issued by it is a JWT.
- AC-005-05 — Given the services, when a file is written to the bucket `aion-files` through the S3 API (8333), then it can be read back.
- AC-005-06 — Given the services, when an email is sent to port 1025, then Mailpit shows it on port 8025.
- AC-005-07 — Given the services are stopped with `make dev-deps-down` and started again, then previously written database data is still there.
- AC-005-08 — Given the compose file, when it is inspected, then every image has an exact version and every published port is bound to `127.0.0.1` only.
- AC-005-09 — Given the repository, when it is inspected, then it contains no password or key; local secrets live only in the git-ignored `.env`.

## Edge cases and errors

- Docker not running, or a port already in use: `make dev-deps` fails with the message of Docker.
- Changing a password after the data was created has no effect on PostgreSQL; `make dev-deps-reset` is needed.
- Tests that create data use their own names and remove them; they never delete the owner's data.
- The first run downloads the images and takes several minutes.

## Non-functional notes

- Security: services are reachable only from the local machine. Hydra runs without TLS, which is acceptable for local development only.
- All images are free and open source. MinIO is excluded (ADR-0023).

## Traceability

| AC | Requirement | Test(s) |
|---|---|---|
| AC-005-01 | NFR-015 | `test_ac_005_01_up_is_healthy` |
| AC-005-02 | ADR-0035 | `test_ac_005_02_postgres` |
| AC-005-03 | ADR-0036 | `test_ac_005_03_redis` |
| AC-005-04 | ADR-0027 | `test_ac_005_04_hydra_jwt` |
| AC-005-05 | ADR-0023 | `test_ac_005_05_s3` |
| AC-005-06 | ADR-0068 | `test_ac_005_06_mail` |
| AC-005-07 | ADR-0048 | `test_ac_005_07_data_persists` |
| AC-005-08 | NFR-007, NFR-014 | `test_ac_005_08_pinned_and_local` |
| AC-005-09 | NFR-007 | `test_ac_005_09_no_secrets` |

## Open questions

None.
