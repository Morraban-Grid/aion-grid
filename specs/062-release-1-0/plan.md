# 062 — Plan

## Modules and layers touched

None in the code. Only documentation, one test of the repository and the release configuration.

## Domain changes (entities, states, errors)

None.

## Ports (new/changed interfaces)

None.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

None.

## Data changes (migrations)

None.

## Files

- `docs/REFERENCE.md`: the current `README.md`, moved with `git mv`, titled "Reference", with the relative links
  fixed.
- `README.md`: the new front page: what it is, Mermaid diagram, demo, what 1.0 includes and does not include,
  commands, links to `docs/` and `docs/REFERENCE.md`.
- `docs/images/`: three PNG screenshots (tasks list, a task detail, the Grafana dashboard) taken with the real
  system through a browser script kept in the scratchpad, not in the repository.
- `release-please-config.json`: `"release-as": "1.0.0"` in the package; `.release-please-manifest.json` unchanged.
- `tests/repo/test_readme.py`: checks AC-062-01 to 05 (sections, links, forbidden claims, Makefile targets, ports,
  release configuration, headings of the old README present in the reference).
- Pull request #10 (0.2.0) is closed with `gh pr close`.

## Error handling and idempotency

The screenshots are taken from a fresh `make up` with a throwaway account in the demo, never with a secret in view.
The tag is not created by this work: release-please opens its own pull request after the merge, and the owner
decides when to merge it.

## New dependencies (pinned versions)

None. The browser script uses the Playwright already cached for checks; it is not a dependency of the project.

## Test strategy

- `tests/repo/test_readme.py` (unittest, runs in `make test`): AC-062-01 to 05.
- A manual run of every command of the demo against the real `make up`, and a check that the screenshots show no
  password or token.
- All local checks as always: lint, generate check, images, tests, integration, `make test-stack`.

## Risks and mitigations

- A claim in the README that is not true: the test forbids the words of what is out of scope and every claim is
  checked against a command or a test before writing it.
- A broken link after the move: the test resolves every relative link of both files.
- The version: the pull request of release-please is only opened after the merge, so it is checked then.
