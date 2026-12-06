# 011 — Plan

## Modules and layers touched

`tasks` (domain, ports, app, adapters, `module.go`), `shared/api`, `cmd/aion`, `api/`.

## Domain changes (entities, states, errors)

- `tasktype.go`: `TaskType{Name, Runtime, Schema, DefaultPriority, DefaultTimeout, MaxTimeout,
  DefaultMaxRetries}` and `Runtime` (`go`, `python`). `Check()` rejects inconsistent values:
  empty name, unknown runtime or priority, timeouts that are not whole seconds, a default over the
  maximum, max retries outside 0 to 100.
- `Resolve(options)` completes priority, timeout and max retries with the values of the type and
  rejects the ones it does not allow, as `invalid_input`.
- `chaos.go`: the declaration of `chaos.run` (ADR-0087), with its schema.

## Ports (new/changed interfaces)

- `SchemaCompiler{Compile(schema []byte) (PayloadSchema, error)}`.
- `PayloadSchema{Validate(payload []byte) []kernel.FieldError}`.

## Application

`Registry`: `NewRegistry(types, compiler)` prepares every schema once and rejects repeated names;
`List()` returns copies sorted by name; `Check(request)` returns the completed values of a new
task, or one error with every wrong field (an unknown type reports only `type`).

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

- `tasks/adapters/jsonschema`: draft 2020-12; external references are refused, so nothing is read
  from files or the network. Messages say what was expected, never the value received.
- `tasks/adapters/http`: `GET /api/v1/task-types`.
- `shared/api`: `Register(router, server)` mounts the generated routes under `/api/v1` and
  connects the strict server error hooks to the problem responses.
- `tasks/module.go`: `New(Settings{DefaultTimeout, DefaultMaxRetries})`; the error names
  `AION_DEFAULT_TIMEOUT` or `AION_DEFAULT_MAX_RETRIES`.
- `cmd/aion`: role `api` builds the module before listening and registers its handler. As later
  modules add operations, `cmd` joins their handlers into the one generated interface.

## Data changes (migrations)

None.

## API / contract changes (openapi.yaml, proto)

`GET /task-types` (operation `listTaskTypes`, no security), schemas `TaskType` and
`TaskTypePage`, and the `Problem` response for errors. Fields of a type: `name`, `runtime`,
`schema`, `default_priority`, `default_timeout_seconds`, `max_timeout_seconds`,
`default_max_retries`.

## Build and CI

- The contract test is an integration test, so it runs in the `test-integration` job, already
  required on `main`. No new job.
- `.go-arch-lint.yml`: `deepScan: false` for the six `*-app` components (ADR-0088), found
  necessary while implementing.
- `docs/TESTING.md` and `README.md`: how the contract test runs.

## Dependencies added (exact versions, license)

| Dependency | Version | License | Use |
|---|---|---|---|
| `github.com/santhosh-tekuri/jsonschema/v6` | v6.0.3 | Apache-2.0 | validate payloads |
| `github.com/oapi-codegen/runtime` | v1.10.0 | Apache-2.0 | imported by the generated server code; found necessary while implementing |
| Docker image `schemathesis/schemathesis` | 4.35.0 @ `sha256:ea0be63919ce3aec1fb4b1a3d26e20981af9696271b71cf23f37e3a7acd7339e` | MIT | contract tests only; not part of the program |

Using the image avoids installing Python packages with unpinned dependencies.

## Observability (metrics, logs, spans)

None new.

## Test plan (unit / integration / contract / E2E per AC)

| AC | Test | Level |
|---|---|---|
| AC-011-01 | `TestAC_011_01_ListTaskTypes` | unit (HTTP) |
| AC-011-02 | `TestAC_011_02_UnknownType` | unit |
| AC-011-03 | `TestAC_011_03_ValidPayload` | unit |
| AC-011-04 | `TestAC_011_04_InvalidPayload` | unit |
| AC-011-05 | `TestAC_011_05_Defaults` | unit |
| AC-011-06 | `TestAC_011_06_ClientOptions` | unit |
| AC-011-07 | `TestAC_011_07_BadEnvironment` | unit (`cmd/aion`) |
| AC-011-08 | `TestAC_011_08_BrokenDeclaration` | unit |
| AC-011-09 | `TestAC_011_09_Contract`: passes against the real API and fails against an API that answers differently on purpose | integration |

The contract test serves the API on the test machine; the Schemathesis container reaches it
through the host access of testcontainers, already a dependency.

## Commits

On branch `feat/011-task-type-registry`:

1. `docs: add spec, plan, tasks, ADR-0086 and ADR-0087 for 011`
2. `test(tasks): add task type registry and contract tests`
3. `feat(tasks): add the task type registry and its endpoint`

## Risks and rollback

- First use of the generated server: it may need changes in `api/oapi-codegen.yaml`.
- Schemathesis may report behaviour of spec 009 that the contract does not describe; the contract
  is completed, and no check is turned off without telling the owner.
- The contract test downloads the image the first time.
- Rollback: revert the squash commit.
