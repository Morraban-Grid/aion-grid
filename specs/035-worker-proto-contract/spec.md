# 035 — Worker contract (Protocol Buffers with buf)
Status: In progress
Phase: 4 · Requirements: FR-018 (foundation), section 11 `gRPC contract` · ADRs: ADR-0126, ADR-0127

## Context and goal

Phase 4 adds Python workers. They do not talk to Redis: they open a gRPC stream to the Worker Gateway
(`aion gateway`, spec 036), which gives them the tasks of the `py.*` queues. Before any of them is written, both
sides need the same contract. This feature writes it as one `.proto` file, checks it with `buf`, and generates the
Go and Python code from it. It adds no role and no behavior: it is the contract and the tools around it.

## Scope

In scope:

- `proto/aion/worker/v1/worker.proto`: the service `WorkerService` with the stream `Connect` and the messages of
  `docs/SPEC.md` §11, with the two changes of ADR-0126.
- `buf.yaml` (lint and breaking rules) and `buf.gen.yaml` (Go).
- The generated Go code in `internal/execution/adapters/grpc/gen` and the generated Python code in
  `workers/python/aion_worker/gen`, both committed (ADR-0127).
- `make generate`, `make check-generate`, `make lint` and `make test` know the contract; CI runs `buf lint`,
  `buf breaking` and the generation check.
- Tests that prove the code of both languages agree, and a Go server and client that talk over the generated
  stubs.
- `docs/SPEC.md` §11 shows the real file; the README and `docs/ARCHITECTURE.md` explain the contract.

Out of scope:

- The gateway role, its gRPC server and the Asynq handler of the `py.*` queues (spec 036).
- The authentication of the workers, the settings of the port and the heartbeats (spec 036).
- The Python worker, its `pyproject.toml` and its image (spec 037).
- TLS and mTLS (v2).

## User stories

- As a developer of the gateway, I want the Go types and stubs of the contract, so that I only write the logic.
- As a developer of the Python SDK, I want the Python types and stubs of the same contract, so that both sides
  cannot drift apart.
- As a maintainer, I want CI to refuse an incompatible change of the contract and any generated file that does not
  match the `.proto`.

## Acceptance criteria

- AC-035-01 — Given the generated Go code, then `aion.worker.v1.WorkerService` has the one method `Connect`,
  bidirectional stream of `WorkerMessage` and `GatewayMessage`, and the messages `Register`, `Registered`,
  `Heartbeat`, `Assignment`, `Progress`, `Result`, `Cancel`, `Draining` and `Shutdown` have exactly the fields,
  numbers and types of `docs/SPEC.md` §11.
- AC-035-02 — Given `WorkerMessage` and `GatewayMessage`, then each has one `oneof msg` with the members and
  numbers of §11: `register` 1, `heartbeat` 2, `progress` 3, `result` 4, `draining` 5, and `registered` 1,
  `assignment` 2, `cancel` 3, `shutdown` 4.
- AC-035-03 — Given `Result.Outcome`, then its values are `OUTCOME_UNSPECIFIED` 0, `OUTCOME_SUCCESS` 1,
  `OUTCOME_RETRYABLE_ERROR` 2, `OUTCOME_PERMANENT_ERROR` 3 and `OUTCOME_CANCELLED` 4 (ADR-0126), and a `Result` that
  does not set the outcome has the value 0.
- AC-035-04 — Given the repository, then `make lint` runs `buf lint` with the `STANDARD` rules (except the two of
  ADR-0126) and passes, and the CI job `lint-go` runs it.
- AC-035-05 — Given a change of the `.proto` that removes a field, renumbers it or changes its type, then
  `buf breaking` against `main` fails; the CI job `lint-go` runs it, and it passes on the branch that adds the
  file for the first time (when `main` has no contract yet).
- AC-035-06 — Given the `.proto`, then `make generate` writes the Go code in
  `internal/execution/adapters/grpc/gen`, and `make check-generate` fails when that code or the Python code does
  not match the `.proto`; the CI job `lint-go` runs it.
- AC-035-07 — Given the generated Python code, then `aion_worker.gen.aion.worker.v1.worker_pb2` and `worker_pb2_grpc`
  import without the help of `sys.path`, with `workers/python` as the only path, and every message of the contract
  can be built, written to bytes and read again.
- AC-035-08 — Given one `Assignment` written by the Go code and kept in `proto/testdata/assignment.bin`, then the
  Go test and the Python test read it and get the same values (task id, type, payload, attempt, deadline and trace
  context), and a `Result` with the outcome `OUTCOME_RETRYABLE_ERROR` written by Python is read by Go.
- AC-035-09 — Given a gRPC server that uses the generated Go code and a client that connects to it (in memory), then
  the client sends `Register`, the server answers `Registered` with the heartbeat interval, the server sends an
  `Assignment`, the client answers a `Result`, and both ends of the stream close cleanly.
- AC-035-10 — Given `make generate` run twice, then the second run changes no file; the generated files say which
  versions of the tools wrote them, and those versions are fixed in the `Makefile` (ADR-0127).
- AC-035-11 — Given `make lint` and `make lint-arch`, then the generated Go code is not linted, does not break
  the architecture rules and does not count in the coverage of `domain` and `app`.
- AC-035-12 — Given `docs/SPEC.md` §11, the README and `docs/ARCHITECTURE.md`, then they describe the real
  contract, the commands to generate it and the rule that it only changes in compatible ways.

## Edge cases and errors

- A machine without internet and without `bin/pyvenv` cannot generate the Python code; `make generate` says so in
  one line and stops before it changes any file.
- `buf breaking` has nothing to compare with when `main` has no contract: the first feature that adds it passes;
  from the next one on, the comparison is always made.
- A field is never reused: a field that is not needed any more is marked `reserved` with its number and name.
- The gateway may later need a new field (for example a token): adding a field with a new number is compatible and
  passes `buf breaking`.

## Non-functional notes

- The generation needs `go` and `python3` with `venv`; no other tool is installed by hand.
- Python 3.14 is the target of the workers (ADR-0057); the generated code must also import with it. The check of
  this spec runs with the `python3` of the machine and of CI.
- The generated code is the only code of this feature that is not read in review; its tools and versions are the
  review.

## Traceability
| AC | Requirement | Test(s) |
|---|---|---|
| AC-035-01 | FR-018 | `TestAC_035_01_TheServiceAndTheMessagesAreThoseOfTheSpec` (Go) |
| AC-035-02 | FR-018 | `TestAC_035_02_TheEnvelopesHaveOneOfWithTheNumbersOfTheSpec` (Go) |
| AC-035-03 | FR-018 | `TestAC_035_03_TheOutcomeValuesHaveThePrefix` (Go), `test_ac_035_03_the_outcome_values` (Python) |
| AC-035-04 | FR-018 | `test_ac_035_04_buf_lint_runs_in_make_and_in_ci`; `make lint-proto` in the job `lint-go` |
| AC-035-05 | FR-018 | `test_ac_035_05_buf_breaking_runs_against_main`; `make breaking-proto` in the job `lint-go` (tried by hand: a removed field fails) |
| AC-035-06 | FR-018 | `test_ac_035_06_generation_is_checked`; `make check-generate` in the job `lint-go` |
| AC-035-07 | FR-018 | `test_ac_035_07_the_stubs_import_and_have_the_service`, `test_ac_035_07_every_message_makes_the_round_trip`, `test_ac_035_07_the_envelopes_carry_one_member` |
| AC-035-08 | FR-018 | `TestAC_035_08_TheGoldenAssignmentIsTheSameInBothLanguages`, `TestAC_035_08_AResultWrittenByPythonIsReadByGo`, `test_ac_035_08_python_reads_the_assignment_that_go_wrote`, `test_ac_035_08_the_result_that_go_reads_is_the_one_python_writes` |
| AC-035-09 | FR-018 | `TestAC_035_09_AServerAndAClientTalkOverTheGeneratedStubs` |
| AC-035-10 | FR-018 | `test_ac_035_10_the_tool_versions_are_fixed`; `make check-generate` (generating again changes nothing) |
| AC-035-11 | FR-018 | `make lint-go` (0 issues), `make lint-arch` and `make coverage` run with the generated code |
| AC-035-12 | FR-018 | `test_ac_035_12_the_spec_shows_the_real_contract` |

## Open questions
- None.
