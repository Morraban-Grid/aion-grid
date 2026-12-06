## 15. Testing strategy

| Level | Tools | Scope | When |
|---|---|---|---|
| Unit | Go `testing` + testify; pytest; Vitest + Testing Library | domain, app (with fake ports), React components | every PR |
| Architecture | go-arch-lint / depguard | layering rules | every PR |
| Integration | testcontainers-go (PostgreSQL 18, Redis 8, Hydra, SeaweedFS) | adapters, outbox relay, Asynq compatibility | every PR |
| Contract | Schemathesis against `openapi.yaml`; `buf breaking` | API and proto compatibility | every PR |
| E2E | Playwright (+ axe for accessibility) | dashboard flows incl. login/consent | PRs touching `web/` + nightly |
| Load | k6 | NFR-001…003 | nightly / on demand |
| Chaos | scripted (kill pods/containers, restart Redis) + assertions on DB | NFR-004, 005, 012 | nightly / on demand |

- **Contract tests:** part of `make test-integration` (needs Docker). A pinned Schemathesis image checks
  the running `aion api` against `api/openapi.yaml`.
- **Coverage gate:** ≥ 80% on `internal/*/domain` and `internal/*/app` (P40). Generated code excluded. Python worker core ≥ 80%.
- **Traceability:** every acceptance criterion has an ID `AC-<spec>-<n>` (e.g., `AC-014-02`). Tests reference it in their name or a comment (`// AC-014-02`). Each `spec.md` contains a table AC → test(s).
- **Test data:** builders/factories per module; no shared mutable fixtures.
- **Determinism:** time and IDs injected through `Clock`/`IDGenerator` ports; Go 1.27 `testing/synctest` for concurrency tests.
- **The `chaos.run` task type** is the main tool for reliability tests (fail N times, sleep, panic, exceed timeout, ignore cancel).
