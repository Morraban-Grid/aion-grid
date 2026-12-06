# 016 — Dockerfile for `aion` and image scan in CI
Status: Draft
Phase: 1 · Requirements: NFR-008 · ADRs: ADR-0052, ADR-0073, ADR-0098

## Context and goal

`aion` is one binary that runs every role, but today it only runs from the source. This feature
packages it in one small container image that runs without root, and makes CI build the image and
scan it for vulnerabilities on every change. It closes Phase 1.

## Scope

In scope:

- `deploy/docker/aion.Dockerfile` (two stages) and a `.dockerignore`.
- An image that holds only the `aion` binary on a distroless base, runs as user 65532 and works
  with a read-only root filesystem (ADR-0098).
- `make images`, which builds it locally.
- A job `image` in `.github/workflows/ci.yml` that builds the image and scans it with Trivy.
- Integration tests that build and run the image.
- The README says how to build and run it.

Out of scope:

- Publishing the image to GHCR and tagging releases (later work on releases).
- The images of the Python worker and the dashboard (specs 037 and 042).
- Compose services and Kubernetes manifests that use the image (specs 057 and later).
- Signing the image and a software bill of materials.

## User stories

- As an operator, I want one image for every role, so that I run the same artifact in every
  environment.
- As a security reviewer, I want the image to contain only the binary, run without root and be
  scanned in CI, so that a serious vulnerability does not reach `main` unnoticed.

## Acceptance criteria

- AC-016-01 — Given the repository, when the image is built, then the build succeeds and the image runs as user 65532 with `aion` as its entrypoint and without a default role.
- AC-016-02 — Given the image, when it runs without arguments or with an unknown role, then it prints the usage and exits with code 2, as the binary does.
- AC-016-03 — Given the role `api` with `AION_HTTP_ADDR=0.0.0.0:8080` and dependencies that cannot be reached, when it runs with a read-only root filesystem and without Linux capabilities, then `/healthz` answers 200 and `/readyz` answers 503.
- AC-016-04 — Given the image running `api`, when it receives SIGTERM, then it stops with exit code 0 within a few seconds.
- AC-016-05 — Given a PostgreSQL database, when the image runs `migrate up`, then the tables are created, because the migrations are inside the binary.
- AC-016-06 — Given the image, when its files are listed, then it holds no `.env`, `.git`, source, tests or documents of the repository; only the binary and the files of the base.
- AC-016-07 — Given the Dockerfile, when it is read, then both base images are pinned by digest, and the build does not depend on the Docker version of the machine.
- AC-016-08 — Given a pull request, when CI runs, then the job `image` builds the image and Trivy fails it on CRITICAL vulnerabilities that have a fix, and the actions it uses are pinned by commit.
- AC-016-09 — Given a clone of the repository, when `make images` runs, then the image `aion-grid/aion:dev` exists.

## Edge cases and errors

- The build uses the module files and `go build` only; it does not run the tests or `go generate`
  (the generated code is in the repository).
- The binary is static (`CGO_ENABLED=0`) and has no debug symbols; paths are trimmed.
- Without Docker, `make images` stops with a clear message, and the integration tests that need
  it fail as the other integration tests do.
- The image sets no secrets and no `AION_*` setting; the container gets them at start.
- A new vulnerability in a base image can fail the job without a change in the repository; the fix
  is to update the digest by hand (ADR-0073).

## Non-functional notes

- Security: non-root, no shell, no package manager, read-only root filesystem (NFR-008).
- Performance: the build uses the module cache of BuildKit; the final image is a few tens of MB.
- Observability: nothing new; the image logs as the binary does.

## Traceability
| AC | Requirement | Test(s) |
|---|---|---|
| AC-016-01 | NFR-008 | (to be named in the implementation) |
| AC-016-02 | NFR-008 | (to be named in the implementation) |
| AC-016-03 | NFR-008 | (to be named in the implementation) |
| AC-016-04 | NFR-008 | (to be named in the implementation) |
| AC-016-05 | NFR-008 | (to be named in the implementation) |
| AC-016-06 | NFR-008 | (to be named in the implementation) |
| AC-016-07 | NFR-008 | (to be named in the implementation) |
| AC-016-08 | NFR-008 | (to be named in the implementation) |
| AC-016-09 | NFR-008 | (to be named in the implementation) |

## Open questions
- None.
