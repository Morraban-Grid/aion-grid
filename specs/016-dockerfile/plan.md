# 016 — Plan

## Modules and layers touched

No Go module changes. New files: `deploy/docker/aion.Dockerfile`, `.dockerignore`. Changed:
`Makefile` (`make images`), `.github/workflows/ci.yml` (job `image`), `README.md`, a new
integration test in `cmd/aion`, and a repository check in `tests/repo`.

## Domain changes (entities, states, errors)

None.

## Ports (new/changed interfaces)

None.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

None.

## Data changes (migrations)

None. The image runs the migrations that are embedded in the binary (`db/migrations/embed.go`).

## The image

`deploy/docker/aion.Dockerfile`:

1. `# syntax` is not used; the build needs only BuildKit, which is the default of Docker 23+.
2. Stage `build`: `golang:1.27.4-alpine@sha256:70bd7dde…` (digest read on 2026-12-06). It copies
   `go.mod` and `go.sum`, runs `go mod download` with a BuildKit cache mount, then copies the
   sources and runs
   `CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/aion ./cmd/aion`, with cache mounts
   for the module and build caches.
3. Final stage: `gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87…` (user 65532).
   `COPY --from=build /out/aion /aion`, `USER 65532:65532`, `ENTRYPOINT ["/aion"]`, no `CMD`
   (the role is given at start), `EXPOSE 8080`. No `ENV`, no `HEALTHCHECK` (ADR-0098).
4. The tags stay in a comment next to each digest so a person can read them.

`.dockerignore` sends only what the build needs: it excludes everything (`*`) and re-includes
`go.mod`, `go.sum`, `cmd`, `internal`, `db`, `api` (the generated code and the contract are used by
Go packages that embed or import them). `.git`, `.env`, `docs`, `specs`, `tests`, `deploy`, `bin`
never enter the context.

`make images`: checks that `docker` exists (clear message otherwise) and runs
`docker build -f deploy/docker/aion.Dockerfile -t aion-grid/aion:dev .`.

## CI

New job `image` in `ci.yml`, on `ubuntu-24.04`, with the same permissions as the others
(`contents: read`):

- `actions/checkout` at the commit already used by the other jobs.
- `make images`.
- `aquasecurity/trivy-action@ed142fd0673e97e23eac54620cfb913e5ce36c25 # v0.36.0` with
  `image-ref: aion-grid/aion:dev`, `version: v0.70.0` (Trivy itself), `severity: CRITICAL`,
  `ignore-unfixed: true`, `exit-code: 1`, `vuln-type: os,library`, `format: table`.
- A second Trivy step (same action) with `severity: HIGH,CRITICAL`, `ignore-unfixed: false`,
  `exit-code: 0`, so that the log shows what is open without failing.

`test-integration` already has Docker, so the image tests run there too.

## API / contract changes (openapi.yaml, proto)

None.

## Dependencies added (exact versions, license)

No new Go dependency. `github.com/moby/moby/api` v1.56.1 (Apache-2.0, already in the graph through testcontainers) becomes direct, only for the test that sets the host configuration of a container. Build images, pinned by digest and updated by hand (ADR-0073):
`golang:1.27.4-alpine` (BSD-3-Clause) and `gcr.io/distroless/static-debian13:nonroot`
(Apache-2.0). CI tools: `aquasecurity/trivy-action` v0.36.0 and Trivy v0.70.0 (Apache-2.0).
All free and open source.

## Observability (metrics, logs, spans)

Nothing new. The container writes the JSON logs of the binary to stdout.

## Test plan (unit / integration / contract / E2E per AC)

Integration tests in `cmd/aion/image_integration_test.go` (tag `integration`). A helper builds
the image once per test run with `docker build` through `os/exec` (tag `aion-grid/aion:test`) and
starts containers with testcontainers from that tag.

- AC-016-01: `TestAC_016_01_Image` (`docker build` succeeds; `docker image inspect` shows user
  `65532:65532`, entrypoint `["/aion"]`, no `Cmd`, no `Healthcheck`, no `AION_*` variable).
- AC-016-02: `TestAC_016_02_Usage` (no arguments and `bogus`: exit code 2, output names the roles).
- AC-016-03: `TestAC_016_03_ReadOnlyWithoutCapabilities` (role `api`, `AION_HTTP_ADDR=0.0.0.0:8080`,
  the URLs of Postgres and Redis point to a port that is closed, `ReadonlyRootfs`, `CapDrop ALL`,
  `no-new-privileges`; `/healthz` 200 and `/readyz` 503).
- AC-016-04: `TestAC_016_04_Sigterm` (stop with SIGTERM; exit code 0 within 10 s; the log has
  `stopped`).
- AC-016-05: `TestAC_016_05_MigrateInImage` (Postgres container on a shared Docker network, the
  image runs `migrate up`, then the tables of `createdTables` exist).
- AC-016-06: `TestAC_016_06_OnlyTheBinary` (`docker create` and `docker export` into a tar; the
  list holds `aion`, no `.env`, `.git`, `docs`, `specs`, `internal`, `cmd`, `go.mod`, or any
  `.go` file; `aion` is the only regular file outside the base paths, which are the ones of
  distroless: `etc`, `usr`, `home`, `root`, `tmp`, `var`, `run`, `sys`, `proc`, `dev`, `lib`,
  `bin`, `sbin`, `opt`, `srv`, `mnt`, `media`, `boot`).
- AC-016-07: `TestAC_016_07_Pinned` (python, `tests/repo/test_image.py`: every `FROM` has
  `@sha256:` with 64 hex digits, a comment with the tag, and no `latest`).
- AC-016-08: `TestAC_016_08_CIJob` (python, same file: `ci.yml` has the job `image`, uses
  `make images` and the Trivy action with `severity: CRITICAL`, `exit-code: 1`; the existing
  test of pinned actions covers the commit pins). The job itself running green in CI is the real
  proof.
- AC-016-09: `TestAC_016_09_MakeImages` (integration: `make images` creates `aion-grid/aion:dev`,
  `docker image inspect` finds it).
- The check `make test` and the coverage gate are unchanged (no new `domain` or `app` code).

## Risks and rollback

- Docker build time in CI: BuildKit cache mounts help only inside one run; a cold build is about
  one to two minutes. If it is too slow, cache with `type=gha` later.
- A new CRITICAL with a fix in a base image turns `image` red; the fix is a new digest (by hand).
- The Trivy database is downloaded in CI; if the download fails, the job fails and is rerun.
- Rollback: delete the job `image`; nothing else depends on it until it is a required check.

## Commits

1. `docs: add plan and tasks for 016`
2. `test(deploy): add image tests`
3. `feat(deploy): add the Dockerfile and make images`
4. `ci: build and scan the image`
