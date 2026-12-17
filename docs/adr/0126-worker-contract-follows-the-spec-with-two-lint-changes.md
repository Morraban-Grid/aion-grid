# ADR-0126 — The worker contract follows the spec, with two changes for `buf lint`
Status: Accepted
Date: 2026-12-17
## Context
`docs/SPEC.md` §11 has the contract between the Worker Gateway and the Python workers, and says that `buf lint` and
`buf breaking` run in CI. The text of §11 does not pass the standard rules of `buf lint` in two places: the values of
the enum `Result.Outcome` have no prefix (`SUCCESS` instead of `OUTCOME_SUCCESS`), and the stream `Connect` uses the
messages `WorkerMessage` and `GatewayMessage`, which are not called `ConnectRequest` and `ConnectResponse`.
## Decision
- The enum values get the prefix that buf asks for: `OUTCOME_UNSPECIFIED`, `OUTCOME_SUCCESS`,
  `OUTCOME_RETRYABLE_ERROR`, `OUTCOME_PERMANENT_ERROR` and `OUTCOME_CANCELLED`. The numbers do not change.
- The names `WorkerMessage` and `GatewayMessage` stay, because they say what travels in the stream. `buf.yaml` turns
  off only the two rules `RPC_REQUEST_STANDARD_NAME` and `RPC_RESPONSE_STANDARD_NAME` for this one service. Every
  other rule of the `STANDARD` category stays on.
- Everything else (names, field numbers, types, the two `oneof`) is the text of §11. §11 is updated to show the
  real file.
## Alternatives considered
- Wrapping each message in `ConnectRequest` and `ConnectResponse`: one more level in every message for a name.
- Turning off `ENUM_VALUE_PREFIX` too: the prefix is what makes the enum values unique in the package.
- The `MINIMAL` category of rules: it allows more mistakes in the next messages.
## Consequences
The Go and Python code use `OUTCOME_*` names. A later change of the contract must be compatible, and `buf breaking`
(`FILE` category) in CI refuses the ones that are not.
