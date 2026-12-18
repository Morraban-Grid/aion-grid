# 039 — Plan

## Modules and layers touched

- Go, `internal/tasks`: `domain/image.go` declares `ImageResize(defaultMaxRetries)` (runtime `python`, 2 min, maximum
  10 min, JSON Schema); `module.go` adds it to the registry. No other Go production code changes.
- Python, `workers/python/aion_worker/`:
  - `handlers/__init__.py`: also installs `image_resize`.
  - `handlers/storage_hook.py` (new): the start hook that both handlers use, so the settings of the storage are read
    once; `csv_process` uses it too.
  - `handlers/image_resize/` (new): `spec.py` (checks of the payload), `geometry.py` (the sizes, pure), `picture.py`
    (open, check, orient, resize, encode with Pillow), `handler.py` (the flow and the registration).
- Tests: `workers/python/tests/`, `cmd/aion/image_resize_integration_test.go`, `tests/repo/test_image_resize.py`.
- Docs: README, `docs/ARCHITECTURE.md` §8.4, `docs/SPEC.md`.

## Domain changes (entities, states, errors)

One new task type; no state or error is new. In Python: `ImageSpec`, `Plan` (the size to resize to and the crop).

## Ports (new/changed interfaces)

None. The handler uses the protocol `Store` of spec 038.

## Application

1. Check the payload (ADR-0136) → `PermanentError` naming the field.
2. Download `input` (ADR-0135).
3. Open with `Image.open(formats=("JPEG", "PNG", "WEBP"))`; check the number of pixels and the animation from the header,
   before decoding; decode. Any failure of Pillow on the content is permanent.
4. Apply the EXIF orientation; convert to `RGB` or `RGBA` (and put on white for `jpeg`).
5. Compute the sizes (`geometry.py`), resize with the Lanczos filter; `fill` cuts the center of the source first.
6. Save without EXIF, XMP or comments, with the ICC profile when the image stayed RGB; check `AION_MAX_FILE`.
7. `context.raise_if_cancelled()` between the steps and before the upload.
8. Upload and return the summary.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

None new.

## Data changes (migrations)

None.

## Error handling and idempotency

The output name depends only on the format, so a second attempt replaces the file. `MemoryError` stays retryable.

## Observability (logs, metrics, spans)

The handler logs `task_id`, the source and output sizes and the format.

## Test strategy

| AC | Tests |
|---|---|
| 01, 02 | Go unit tests of the registry and the schema |
| 03, 06, 07 | pytest of `spec.py` and `geometry.py` |
| 04, 05, 08–11, 13 | pytest of the handler with real small images made by Pillow and a fake store |
| 12 | pytest of the registration and of the start; `make images` |
| 14 | Go integration: API, scheduler, gateway, a real Python worker and SeaweedFS |
| 15 | `tests/repo/test_image_resize.py` |

## New dependencies (pinned versions and license)

- `pillow==13.0.0` (MIT-CMU), runtime, in `workers/python/pyproject.toml`, locked in `uv.lock`. Its wheels bundle
  libjpeg, zlib and libwebp.

## Risks

- Pillow needs a wheel for Python 3.14 (checked first, in T2); building it from source in the image is not an option.
- Decoding big images takes memory; the limit of pixels bounds one task.
