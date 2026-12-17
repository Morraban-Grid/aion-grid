# 035 — Plan

## Modules and layers touched

No module gets new logic. The contract is a file and its generated code, placed where the gateway (spec 036) will
use it:

- `proto/aion/worker/v1/worker.proto`: the contract (outside `internal/`, shared by both languages).
- `internal/execution/adapters/grpc/gen/...`: the generated Go code. It belongs to `execution-adapters`, which may
  already import vendor libraries (grpc and protobuf are vendor imports, allowed there); nothing else imports it yet.
  The test of this spec is `internal/execution/adapters/grpc/contract_test.go` (same directory as the future gRPC
  server of spec 036).
- `workers/python/aion_worker/gen/...`: the generated Python code (the package `aion_worker` is completed by spec 037).
- `tests/proto/test_contract.py`: the Python tests of the contract (`unittest`, as the other repository tests).
- `buf.yaml`, `buf.gen.yaml`, `proto/generate-python.sh`: the tools.
- `Makefile`, `.github/workflows/ci.yml`, `.go-arch-lint.yml` (no change expected), `.golangci.yml` (generated code is
  already skipped by its header; checked), `go.mod` (`google.golang.org/grpc` and `google.golang.org/protobuf` become
  direct dependencies).
- `docs/SPEC.md` §11, `docs/ARCHITECTURE.md`, README.

## Domain changes (entities, states, errors)

None.

## Ports (new/changed interfaces)

None. The generated interfaces `WorkerServiceServer` and `WorkerServiceClient` are the contract that spec 036 will
implement and spec 037 will use.

## Application

None.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

The contract is `docs/SPEC.md` §11 with the changes of ADR-0126:

- `service WorkerService { rpc Connect(stream WorkerMessage) returns (stream GatewayMessage); }`
- `WorkerMessage` `oneof msg { Register register = 1; Heartbeat heartbeat = 2; Progress progress = 3; Result result = 4; Draining draining = 5; }`
- `GatewayMessage` `oneof msg { Registered registered = 1; Assignment assignment = 2; Cancel cancel = 3; Shutdown shutdown = 4; }`
- The nine messages with the fields and numbers of §11; `Result.Outcome` with the prefixed values.
- `buf.yaml` (version v2): module `proto`, lint `use: [STANDARD]` with `except: [RPC_REQUEST_STANDARD_NAME,
  RPC_RESPONSE_STANDARD_NAME]`, breaking `use: [FILE]`.
- `buf.gen.yaml` (version v2): `managed` mode with `go_package_prefix` =
  `github.com/Morraban-Grid/aion-grid/internal/execution/adapters/grpc/gen` (so the `.proto` has no Go option) and the
  local plugins `protoc-gen-go` and `protoc-gen-go-grpc` (`paths=source_relative`), started with `go run` at the
  versions of ADR-0127. Output: `internal/execution/adapters/grpc/gen`, so the Go package is
  `.../gen/aion/worker/v1` (package name `workerv1`).
- Python: `proto/generate-python.sh` runs `bin/pyvenv/bin/python -m grpc_tools.protoc` with `--python_out`,
  `--pyi_out` and `--grpc_python_out` into `workers/python/aion_worker/gen`, adds the `__init__.py` files and
  changes `from aion.worker.v1 import` to `from aion_worker.gen.aion.worker.v1 import`.

## Data changes (migrations)

None.

## API / contract changes (openapi.yaml, proto)

Only the proto contract above. `api/openapi.yaml` does not change.

## Configuration

None.

## Dependencies added (exact versions, license)

| Dependency | Version | License | Where |
|---|---|---|---|
| `github.com/bufbuild/buf` (tool, `go run`) | v1.76.0 | Apache-2.0 | `Makefile` |
| `google.golang.org/protobuf/cmd/protoc-gen-go` (tool, `go run`) | v1.36.12 | BSD-3-Clause | `Makefile` |
| `google.golang.org/grpc/cmd/protoc-gen-go-grpc` (tool, `go run`) | v1.6.2 | Apache-2.0 | `Makefile` |
| `google.golang.org/grpc` (library) | v1.85.0 (the one of `go.mod`) | Apache-2.0 | `go.mod`, now direct |
| `google.golang.org/protobuf` (library) | v1.36.12 (the one of `go.mod`) | BSD-3-Clause | `go.mod`, now direct |
| `grpcio-tools` (tool, installed in `bin/pyvenv`) | 1.86.1 | Apache-2.0 | `Makefile` |

`grpcio-tools` brings `grpcio` and `protobuf` of Python, which the tests use; their versions come from it and spec 037
will pin the same ones in its `pyproject.toml`.

## Observability (metrics, logs, spans)

None. The field `Assignment.trace_context` is in the contract for spec 052.

## Test strategy (unit / integration / contract / e2e)

- Go unit tests in `internal/execution/adapters/grpc/contract_test.go`: the descriptor of the generated code
  (services, methods, messages, field numbers and types, oneofs, enum values: AC-01, 02, 03); the golden file
  `proto/testdata/assignment.bin` and the `Result` written by Python (AC-08, Go side); a server and a client over
  `bufconn` (AC-09). The test of the golden file has a flag (`-update`) to write it again on purpose.
- Python tests in `tests/proto/test_contract.py`, run by `make test-proto` with `bin/pyvenv`: import without `sys.path`
  help, round trip of every message (AC-07), reading of the golden file and writing of the `Result` for Go (AC-08).
- Repository tests in `tests/repo/test_proto.py`: `Makefile` and `ci.yml` run `buf lint`, `buf breaking` against `main`
  and the generation check; the tool versions are fixed; `buf.yaml` has the rules of ADR-0126 (AC-04, 05, 06, 10);
  `docs/SPEC.md` §11 has the prefixed enum (AC-12).
- Not a test but a run: `make generate` twice leaves no change (AC-10), `make lint` and `make lint-arch` pass with the
  generated code (AC-11), and a removed field makes `buf breaking` fail (AC-05, tried by hand once and written in
  the report).

## Risks and mitigations

- `buf breaking` against `main` fails when `main` has no `buf.yaml`: the step of CI first checks that
  `origin/main:proto/aion/worker/v1/worker.proto` exists and skips the comparison with a message when it does not
  (only the first feature). The job needs `fetch-depth: 0`.
- The Python imports generated by `grpc_tools.protoc` do not know the package `aion_worker`: the script changes them
  and the test of AC-07 proves they work.
- The generated Go code could be linted by `golangci-lint`: it carries the `Code generated ... DO NOT EDIT.` header,
  which the linter skips; AC-11 checks it by running the linters.
- Generated files change when a tool is updated: the versions are fixed and printed in the files, and a change is a
  review of the `Makefile`.
- The machine of the owner has Python 3.12, CI has 3.12 too, and the workers target 3.14: the generated code is plain
  and compatible; spec 037 runs the tests with 3.14.
