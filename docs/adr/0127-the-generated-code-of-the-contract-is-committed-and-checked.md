# ADR-0127 — The generated code of the contract is committed and checked
Status: Accepted
Date: 2026-12-17
## Context
The contract of the Worker Gateway must give Go code (`internal/execution/adapters/grpc/gen`) and Python code
(`workers/python/aion_worker/gen`). The owner chose to generate the Python code on the machine, with `grpcio-tools`,
and to commit it, as the code of sqlc and oapi-codegen is committed.
## Decision
- `make generate` runs `buf generate` for Go with two plugins fixed by version and started with `go run`:
  `protoc-gen-go` v1.36.12 and `protoc-gen-go-grpc` v1.6.2. `buf` itself is v1.76.0, started with `go run`.
- The same command makes the Python code with `grpcio-tools` 1.86.1, installed in a virtual environment at
  `bin/pyvenv` (created by the Makefile with the `venv` of `python3`; no `uv` is needed). The imports of the
  generated files are changed from `aion.worker.v1` to `aion_worker.gen.aion.worker.v1` by the script
  `proto/generate-python.sh`, which belongs to the generator, so the result is always the same.
- The generated code is committed. `make check-generate` generates again and fails on any difference; the CI job
  `lint-go` runs it.
- `make lint` also runs `buf lint`. The job `lint-go` runs `buf breaking` against the branch `main`.
## Alternatives considered
- Remote plugins of buf.build: `make generate` and CI would depend on that service.
- Generating only at build time: no test would see the code without generating it first.
## Consequences
The first run of `make generate` or `make test` needs internet to install `grpcio-tools` (cached in `bin/`).
The spec 037 uses the same version of `grpcio` and `protobuf` in its `pyproject.toml`.
