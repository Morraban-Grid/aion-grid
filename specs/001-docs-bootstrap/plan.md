# 001 — Plan

## Modules and layers touched

None. This feature only creates documentation and configuration files.

## Domain changes (entities, states, errors)

None.

## Ports (new/changed interfaces)

None.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

None.

## Data changes (migrations)

None.

## API / contract changes (openapi.yaml, proto)

None.

## Approach

1. Write the check first (`tests/docs/test_bootstrap.py`) and run it; it must fail.
2. Move the baseline with `git mv AION-GRID-DESIGN.md docs/AION-GRID-DESIGN.md`.
3. Generate the target files with a one-off script that reads the baseline and slices it, so that
   no content is retyped by hand. The script is not committed.
4. Run the check until it passes, then review the diff.

The check does its own extraction and shares no code with the one-off script, so a slicing mistake
in one is not repeated in the other.

All output files are UTF-8, use LF line endings and end with exactly one newline.

## Dependencies added (exact versions, license)

None. The check uses only the Python standard library (`unittest`, `hashlib`, `json`, `pathlib`,
`re`), run with the system Python 3.12.3. It does not depend on the Python 3.14 toolchain of the
workers.

## Observability (metrics, logs, spans)

None.

## Test plan (unit / integration / contract / E2E per AC)

Run with `python3 -B -m unittest discover -s tests/docs -v`. The one-time check of AC-001-03 is skipped
unless `BOOTSTRAP_CHECK=1` is set.

| AC | Test | What it asserts |
|---|---|---|
| AC-001-01 | `test_ac_001_01_target_files_exist` | Every §0 target file and the four templates exist |
| AC-001-02 | `test_ac_001_02_baseline_unchanged` | `docs/AION-GRID-DESIGN.md` has SHA-256 `015871e519dcc8bae9a705fac6672b629a267213881ea8d174d1bb8fd1ab414a`; no copy remains at the root |
| AC-001-03 | `test_ac_001_03_documents_match_sections` | One-time: each of the six documents equals its listed sections, per the copy rules |
| AC-001-04 | `test_ac_001_04_appendix_files_match` | The three appendix files equal their code blocks; `settings.json` parses as JSON |
| AC-001-05 | `test_ac_001_05_templates_match` | The four templates equal the code blocks of §20.3 to §20.6 |
| AC-001-06 | `test_ac_001_06_adrs_match_index` | ADRs 0001 to 0069 have the expected names and content; later ones are allowed |

The hash in AC-001-02 was taken from the file as committed in the initial commit.

## Location of the check

`tests/docs/` is not listed in the repository layout of §16, which only names `e2e/`, `load/` and
`chaos/` under `tests/`. Approving this plan approves that new folder.

## Commits and merge

On branch `chore/001-docs-bootstrap`:

1. `docs: add spec, plan and tasks for 001`
2. `test(docs): add bootstrap verification`
3. `docs: split design document into project layout`

The second commit fails the check on its own; the squash merge to `main` hides that. Pushing and
opening the PR need the GitHub repository and are confirmed with the owner at that time.

## Risks and rollback

- A slicing error silently drops content: covered by the exact comparisons in AC-001-03 to 06.
- Writing `.claude/settings.json` changes Claude Code behaviour in this project: it only sets empty
  commit and PR attribution, as Appendix B requires.
- Running the check leaves no `__pycache__` thanks to `-B`; there is no `.gitignore` yet.
- Rollback: delete the branch. `main` only holds the baseline.
