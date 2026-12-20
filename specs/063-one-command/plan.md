# 063 — Plan

## Modules and layers touched

- `deploy/compose/docker-compose.yml`: the services of Aion behind the profile `app`.
- `deploy/compose/generate-env.sh`: the password of the first administrator.
- `Makefile`: `up` and `down`.
- `cmd/aion/admin.go`: `admin create --if-missing`.
- `.github/workflows/ci.yml`: a job that starts the whole system.

## Domain changes (entities, states, errors)

None.

## Ports (new/changed interfaces)

None. The command tells a taken email from another error by the kind of the error of `identity`.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

None.

## Data changes (migrations)

None.

## Services

| Service | Image | Runs |
|---|---|---|
| `migrate`, `dashboard-client`, `admin` | `aion-grid/aion:dev` | once, in that order where one needs the other |
| `api`, `scheduler`, `worker`, `gateway` | `aion-grid/aion:dev` | always |
| `python-worker` | `aion-grid/python-worker:dev` | always |
| `web` | `aion-grid/web:dev` | always, on `127.0.0.1:5173` |

- Inside the network the API reads the keys from `http://hydra:4444` and the issuer stays
  `http://localhost:5173`, the address of the browser.
- The image of aion has no shell, so the health check of `web` asks `/readyz` of the API through the network.
  `docker compose up --wait` waits for it.
- The administrator gets its password on the standard input, never as an argument.
- `make dev-deps` does not name the profile, so it starts what it starts today.

## Error handling and idempotency

- `make up` can run again: migrations and the dashboard client are already idempotent and the administrator is
  made with `--if-missing`.
- A failure names the command that shows the logs.

## Observability (logs, metrics, spans)

No new logs; the existing JSON logs are read with `docker compose logs`.

## Test strategy

| AC | Tests |
|---|---|
| 04 | Go unit and integration tests of the command |
| 02, 07, 08 | `tests/repo`: the Compose file publishes only on 127.0.0.1, the profile, the targets of make |
| 01, 03, 05, 06 | `tests/stack` (standard library of Python), run after `make up`: logs in, submits a task, reads the workers |
| 09 | the job `test-stack` in CI |

## New dependencies (pinned versions and license)

None.

## Risks

- Ports taken on the machine: the same ports as `make dev-deps`, and the message of Docker says which.
- A first `make up` builds three images and takes several minutes.
- The CI job makes each pull request longer.
