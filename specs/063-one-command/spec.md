# 063 — The whole system with one command
Status: In progress
Phase: 6 · Requirements: NFR-007, NFR-010 · ADRs: ADR-0140, ADR-0143

## Context and goal

To try Aion-Grid today a person starts the dependencies, the migrations, an administrator and several processes by
hand. This feature starts all of it with `make up` on a machine that has Docker and make.

## Scope

In scope:

- The services `api`, `scheduler`, `worker`, `gateway`, the Python worker and the dashboard in Docker Compose, with
  the migrations, the client of the dashboard and the first administrator run on the way.
- `make up` and `make down`.
- `aion admin create --if-missing`.
- A check of the whole system in CI and the documentation.

Out of scope:

- Production: TLS, backups, scaling, Kubernetes (after 1.0). Published images (062). Metrics and Grafana (051).
  Example data.

## User stories

- As someone who looks at the project, I want to run one command and use it in my browser.

## Acceptance criteria

- AC-063-01 — Given a fresh clone with Docker and make, when `make up` ends with code 0, then the dashboard answers
  on `http://localhost:5173` and every service runs; no Go, Node or Python is needed on the machine.
- AC-063-02 — Given the first run, then the secrets are written to `.env` (mode 600), the administrator
  `admin@aion.localhost` exists with a random password, and the command says the address, the email and where the
  password is, and shows it.
- AC-063-03 — Given a second `make up`, then it succeeds, keeps the data and the passwords, and does not fail
  because the administrator exists.
- AC-063-04 — Given `aion admin create --if-missing` with an email that exists, then nothing changes and the code is
  0; without the option it still fails.
- AC-063-05 — Given the system up, when the administrator logs in and submits a `chaos.run` task, then it reaches
  `succeeded`.
- AC-063-06 — Given the system up, then a Go worker and a Python worker are active.
- AC-063-07 — Given the system up, then only ports on 127.0.0.1 are published, and the secrets are not in the images
  nor in the logs. The access key of the file storage is a name, not a secret.
- AC-063-08 — Given `make down`, then every container stops and the data stays; `make dev-deps` still starts only
  the dependencies.
- AC-063-09 — Given a pull request, then CI starts the whole system and runs the checks of 05 and 06.

## Edge cases and errors

- A port in use, or Docker not running, ends with the message of Docker and a non-zero code.
- A service that does not become ready makes `make up` fail and say how to read its logs.
- `AION_DEV_POSTGRES_PORT` in `.env` still moves the port of PostgreSQL.

## Traceability
| AC | Requirement | Test(s) |
|---|---|---|
| AC-063-01 | NFR-010 | `tests/stack/test_stack.py` `test_ac_063_01_the_dashboard_answers`; CI job `test-stack` |
| AC-063-02 | NFR-007 | `tests/repo/test_compose.py` `test_ac_063_02_password_of_the_administrator`; checked by hand with `make up` |
| AC-063-03 | NFR-010 | checked by hand: a second `make up` keeps `.env` and passes `make test-stack` |
| AC-063-04 | NFR-010 | `TestAC_040_Users` and `TestAC_040_04_TheCommandFailsWithoutThePassword` |
| AC-063-05 | NFR-010 | `tests/stack/test_stack.py` `test_ac_063_05_a_task_succeeds` |
| AC-063-06 | NFR-010 | `tests/stack/test_stack.py` `test_ac_063_06_both_workers_are_active` |
| AC-063-07 | NFR-007 | `tests/repo/test_compose.py` `test_ac_063_07_local_ports_and_no_secrets`; `tests/stack/test_stack.py` `test_ac_063_07_the_secrets_are_not_in_the_logs` |
| AC-063-08 | NFR-010 | `tests/repo/test_compose.py` `test_ac_063_08_dev_deps_leaves_the_services_of_aion_out`; checked by hand with `make down` and `make dev-deps` |
| AC-063-09 | NFR-010 | CI job `test-stack` |

## Open questions
- None.
