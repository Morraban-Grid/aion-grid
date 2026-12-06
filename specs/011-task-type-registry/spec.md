# 011 — Task type registry
Status: In progress
Phase: 1 · Requirements: FR-002, FR-003, FR-010, FR-011, NFR-007 · ADRs: ADR-0059, ADR-0086, ADR-0087, ADR-0088

## Context and goal

Every task has a type. The registry declares the types that exist, the data each one accepts and
its default values, so that a wrong task is rejected before anything is saved.

## Scope

In scope:

- The registry: name, runtime, JSON Schema, default priority, default timeout, maximum timeout
  and default max retries of each type.
- The type `chaos.run` (ADR-0086, ADR-0087).
- Checking a payload against its schema, and completing the priority, timeout and max retries of a
  new task.
- `GET /api/v1/task-types`, the first business endpoint, added to `api/openapi.yaml`.
- Contract tests of the running API against `api/openapi.yaml`, run in CI.

Out of scope:

- Submitting tasks and the payload size limit (spec 012).
- Running `chaos.run` (spec 021) and the other 4 types (specs 022, 023, 038, 039).
- Authentication (spec 014).
- Changing types without a new release: they are defined in code.

## User stories

- As a client developer, I want to read the available types and their schemas, so that I send
  correct tasks.
- As a client developer, I want to know every wrong field at once, so that I fix a task in one go.

## Acceptance criteria

- AC-011-01 — Given `aion api`, when `GET /api/v1/task-types` is requested, then it answers 200 with every type, its schema and its values, in the page form of ADR-0087.
- AC-011-02 — Given a type that is not registered, when a new task is checked, then it is rejected as invalid input naming `type`.
- AC-011-03 — Given a payload that fits the schema, `{}` included, when it is checked, then it is accepted.
- AC-011-04 — Given a payload that is not an object, has an unknown field, a wrong kind of value or a number out of range, when it is checked, then it is rejected as invalid input naming every wrong field.
- AC-011-05 — Given a new task without priority, timeout or max retries, when it is checked, then the values of its type are used.
- AC-011-06 — Given a priority, timeout or max retries chosen by the client, when it is valid for the type, then it is kept; an unknown priority, a timeout under 1 s, over the maximum or with fractions of a second, or max retries outside 0 to 100, is rejected naming the field.
- AC-011-07 — Given a default timeout or default max retries in the environment that a type does not allow, when `aion api` starts, then it fails naming the variable.
- AC-011-08 — Given a type declared with a repeated name, an invalid schema or inconsistent values, when the registry is built, then it fails.
- AC-011-09 — Given a change that makes the API answer differently from `api/openapi.yaml`, when CI runs, then the contract tests fail.

## Edge cases and errors

- Wrong fields are named as in the API: `type`, `priority`, `timeout_seconds`, `max_retries`,
  `payload` or `payload.<field>`.
- Error messages never repeat the values received.
- Type names are case-sensitive.
- Checking a payload never reads files or the network, whatever the schema says.

## Non-functional notes

- Security: the endpoint has no token until spec 014 (ADR-0086) and shows no task data.
- Performance: schemas are prepared once, at start, so that submission can meet NFR-001.
- Coverage of `domain` and `app` stays at 80% or more.

## Traceability

| AC | Requirement | Test(s) |
|---|---|---|
| AC-011-01 | FR-010, FR-011 | `TestAC_011_01_ListTaskTypes` |
| AC-011-02 | FR-003 | `TestAC_011_02_UnknownType` |
| AC-011-03 | FR-002 | `TestAC_011_03_ValidPayload` |
| AC-011-04 | FR-002 | `TestAC_011_04_InvalidPayload`, `TestAC_011_04_PayloadAndOptionsTogether` |
| AC-011-05 | FR-001, FR-010 | `TestAC_011_05_Defaults`, `TestTaskTypeResolve` |
| AC-011-06 | FR-001, FR-010 | `TestAC_011_06_ClientOptions`, `TestTaskTypeResolve` |
| AC-011-07 | FR-010 | `TestAC_011_07_BadEnvironment` |
| AC-011-08 | FR-010 | `TestAC_011_08_BrokenDeclaration`, `TestTaskTypeCheck` |
| AC-011-09 | §10.1 | `TestAC_011_09_Contract` |

## Open questions

None.
