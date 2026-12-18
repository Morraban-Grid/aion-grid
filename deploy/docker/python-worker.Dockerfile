# The image of the Python worker (spec 037). Build it with `make images`.
# The base is pinned by digest and updated by hand (ADR-0073).

# python:3.14.11-slim-trixie
FROM python@sha256:03d49e06b761277805c529646a538515c22d7b1e2240fc62b704b0e027a2ae2e AS build
WORKDIR /src
RUN pip install --no-cache-dir uv==0.14.0
COPY workers/python/pyproject.toml workers/python/uv.lock workers/python/README.md ./
# The dependencies first, so that a change of the code does not download them again.
RUN UV_PROJECT_ENVIRONMENT=/opt/venv UV_PYTHON_DOWNLOADS=never uv sync --frozen --no-dev --no-install-project
COPY workers/python/aion_worker ./aion_worker
RUN UV_PROJECT_ENVIRONMENT=/opt/venv UV_PYTHON_DOWNLOADS=never uv sync --frozen --no-dev --no-editable

# python:3.14.11-slim-trixie
FROM python@sha256:03d49e06b761277805c529646a538515c22d7b1e2240fc62b704b0e027a2ae2e
COPY --from=build /opt/venv /opt/venv
USER 65532:65532
ENTRYPOINT ["/opt/venv/bin/python", "-m", "aion_worker"]
