# ADR-0098 — Container image of `aion`: distroless, built and scanned in CI, not published
Status: Accepted
Date: 2026-12-06
## Context
Spec 016 packages the `aion` binary. NFR-008 asks for images without CRITICAL vulnerabilities and
SPEC section 11 for non-root, read-only root filesystem and distroless or minimal bases. CI already
has ADR-0052 (GHCR, Trivy) as a direction, but nothing is released yet.
## Decision
- One image for every role, built from `deploy/docker/aion.Dockerfile` in two stages: a pinned Go
  image compiles a static binary (`CGO_ENABLED=0`), and a pinned `distroless/static` image for
  `nonroot` (user 65532) holds only that binary. Both bases are pinned by digest; they are updated
  by hand (ADR-0073).
- The image does not set `AION_HTTP_ADDR`: the default of each role listens on 127.0.0.1, which
  cannot be reached from outside a container, and the roles use different ports. Whoever runs the
  image sets it, for example `0.0.0.0:8080`.
- CI builds the image and scans it with Trivy in a new job `image`. The job fails on CRITICAL
  vulnerabilities that have a fix; HIGH ones and unfixed ones are reported only.
- The image is not published. Publishing to GHCR belongs to the work on releases.
## Alternatives considered
alpine as the base; publishing to GHCR on every merge to `main`; failing on every CRITICAL even
without a fix; a Docker `HEALTHCHECK` (distroless has no shell or curl; Kubernetes probes use HTTP).
## Consequences
No shell in the image, so debugging uses `kubectl debug` or a rebuilt image. A new vulnerability in
a base image can turn the job red without a code change. The job `image` is a seventh check.
