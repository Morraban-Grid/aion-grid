# 062 — Release 1.0.0, README with architecture and demo
Status: In progress
Phase: 6 · Requirements: none new · ADRs: ADR-0140, ADR-0145

## Context and goal

The system runs with one command (063), shows its dashboard (042, 043, 045) and its metrics (051). This feature
presents it and publishes version 1.0.0, saying only what is true.

## Scope

In scope:

- A short README: what it is, a diagram of the architecture, a demo, what 1.0 includes and what it does not.
- The current README moved whole to `docs/REFERENCE.md`, with the links updated.
- Three screenshots of the real system in `docs/images/`.
- The configuration of release-please to produce `1.0.0`, and the closing of the pull request for 0.2.0.
- The changelog and the release of GitHub, made by release-please when its pull request is merged.

Out of scope:

- Any new behaviour of the system.
- The specs deferred by ADR-0140 (044, 046–050, 052–061).
- Measuring the NFRs that have no test, Kubernetes, traces, central logs and load tests.

## User stories

- As a visitor of the repository, I want to understand what Aion-Grid is and run it in a few minutes.
- As the owner, I want a version 1.0.0 whose notes do not promise what is not there.

## Acceptance criteria

- AC-062-01 — Given the README, then it has the diagram, the demo with its commands and screenshots, the list of what
  1.0 includes and the list of what it does not; its links to files and images exist.
- AC-062-02 — Given the README and `docs/REFERENCE.md`, then neither claims Kubernetes, traces, central logs, load
  tests or any NFR without a test as done.
- AC-062-03 — Given the commands of the demo, then they are the ones of the Makefile and the ports and addresses
  they name are those of `make up`.
- AC-062-04 — Given the configuration of release-please, then the next release is `1.0.0`, and the pull request for
  0.2.0 is closed.
- AC-062-05 — Given the repository, then the reference of the old README is in `docs/REFERENCE.md` without losing a
  section.

## Edge cases and errors

- The screenshots show only data of the demo: no password, token or secret.
- After 1.0.0 is published, the `release-as` line is removed in a following change.
- The tag is created only when the owner merges the pull request of release-please.

## Traceability
| AC | Requirement | Test(s) |
|---|---|---|
| AC-062-01 | — | `tests/repo/test_readme.py` `test_ac_062_01_the_front_page_has_its_parts`, `test_ac_062_01_the_links_exist` |
| AC-062-02 | — | `tests/repo/test_readme.py` `test_ac_062_02_nothing_is_promised_that_is_not_there` |
| AC-062-03 | — | `tests/repo/test_readme.py` `test_ac_062_03_the_demo_uses_what_exists`; the demo run by hand on `make up` (2026-12-20) |
| AC-062-04 | — | `tests/repo/test_readme.py` `test_ac_062_04_the_next_release_is_1_0_0`; the pull request 0.2.0 closed with `gh pr close` |
| AC-062-05 | — | `tests/repo/test_readme.py` `test_ac_062_05_the_reference_keeps_every_section` |

## Open questions
- None.
