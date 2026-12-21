# Aion-Grid

Aion-Grid is a distributed asynchronous task orchestration and processing engine, built as a
portfolio and learning project.

> **Work in progress** towards version 1.0 (see `docs/ROADMAP.md`).

## Try it

You need Docker with Compose v2.20 or newer and GNU Make.

```sh
make up     # builds and starts everything; the first time takes several minutes
make down   # stops it and keeps the data
```

`make up` ends by showing the address, `http://localhost:5173`, and the email and password of the administrator.
The password is generated once and kept in `.env` as `AION_ADMIN_PASSWORD`. To read what the services do:
`docker compose --env-file .env -f deploy/compose/docker-compose.yml --profile app logs`. It is meant for one
machine: ports only on `127.0.0.1` and no TLS (ADR-0143). `make dev-deps-reset` deletes all the data.

The metrics are on `http://localhost:3000`: the dashboard "Aion-Grid" of Grafana, open to read without a password
(to edit, the user `admin` and `AION_GRAFANA_PASSWORD` of `.env`). If another program uses port 3000, add
`AION_GRAFANA_PORT=3001` to `.env`. Each role publishes `/metrics` for Prometheus inside Compose (spec 051,
ADR-0144).

The rest of this file is for working on the code.

## Requirements

- Go 1.27.4
- GNU Make
- Python 3 (repository checks)
- Docker with Compose v2.20 or newer, and curl (local dependencies)
- gitleaks 8.30.1: `go install github.com/zricethezav/gitleaks/v8@v8.30.1`

The linters are downloaded by `make lint` at pinned versions; nothing else needs installing.

## Setup

Run `make setup` once after cloning. It activates the Git hooks, which remove AI attribution from
commit messages and reject commits that contain secrets.

## Commands

| Command | Description |
|---|---|
| `make help` | List the available commands |
| `make setup` | Activate the Git hooks (once per clone) |
| `make dev-deps` | Start the local dependencies |
| `make dev-deps-down` | Stop them, keeping data |
| `make dev-deps-reset` | Stop them and delete their data |
| `make test-deps` | Check the running dependencies |
| `make run ROLE=api` | Run one role locally |
| `make migrate` | Apply the migrations to the local database |
| `make generate` | Generate the code from `db/` and `api/` |
| `make test-integration` | Run the integration tests (needs Docker) |
| `make coverage` | Check the coverage of `domain/` and `app/` |
| `make images` | Build the container image `aion-grid/aion:dev` (needs Docker) |
| `make build` | Compile every package and create `bin/aion` |
| `make test` | Run the Go tests and the repository checks |
| `make lint` | Run all linters (`make lint-go`, `make lint-arch`) |

## Local dependencies

`make dev-deps` starts them and generates local secrets into `.env` on the first run.

| Service | Address |
|---|---|
| PostgreSQL | `127.0.0.1:5432` (change with `AION_DEV_POSTGRES_PORT` in `.env`) |
| Redis | `127.0.0.1:6379` |
| Ory Hydra (public / admin) | <http://127.0.0.1:4444> / <http://127.0.0.1:4445> |
| SeaweedFS S3 | <http://127.0.0.1:8333> |
| Mailpit (web / SMTP) | <http://127.0.0.1:8025> / `127.0.0.1:1025` |

`make dev-deps-down` stops them and keeps the data. `make dev-deps-reset` deletes the data.

## Running a role

With the local dependencies running, `make run ROLE=api` starts a role. The roles are `api`
(port 8080), `scheduler` (8081), `worker` (8082) and `gateway` (8083). Each one answers
`/healthz` and `/readyz`; `api` also serves the REST API. Stop it with Ctrl+C.

`gateway` also needs `AION_GATEWAY_TOKEN`, which `make dev-deps` writes to `.env`, and listens for the Python workers on
`127.0.0.1:50061` (`AION_GATEWAY_GRPC_ADDR`), see "The gateway of the Python workers".

## API

The contract of the REST API is `api/openapi.yaml`; the endpoints are added to it as they are
built. Errors are RFC 9457 Problem Details and every response of `aion api` carries
`X-Request-ID`.

Every endpoint under `/api/v1` needs an access token of Ory Hydra in `Authorization: Bearer
<token>`, except what is said otherwise; `/healthz` and `/readyz` are public. The token has to be
a JWT for the audience `aion-api` with the scope `tasks:read` (read tasks and task types) or
`tasks:write` (submit tasks); the dead letter queue has its own scopes, `dlq:read` and `dlq:write`
(ADR-0109), and the cron schedules `schedules:read` and `schedules:write` (ADR-0115), the audit log `audit:read` (ADR-0117), and the queues and workers `queues:read`, `queues:write` and `workers:read` (ADR-0122). A missing or wrong token gives 401, a missing scope gives 403 and
Hydra not answering gives 503 (ADR-0095, ADR-0096).

`GET /api/v1/task-types` lists the task types and the JSON Schema of their payloads.

`GET /api/v1/tasks/{id}`, `GET /api/v1/tasks` (filters `status`, `type`, `priority`, `created_from`,
`created_to`; pages with `limit` and `cursor`) and `GET /api/v1/tasks/{id}/executions` read tasks.
Every client sees every task (ADR-0093).

The dead letter queue holds the tasks that ended `failed` or `dead`. `GET /api/v1/dlq` lists them (scope
`dlq:read`; the filters of the task list except `priority`, and `status` is `failed` or `dead`).
`POST /api/v1/dlq/retry` puts tasks back in their queues with all their retries, and
`POST /api/v1/dlq/discard` cancels them (scope `dlq:write`). The body is `{"ids": [...]}` with 1 to 500
identifiers, or `{"filter": {"status", "type", "created_from", "created_to"}}`; `{"filter": {}}` is the
whole queue. One call changes at most 500 tasks, the oldest first; the answer lists what was `done`, what
was `skipped` with its reason (`not_found` or `not_in_dlq`) and how many tasks still `remaining`, so a
bulk action is repeated until it is 0 (ADR-0110).

`POST /api/v1/tasks/{id}/cancel` cancels a task (scope `tasks:write`). A task that waits (`pending`,
`scheduled`, `queued` or `retrying`) is cancelled at once and the answer is 200. A `running` task answers
202 and keeps running until its worker stops: the handler is asked to stop, and the task ends `cancelled`,
with no retry spent, unless the handler returns a result first (then it is `succeeded`). A task that
already ended answers 409, and an unknown one 404 (ADR-0111, ADR-0112).

`POST /api/v1/tasks` submits a task (run `make migrate` first); it belongs to the client of the
token (`client_id`) and so do its idempotency keys. Nothing runs tasks yet, so they stay `pending`.

### Publishing tasks

`aion scheduler` runs the outbox relay: every `AION_OUTBOX_POLL` (200 ms) it takes up to
`AION_OUTBOX_BATCH` (100) events, publishes each task to its Asynq queue (`go.<priority>` or
`py.<priority>`) and moves it from `pending` to `queued` (or to `scheduled` when `process_at` is in the
future). Run several schedulers if you want; each task is published once (ADR-0100).

A `scheduled` task becomes `queued` when its `process_at` comes: the scheduler checks every
`AION_OUTBOX_POLL`, and a worker that receives the job of a due task releases it itself, so a delayed task
runs even if the scheduler is stopped (ADR-0107). Nothing runs before its `process_at`.

### Cron schedules

A schedule creates a task by itself every time its cron expression says so. `POST /api/v1/schedules` stores
one (scope `schedules:write`) with a `name` (unique, 1 to 100 characters, not starting with `system.`), a
`cron_expr`, a `task_type`, and optionally a `timezone` (an IANA name, default `UTC`), a `payload` and a
`priority`. The expression has 5 fields (`minute hour day-of-month month day-of-week`, with lists, ranges and
steps) or is `@hourly`, `@daily`, `@weekly` or `@monthly`; there are no seconds and no `@every`, and it is read in
the time zone of the schedule. `GET /api/v1/schedules` and `GET /api/v1/schedules/{id}` read them (scope
`schedules:read`), `PATCH` changes some fields, `DELETE` removes a schedule (the tasks it made stay), and
`POST /api/v1/schedules/{id}/pause` and `/resume` stop and restart it.

```sh
curl -s -X POST http://127.0.0.1:8080/api/v1/schedules -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  -d '{"name":"morning-ping","cron_expr":"0 9 * * 1-5","timezone":"Europe/Madrid","task_type":"chaos.run","payload":{"sleep_ms":100}}'
```

Only one `aion scheduler` fires the ticks: the one that holds a PostgreSQL advisory lock. If it stops or loses
its connection, another one takes the lock within a poll (`AION_CRON_POLL`, default 1 s). A tick creates a
regular task for the client `cron:<name>`, with the same checks and the same outbox as `POST /tasks`. A tick that
is more than a minute late (nobody was the leader) is skipped, not made up for (ADR-0116).

### Audit log and retention

`GET /api/v1/audit` lists the audit entries, newest first (scope `audit:read`, ADR-0117). The filters are `entity`,
`entity_id`, `action`, `actor`, `from` and `to` (RFC 3339, both inclusive); `limit` (1 to 200, default 50) and `cursor`
page through the list as in the task list. Each entry has `id`, `entity`, `entity_id`, `action`, `from_state`,
`to_state`, `actor`, `reason` and `at`, and never the payload or the result of a task.

The built-in schedule `system.retention` creates every day at 03:00 UTC a task of the type `system.retention`, which a
Go worker runs. It deletes what is older than `AION_RETENTION_DAYS` (30): the tasks that ended (`succeeded`, `failed`,
`dead`, `cancelled`) with their executions, outbox events and idempotency keys, the audit entries, the outbox events
that were published, and the idempotency keys that expired. A task that has not ended is never deleted. The schedule can
be paused and moved, but not deleted or changed into something else (ADR-0118, ADR-0119).

### Queues and workers

`GET /api/v1/queues` shows the eight queues (`go.critical` to `go.low`, then `py.critical` to `py.low`) with the
number of tasks in each state of the broker (`pending`, `active`, `scheduled`, `retry`, `archived`), what was
processed and what failed today (UTC), and the age in seconds of the oldest pending task (scope `queues:read`,
ADR-0121). `POST /api/v1/queues/{name}/pause` stops the workers from taking tasks of a queue and `/resume` lets them
take tasks again (scope `queues:write`, ADR-0120): tasks that already run end normally, and new tasks are still
accepted and wait. Each call is written to the audit log. The pause is kept by Asynq in Redis (`asynq:{queue}:paused`);
if Redis loses its data the queues are active again, and `redis-cli del "asynq:{go.default}:paused"` resumes one by
hand. `GET /api/v1/workers` lists the workers, newest start first, with the filters `status` and `runtime` and the
same `limit` and `cursor` as the other lists (scope `workers:read`, ADR-0122).

### Real-time events

`GET /api/v1/events` is a stream of Server-Sent Events (scope `events:read`, ADR-0125). Each message has the `event`
`task.status_changed`, `worker.updated` or `queue.stats`, and as `data` the JSON `{"type", "at", "data"}`; it only
says that something changed, so read the details with the other endpoints. The events are published to the Redis
channel `aion:events` after the change was committed, and a failure to publish never fails the operation
(ADR-0123). A silent stream gets the comment `: heartbeat` every `AION_SSE_HEARTBEAT` (15 s); each API instance
serves at most `AION_SSE_MAX_CLIENTS` (1000) streams and answers 503 to the next one; a client that does not read is
closed. Nothing is replayed: a client that connects or reconnects gets only what happens after, and the event
`stream.reset` says that events may have been lost, so read the state again (ADR-0124). The scheduler publishes
`queue.stats` every `AION_EVENTS_QUEUE_POLL` (5 s) for the queues whose numbers changed. Try it with
`curl -N -H "Authorization: Bearer $TOKEN" http://localhost:8080/api/v1/events`.

### The contract of the Python workers

Python workers talk to the Worker Gateway over one gRPC stream, `aion.worker.v1.WorkerService/Connect`, described in
`proto/aion/worker/v1/worker.proto` (spec 035; `aion gateway` serves it since spec 036 and the Python worker that uses it comes in spec 037). The contract only
changes in compatible ways: add a field with a new number, never reuse or remove one, and mark a retired field
`reserved`. `make lint` runs `buf lint`, and CI runs `buf breaking` against `main`. `make generate` writes the Go code
(`internal/execution/adapters/grpc/gen`) and the Python code (`workers/python/aion_worker/gen`) with the tools of
fixed versions (it installs `grpcio-tools` in `bin/pyvenv`, so it needs `python3` with `venv` and internet the first
time); both are committed, and `make check-generate` fails when they do not match the `.proto`.

### The gateway of the Python workers

`aion gateway` takes the jobs of the `py.*` queues and gives each one to a connected Python worker, over the stream of the
contract above. Settings:

| Setting | Default | Meaning |
|---|---|---|
| `AION_GATEWAY_TOKEN` | none, required | The secret that the workers send as `authorization: Bearer <token>`; `make dev-deps` writes one to `.env` and it is never logged |
| `AION_GATEWAY_GRPC_ADDR` | `127.0.0.1:50061` | Where it listens; Windows reserves 50000 to 50059, so the local port is 50061 and Kubernetes uses `:50051` (ADR-0130) |
| `AION_GATEWAY_CONCURRENCY` | 100 | Jobs that it holds at once |

A worker sends `Register` first (a UUID as `worker_id`, at least one task type, concurrency of 1 or more) and then
`Heartbeat` every `AION_HEARTBEAT_INTERVAL`; a new session with the same `worker_id` replaces the old one. A job goes to the
worker with the most free slots, never above its concurrency. When no worker has a free slot for 2 s the job waits and is
delivered again after 10 s, without an attempt or a retry. A worker that closes its stream or is silent for
`AION_HEARTBEAT_MISSES` heartbeats is `lost`: its jobs end as `lost` and go back to the queue without spending a retry.
A stop sends `Shutdown{grace_seconds}`, waits for the jobs in flight and puts back the ones that do not finish.

### The Python worker

`workers/python` is the Python worker (spec 037): the package `aion_worker` with the SDK to write handlers, and the
command `python -m aion_worker`. `make python-env` installs uv (with pip, in `bin/uvenv`), Python 3.14 and the locked
dependencies in `bin/pyworker`; `make lint-python` runs ruff, mypy in strict mode and `uv lock --check`, `make test-python`
runs pytest with a coverage gate of 80%, and `make images` also builds `aion-grid/python-worker:dev`.

A handler is a function that gets the task and a context and returns JSON (or a `Result` with references to objects):

```python
from aion_worker import Cancelled, Context, PermanentError, Result, Task, handler

@handler("csv.process")
def process(task: Task, context: Context) -> Result:
    for row in rows(task.payload["file"]):
        context.raise_if_cancelled()          # a Cancel, a stop or a lost stream raises Cancelled
        if not valid(row):
            raise PermanentError("bad row")   # any other exception is a retryable failure
    return Result({"rows": 3}, refs=("s3://aion-files/out.csv",))
```

The handlers run in threads (ADR-0131) and stop cooperatively: the SDK never kills a thread, so a handler has to look at
`context.cancelled` (a `threading.Event`) or call `context.raise_if_cancelled()`; `context.deadline` and
`context.remaining()` tell the time that is left. The worker reads:

| Setting | Default | Meaning |
|---|---|---|
| `AION_GATEWAY_ADDR` | `127.0.0.1:50061` | The gateway (ADR-0130) |
| `AION_GATEWAY_TOKEN` | none, required | The token of the gateway; it is the one in `.env` |
| `AION_WORKER_ID` | a new UUID | The same id after a reconnection |
| `AION_WORKER_CONCURRENCY` | 4 | Handlers at once |
| `AION_SHUTDOWN_GRACE` | 30s | Time to finish on SIGTERM, SIGINT or `Shutdown` |
| `AION_LOG_LEVEL` | info | debug, info, warn or error |
| `AION_HANDLER_MODULES` | `aion_worker.handlers` | Modules to import, comma separated; they register the handlers |

A worker with no handler ends with exit code 2. The default modules bring `csv.process` and `image.resize`, so the worker also needs `AION_S3_ENDPOINT`, `AION_S3_ACCESS_KEY` and `AION_S3_SECRET_KEY`, and reads
`AION_S3_BUCKET` (`aion-files`) and `AION_MAX_FILE` (32MiB), like the Go worker. It sends a heartbeat every interval that the gateway says, and when the stream breaks it cancels its handlers and
connects again with the same id, waiting 1 s, 2 s, 4 s ... up to 30 s; a refused token ends it with code 1 (ADR-0133).

#### `csv.process`

It checks and aggregates a CSV file that is already in the bucket (upload it with any S3 client; Aion has no upload
route yet) and stores `result.csv` next to the other files of the task:

```json
{"type": "csv.process", "payload": {
  "input": "s3://aion-files/incoming/sales.csv",
  "columns": [{"name": "city", "type": "string", "required": true}, {"name": "amount", "type": "int"}],
  "delimiter": ",",
  "on_invalid": "fail",
  "group_by": ["city"],
  "aggregations": [{"op": "count", "as": "rows"}, {"op": "sum", "column": "amount", "as": "total"}]
}}
```

- The first line of the file is the header. The file is UTF-8; blank lines are ignored.
- `type` is `string`, `int`, `float` or `date` (`YYYY-MM-DD`). `op` is `count` (no `column`), `sum`, `avg` (numbers),
  `min` or `max` (numbers and dates). Empty optional values are left out; `count` counts rows.
- A bad row fails the task and the error names the line and the column, never the value. With `"on_invalid": "skip"`
  bad rows are left out and counted.
- Without `aggregations`, `result.csv` has the valid rows with the declared columns (`group_by` then has no effect).
  The output is always separated by commas.
- The result of the task is `file` (the reference of `result.csv`), `rows_read`, `rows_valid`, `rows_invalid`,
  `invalid_lines` (the first 100) and `output_rows`.

#### `image.resize`

It resizes a JPEG, PNG or WebP image that is already in the bucket and stores the result:

```json
{"type": "image.resize", "payload": {
  "input": "s3://aion-files/incoming/photo.jpg",
  "width": 400, "height": 400,
  "mode": "fill",
  "format": "webp",
  "quality": 80
}}
```

- `mode`: `fit` (default) keeps the proportions inside the box and needs `width` or `height`; `fill` covers the box and
  cuts the center; `stretch` gives the box even if the image is deformed. The last two need both sides (1 to 10000).
- The image is never enlarged unless `"allow_upscale": true`.
- `format` is `jpeg`, `png` or `webp` (by default the one of the input, decided by its content); `quality` (1 to 100, 85)
  applies to `jpeg` and `webp`. Transparency goes on white in `jpeg`.
- The photo is turned as its EXIF orientation says and its metadata (with the location) is removed; the color profile
  stays.
- Animated images and images of more than 40 million pixels fail the task.
- The output is `result.jpg`, `result.png` or `result.webp`, and the result of the task is `file`, `format`, `width`,
  `height`, `size`, `source_width` and `source_height`.

### Running tasks

`aion worker` takes the jobs of the `go.*` queues, up to `AION_WORKER_CONCURRENCY` (10) at a time, with
the weights of `AION_QUEUE_WEIGHTS`. Each attempt is recorded, and the task ends `succeeded`,
`retrying`, `failed` or `dead`. On SIGTERM the worker takes no more jobs, waits for the running tasks, and returns the ones
that did not finish to their queue without spending a retry. The whole stop fits in `AION_SHUTDOWN_GRACE`
(30 s): the handlers get the grace minus 8 s kept for saving, and `/readyz` answers 503 while it lasts (spec 030). Tasks of a type
without a handler wait in their queue (ADR-0101).

A failed attempt that can be retried waits before the next one: a random time between 0 and
`min(AION_RETRY_CAP, AION_RETRY_BASE × 2^(n-1))` for retry `n` (defaults 2 s and 10 min; full jitter,
ADR-0108). An attempt that exceeds the timeout of its task (each type has a default and a maximum) is
recorded with the outcome `timeout` and retried like any other failure. A permanent error, or a task without retries left, is not retried.

`chaos.run` is a test task. Its payload says how it behaves: `sleep_ms`
(wait), `fail_times` (fail the first N attempts), `fail_permanently` (fail without retries), `panic` and
`ignore_cancellation`. `{}` succeeds at once.

`email.send` sends one message: `to` (1 to 10 addresses), `subject`, `text` and optionally `html`. The
worker uses `AION_SMTP_ADDR` (`127.0.0.1:1025`, the Mailpit of `make dev-deps`; read the messages at
http://localhost:8025) and `AION_SMTP_FROM`. There is no login or TLS (ADR-0105).

`report.pdf` makes a PDF from a `title` and 1 to 50 `sections`. A section has an optional `heading`,
`paragraphs` and a `table` (up to 8 `columns` and 500 `rows`, each row with one cell per column); it needs
paragraphs, a table or both. The pages are A4 with numbers, long tables repeat their header, and the file
is `s3://aion-files/<task_id>/report.pdf`. Only Latin, Greek and Cyrillic letters are drawn; other
characters, such as emoji or Chinese, are skipped (ADR-0106). `aion worker` needs the settings of the file
storage to start; `make run` gives it the ones of `make dev-deps`.

Every worker registers itself in the table `workers` (id, host, queues, concurrency, `active`), sends a
heartbeat every `AION_HEARTBEAT_INTERVAL` (10 s) with the number of attempts it runs, is `draining` while it
stops and `stopped` when it is done. The scheduler marks `lost` the workers that miss
`AION_HEARTBEAT_MISSES` (3) heartbeats; a lost worker that beats again is `active` again, and the `lost`
and `stopped` ones are deleted after `AION_WORKER_RETENTION` (24 h). Marking a worker does not touch its
tasks: Asynq returns them to the queue when their lease expires (ADR-0113, ADR-0114).

### Files of tasks

Handlers keep large files in SeaweedFS and put their references (`s3://aion-files/<task_id>/<name>`)
in the result (ADR-0103). The connection is set with `AION_S3_ENDPOINT`, `AION_S3_ACCESS_KEY`,
`AION_S3_SECRET_KEY`, `AION_S3_BUCKET` and `AION_MAX_FILE` (32 MiB). Only `report.pdf` uses it, and
clients cannot download files through Aion.

### Dashboard users

The people who will log in to the dashboard are stored by Aion (spec 040, ADR-0137). Create the first administrator
with the database migrated:

```sh
AION_DATABASE_URL=... bin/aion admin create --email you@example.com
```

It asks for the password twice without showing it; without a terminal it reads one line of the standard input. A
password has 12 to 128 characters and is not the email; it is stored as an argon2id hash.

`GET` and `POST /api/v1/users` and `PATCH /api/v1/users/{id}` list, create, promote, demote, deactivate and reactivate
users. They need a user token with the role `admin` of a user who is still an active admin; machine clients are refused.
The last active admin cannot be demoted or deactivated.

### Login of the dashboard

Aion answers the login, consent and logout challenges of Hydra under `/api/v1/auth` (spec 041, ADR-0138); the screens
come with specs 042 and 043. `make dev-deps` registers the dashboard in Hydra as the public PKCE client
`aion-dashboard`, which `bin/aion admin dashboard-client` also does.

- A login is remembered for 8 hours. Tokens last 15 minutes and there are no refresh tokens.
- An `admin` gets every scope and a `viewer` only those that read. A role change reaches the next token.
- At most 5 password attempts per minute for each address and email. `X-Forwarded-For` is only read from
  `AION_TRUSTED_PROXIES`.
- In the audit log, the idempotency keys and the rate limit (`AION_RATE_LIMIT_USER`, 20 requests per second) the
  client is the user. `GET /api/v1/auth/me` answers who it is.

### The dashboard

The web application is in `web/` (spec 042): React and TypeScript, built with Vite and pnpm. Its screens arrive with
specs 043 to 050. It needs Node.js 22.22 or newer; pnpm and the packages are installed inside the project.

```sh
make dev-deps           # Hydra and the rest
make run ROLE=api       # in one terminal
make dev-web            # in another: http://localhost:5173
```

The browser sees one address (ADR-0139): `/api` goes to the API and `/oauth2`, `/.well-known` and `/userinfo` to Hydra,
so that the issuer of the tokens is `http://localhost:5173`. Set `AION_WEB_API_URL` and `AION_WEB_HYDRA_URL`, without
a path, to forward elsewhere. `make lint-web` and `make test-web` check the code; `make images` builds
`aion-grid/web:dev`, nginx without root on port 8080 with `GET /healthz`, which needs both variables and is tested with
`make test-web-image`. Behind it, set `AION_TRUSTED_PROXIES` on the API to the network of nginx, so that login attempts
are counted by the address of the person. The client of the API is generated from the contract by `make generate`.

### Logging in to the dashboard

The dashboard asks for a login (spec 043). The token stays in memory and is renewed in a hidden frame (ADR-0141), so
reloading asks Hydra again, without a password while the session of 8 hours lasts. To check it by hand:

1. `make dev-deps`, then `make migrate`.
2. `sh deploy/compose/run.sh admin create --email you@example.com` (after `make build`) and type a password twice.
3. `make run ROLE=api` in one terminal and `make dev-web` in another.
4. Open `http://localhost:5173/tasks` with a browser: the login appears. A wrong password is refused; the right one
   opens Tasks, with your email and role.
5. Reload the page: no password is asked. Wait 15 minutes: the page stays logged in.
6. Press the logout button: the login appears, and reloading keeps asking for the password.

### Tasks and queues in the dashboard

`/tasks` lists and filters the tasks and `/queues` shows the eight queues; both change on their own (ADR-0142). An
administrator can also submit and cancel tasks and pause and resume queues. "Processed" and "failed" today are the
counters of the broker: a task that fails for good counts as processed there and shows `failed` in its detail.

To check it by hand with the whole system, do the steps of "Logging in to the dashboard" and also:

1. In two more terminals, `make run ROLE=scheduler` and `make run ROLE=worker`.
2. On `/tasks`, press **New task**, choose `chaos.run`, press **Use an example** and **Submit**: the status goes to
   `succeeded` without reloading, with one attempt.
3. Submit `{"sleep_ms": 40000}` and press **Cancel task**: it ends as `cancelled`.
4. Submit `{"fail_permanently": true}`: it ends as `failed` with its error.
5. On `/queues`, pause and resume a queue.

### Rate limit

Each client (`client_id` of the token) can send `AION_RATE_LIMIT_CLIENT` requests per second, with a
burst (default `50:100`: 50 per second, up to 100 at once). Answers carry `RateLimit-Limit` (the
burst), `RateLimit-Remaining` and `RateLimit-Reset` (seconds until the bucket is full). Over the
limit the answer is 429 with `Retry-After` in seconds (ADR-0097). The count is kept in Redis, so
all replicas share it; when Redis cannot be reached requests are accepted and a warning is logged.
`/healthz` and `/readyz` have no limit.

### Getting a token

With `make dev-deps` running, register a client once (Hydra's admin API is on port 4445) and ask
for a token with the audience:

```sh
docker compose --env-file .env -f deploy/compose/docker-compose.yml exec hydra \
  hydra create oauth2-client --endpoint http://127.0.0.1:4445 --name my-client \
  --grant-type client_credentials --scope "tasks:read tasks:write dlq:read dlq:write schedules:read schedules:write audit:read queues:read queues:write workers:read" --audience aion-api \
  --token-endpoint-auth-method client_secret_post

curl -s http://127.0.0.1:4444/oauth2/token -d grant_type=client_credentials \
  -d client_id=<id> -d client_secret=<secret> -d scope="tasks:read tasks:write dlq:read dlq:write schedules:read schedules:write audit:read queues:read queues:write workers:read" -d audience=aion-api
```

```sh
curl -i http://127.0.0.1:8080/api/v1/tasks \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' -H 'Idempotency-Key: example-1' \
  -d '{"type":"chaos.run","payload":{"sleep_ms":100}}'
```

The API reads the keys of Hydra from `AION_AUTH_JWKS_URL` when the first token arrives and again,
at most every 10 seconds, when a token names an unknown key. `AION_AUTH_ISSUER` has to be the
`iss` that Hydra writes in its tokens.

## Container image

`make images` builds `aion-grid/aion:dev`: only the static `aion` binary on a distroless base, running as
user 65532 (`deploy/docker/aion.Dockerfile`, ADR-0098). It has no default role and no `AION_*`
settings, and a role listens on 127.0.0.1 unless told otherwise, so set the address when you run it:

```sh
docker run --rm -p 8080:8080 -e AION_HTTP_ADDR=0.0.0.0:8080 \
  -e AION_DATABASE_URL=... -e AION_REDIS_URL=... aion-grid/aion:dev api
```

It works with `--read-only` and `--cap-drop ALL`. CI builds it and scans it with Trivy; the image is not
published yet.

## Database

With the local dependencies running, `make migrate` creates or updates the tables. `bin/aion
migrate status` and `bin/aion migrate down` need `AION_DATABASE_URL`. `down` deletes the data
held by what it reverts.

## Documentation

- [Specification](docs/SPEC.md)
- [Architecture](docs/ARCHITECTURE.md)
- [Roadmap](docs/ROADMAP.md)
- [Architecture decision records](docs/adr/)

## License

[MIT](LICENSE)
