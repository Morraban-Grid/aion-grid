# Aion-Grid

Aion-Grid is a distributed asynchronous task orchestration and processing engine, built as a portfolio and learning
project. You publish a task through an HTTP API or a dashboard; the system stores it, queues it by priority, runs it
on a Go or a Python worker, retries it when it fails and shows what happened.

Version 1.0 runs on one machine with one command. It was built spec by spec (see [`specs/`](specs/)), and every
acceptance criterion has a test.

## Architecture

```mermaid
flowchart LR
    user([User]) --> web[Dashboard<br/>React + nginx]
    user --> api
    web --> api[api<br/>HTTP, OAuth2 scopes]
    web --> hydra[Ory Hydra<br/>login and tokens]
    api -->|task + outbox event,<br/>one transaction| pg[(PostgreSQL<br/>source of truth)]
    sched[scheduler<br/>outbox relay, cron, delayed,<br/>worker liveness] --> pg
    sched -->|enqueue| redis[(Redis<br/>Asynq queues)]
    redis --> worker[worker<br/>Go handlers]
    redis --> gw[gateway<br/>gRPC stream]
    gw <--> pyw[python-worker<br/>csv.process, image.resize]
    worker --> pg
    gw --> pg
    pyw --> s3[(SeaweedFS<br/>S3 files)]
    prom[Prometheus] -. scrapes /metrics .-> api
    prom -.-> sched
    prom -.-> worker
    prom -.-> gw
    graf[Grafana] --> prom
```

PostgreSQL is the source of truth: a task is published to the broker only through the outbox, so a crash never loses
or duplicates the enqueue. The code is one Go modular monolith (`api`, `scheduler`, `worker` and `gateway` are roles
of the same binary) with hexagonal modules checked by `go-arch-lint` in CI. The details are in
[`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md).

## Demo

You need Docker with Compose v2.20 or newer and GNU Make. The first start builds the images and takes several minutes.

```sh
make up
```

It ends by printing the address, the email and the password of the administrator:

```
Aion-Grid is up: http://localhost:5173
Email:    admin@aion.localhost
Password: ...  (AION_ADMIN_PASSWORD in .env)
Metrics:  http://localhost:3000
```

1. Open `http://localhost:5173` and log in.
2. On **Tasks**, press **New task**, choose `chaos.run`, press **Use an example** and **Submit**. The status goes by
   itself from `pending` to `running` to `succeeded`, with its attempt.
3. Submit another one with the payload `{"fail_permanently": true}`: it ends `failed`, with its last error.
4. Open **Queues** to see the jobs of each queue.
5. Open `http://localhost:3000` (no password to look): the dashboard "Aion-Grid" shows the workers, the tasks
   per second, the duration of the attempts, the queues and the API.

If another program already uses port 3000, add `AION_GRAFANA_PORT=3001` to `.env` and run `make up` again.

![The list of tasks](docs/images/tasks.png)
![A failed task with its error and its attempt](docs/images/task-detail.png)
![The Grafana dashboard](docs/images/metrics.png)

`make test-stack` checks the running system, and `make down` stops it keeping the data. The system is meant for one
machine: ports only on `127.0.0.1` and no TLS (ADR-0143).

## What 1.0 includes

- **Publishing tasks** with `POST /api/v1/tasks`: priorities, delayed tasks, timeouts, retries with backoff and
  idempotency keys.
- **Cron schedules**, **cancellation**, a **dead-letter queue** with retry and discard, and an **audit log**.
- **Go and Python workers.** The Python workers connect through a gRPC gateway and run `csv.process` and
  `image.resize` over files in S3.
- **Real-time events** (server-sent events) and **queue and worker** status.
- **OAuth2** with Ory Hydra, scopes, per-client and per-user **rate limits**, and users and roles for the dashboard.
- **A dashboard** with login, the tasks (list, detail, new task, cancel) and the queues.
- **Metrics** of each role in Prometheus format and one Grafana dashboard.
- **One command** (`make up`) for the whole system, with CI of 11 checks: lint, architecture, unit, integration,
  the stack and the images.

## What is not in 1.0

These are not done, and nothing here claims them:

- Kubernetes or any cluster deployment.
- Distributed tracing, and central log collection (logs are JSON on standard output).
- Load tests, and the numeric performance and availability targets of the specification (NFRs): they were not
  measured.
- Alerts, and the other dashboards of the design.
- Dashboard screens for workers, the dead-letter queue, cron schedules, users and OAuth2 clients; those are done
  through the API and the `aion admin` command.

They are planned after 1.0 in [`docs/ROADMAP.md`](docs/ROADMAP.md).

## Working on the code

Install the Git hooks once with `make setup`; `make help` lists every command. The main ones:

| Command | What it does |
|---|---|
| `make lint` | All the linters (Go, architecture, contract, Python, web) |
| `make test` | Go, Python and web tests and the checks of the repository |
| `make test-integration` | The integration tests (needs Docker) |
| `make generate` | Regenerate the code from `db/`, `api/` and `proto/` |
| `make dev-deps` | Only the dependencies (PostgreSQL, Redis, Hydra, S3), to run a role by hand |

The requirements, every endpoint and every setting are in the [reference](docs/REFERENCE.md). The rest of the
documentation: [specification](docs/SPEC.md), [architecture](docs/ARCHITECTURE.md), [roadmap](docs/ROADMAP.md),
[decisions](docs/adr/) and [contributing](docs/CONTRIBUTING.md).

## License

[MIT](LICENSE)
