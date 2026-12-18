# ADR-0132 — The Python project uses uv, ruff, mypy and pytest
Status: Accepted
Date: 2026-12-18
## Context
`docs/SPEC.md` and `docs/ARCHITECTURE.md` say that the Python workers are a uv project checked with ruff, mypy and
pytest, and `CLAUDE.md` says "Python: ruff + mypy". Until now the repository only had generated Python code and
`unittest` tests of the contract.
## Decision
`workers/python` is a uv project: `pyproject.toml`, `uv.lock` committed, Python 3.14. `ruff check`, `ruff format
--check`, `mypy --strict` and `pytest` with a coverage gate of 80% (the generated code excluded) run through `make
lint-python` and `make test-python`, and in a new CI job `lint-python`. The versions of uv and of every tool are pinned
in the plan. uv is installed with pip in `bin/uvenv` and the project environment is `bin/pyworker`, so nothing is
installed globally (uv keeps the Python 3.14 that it downloads in its own cache). The generated
code of spec 035 stays where it is and is excluded from ruff and mypy.
## Alternatives considered
pip with venv (no lock file, away from the documents); poetry (one more tool without a reason).
## Consequences
CI gets one more job. `make lint` and `make test` include the Python checks; the first run downloads uv, Python 3.14 and
the dependencies, so it needs internet.
