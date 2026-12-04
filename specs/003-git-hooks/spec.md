# 003 — Git hooks and Claude settings

Status: Done
Phase: 0 · Requirements: NFR-007 · ADRs: ADR-0062, ADR-0066, ADR-0070

## Context and goal

Two rules must not depend on memory: commits carry no AI attribution, and secrets are never
committed. This feature enforces both on the developer machine with Git hooks.

## Scope

In scope:

- `make setup`: makes the hooks executable and sets `core.hooksPath` to `.githooks` (Appendix B).
- Activation and tests of the existing `.githooks/commit-msg`, whose content does not change.
- `.githooks/pre-commit`, which runs gitleaks 8.30.1 on the staged changes (§13).
- Tests that the project `.claude/settings.json` disables commit and PR attribution.
- ADR-0070: record that attribution is disabled per project only.
- README: the `make setup` command and the gitleaks requirement.

Out of scope:

- Running gitleaks or the checks in CI (spec 004).
- Scanning or rewriting commits that already exist.
- Installing gitleaks automatically.
- Editing `~/.claude/settings.json` (ADR-0070).

## User stories

- As the project owner, I want attribution trailers removed automatically, so that none reaches the public history.
- As the project owner, I want a commit with a secret to be rejected, so that it never reaches GitHub.

## Acceptance criteria

- AC-003-01 — Given a clone, when `make setup` runs, then both hooks are executable and `core.hooksPath` is `.githooks`; running it again also succeeds.
- AC-003-02 — Given a message with each trailer of Appendix B, when the `commit-msg` hook processes it, then the trailers are removed, the rest of the message is unchanged and no backup file remains.
- AC-003-03 — Given a set-up repository, when a commit is made with such a trailer, then the recorded commit message does not contain it.
- AC-003-04 — Given a set-up repository, when a commit stages a secret, then the commit is rejected and the output names the file without printing the secret.
- AC-003-05 — Given a set-up repository, when a commit stages no secret, then the commit succeeds.
- AC-003-06 — Given gitleaks cannot be found, when a commit is made, then it is rejected with a message that says how to install it.
- AC-003-07 — Given `.claude/settings.json`, when it is read, then `attribution.commit` and `attribution.pr` are empty strings.

## Edge cases and errors

- Tests use temporary repositories and never change the configuration of the real one.
- The fake secret used by the tests is assembled at run time, so that no file in the repository contains it.
- gitleaks installed with `go install` lives in the Go binary folder, which an editor may not have in `PATH`; the hook also looks there.
- A hook can be skipped with `git commit --no-verify`; CI (spec 004) is the second barrier for secrets.
- The Appendix B patterns would also remove a `Co-Authored-By` line of a human whose name contains "Claude".

## Non-functional notes

- The pre-commit hook scans only staged changes, so that committing stays fast.
- Security: hook output never prints a detected secret.

## Traceability

| AC | Requirement | Test(s) |
|---|---|---|
| AC-003-01 | Appendix B | `test_ac_003_01_make_setup` |
| AC-003-02 | ADR-0066 | `test_ac_003_02_trailers_removed` |
| AC-003-03 | ADR-0066 | `test_ac_003_03_commit_is_clean` |
| AC-003-04 | NFR-007 | `test_ac_003_04_secret_rejected` |
| AC-003-05 | NFR-007 | `test_ac_003_05_clean_commit` |
| AC-003-06 | NFR-007 | `test_ac_003_06_gitleaks_missing` |
| AC-003-07 | Appendix B | `test_ac_003_07_claude_settings` |

## Open questions

None.
