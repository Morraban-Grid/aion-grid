# ADR-0078 — Architecture rules apply to production code
Status: Accepted
Date: 2026-12-04
## Context
The architecture linter also checked test files. It rejected testify, which §15 prescribes, and
external test packages importing the package they test.
## Decision
`_test.go` files are excluded from the architecture check. The rules for all other code stay as
they are.
## Alternatives considered
Writing tests without testify and without external test packages.
## Consequences
A test file can import something its package may not, and the linter will not report it. This has
to be watched in review.
