# 039 — Handler `image.resize` (Python)
Status: In progress
Phase: 4 · Requirements: FR-009, FR-010, FR-011, FR-018, FR-020, FR-021, FR-026 · ADRs: ADR-0135, ADR-0136

## Context and goal

`csv.process` (spec 038) is the first handler of the Python worker. This feature adds the second one, `image.resize`:
it reads a JPEG, PNG or WebP image that is already stored in SeaweedFS, resizes it with Pillow and stores the result.
It also declares the task type in the registry of the API. The payload and the processing are those of ADR-0136, and the
access to the objects is that of ADR-0135. It closes phase 4.

## Scope

In scope:

- The task type `image.resize` in the Go registry (runtime `python`, JSON Schema, default priority `default`, default
  timeout 2 min, maximum 10 min, default retries from `AION_DEFAULT_MAX_RETRIES`).
- In `workers/python`: the handler, the checks of the payload, the resizing, the output, the cancellation and the logs,
  registered with `aion_worker.handlers`.
- An end-to-end test with the real gateway, a Python worker and SeaweedFS, and the documentation.

Out of scope:

- Uploading the input or downloading the result (ADR-0103: a later spec).
- Other formats, animations, cropping at a chosen point, rotation, filters, watermarks and several sizes per task.
- The dashboard form for this type.

## User stories

- As a client, I want to submit a stored image with the size I need and get the resized image, so that I do not run an
  image library.
- As a user of that client, I want the location and the other metadata of my photo to be removed, and the photo to be
  the right way up.
- As an operator, I want a huge or broken image to be a clear permanent failure that does not take the worker down.

## Acceptance criteria

- AC-039-01 — Given the registry of the API, then `image.resize` is a type of runtime `python` with a schema, the
  default priority `default`, a default timeout of 2 min, a maximum of 10 min and the default retries; `GET
  /api/v1/task-types` lists it; a task of this type goes to the queue `py.<priority>`.
- AC-039-02 — Given the schema, then it rejects, with a 422, a payload with an unknown property, without `input`, without
  `width` and `height`, `fill` or `stretch` with only one of them, a side that is not an integer from 1 to 10000, an
  unknown `mode` or `format`, and a `quality` outside 1 to 100; it accepts a payload that is valid.
- AC-039-03 — Given a payload, then the Python handler checks it with the same rules, and one that fails is a
  `PermanentError` that names the field and never a value.
- AC-039-04 — Given `input`, then it is read as ADR-0135 says: another bucket, a missing object or one above
  `AION_MAX_FILE` is permanent, and a storage that does not work is retryable.
- AC-039-05 — Given an object that is not a JPEG, PNG or WebP by its content, or is broken or cut, or is animated, or has
  more than 40 million pixels, then the task fails permanently; the number of pixels is checked before they are decoded.
- AC-039-06 — Given `mode` `fit`, then the output keeps the proportions inside the box (with one side, the other one
  follows) and no side is below 1 px; given `fill`, then it has the proportions of the box, cut at the center; given
  `stretch`, then it has the size of the box.
- AC-039-07 — Given no `allow_upscale`, then no mode enlarges the image (ADR-0136); given `allow_upscale`, then the size
  of the box is used; an output above 40 million pixels is permanent in both cases.
- AC-039-08 — Given `format`, then the output has that format, and without it the one of the input; `quality` applies to
  `jpeg` and `webp`; transparency is kept in `png` and `webp` and put on white in `jpeg`; palette, gray and CMYK inputs
  work.
- AC-039-09 — Given an input with EXIF, then the orientation is applied and the output has no EXIF, XMP nor comments; the
  color profile of an RGB image is kept.
- AC-039-10 — Given the output, then it is stored as `s3://<bucket>/<task_id>/result.<jpg|png|webp>` with its content
  type, the same name in every attempt, and the result is the JSON of ADR-0136 with `refs` having that reference; an
  output above `AION_MAX_FILE` is permanent and nothing is stored.
- AC-039-11 — Given a `Cancel`, a stop or a lost stream, then the handler stops at the next step (download, decode,
  resize, encode), stores nothing and the task ends as `cancelled`.
- AC-039-12 — Given the worker, then `aion_worker.handlers` registers `csv.process` and `image.resize`, which share the
  storage settings of ADR-0135; the image of the worker has Pillow and resizes without root.
- AC-039-13 — Given the logs of the handler, then they have the task id and the sizes and never the object key, the
  metadata or the content of the image.
- AC-039-14 — Given the real gateway, a Python worker and SeaweedFS, when a task with a stored photo is submitted, then it
  ends `succeeded` and the stored output has the expected size and no metadata; an object that is not an image ends the
  task `failed` after one attempt.
- AC-039-15 — Given the README, `docs/ARCHITECTURE.md` and `docs/SPEC.md`, then they describe the task type, its payload
  with an example and the result.

## Edge cases and errors

- A side that the proportions would make smaller than 1 px is 1 px.
- Sizes are rounded to the nearest pixel.
- A box equal to or larger than the image without `allow_upscale` in `fit` keeps the size, and still writes a new file
  without metadata.
- A JPEG with several pictures (the MPO files of some phones) uses the first one.
- A file whose name says `.png` and whose content is a JPEG is a JPEG.
- Two attempts of the same task write the same object.

## Non-functional notes

- Memory of one task is bounded by the 40 million pixels (about 160 MB per copy); with
  `AION_WORKER_CONCURRENCY` tasks at once the operator has to size the worker for it.
- A step of Pillow cannot be interrupted; the cancellation is looked at between steps (ADR-0131).
- Dependencies: only `Pillow` is new.

## Traceability
| AC | Requirement | Test(s) |
|---|---|---|
| AC-039-01 | FR-010, FR-011 | `TestAC_039_01_Declaration`, `TestAC_011_01_ListTaskTypes`, `TestAC_026_06_07_TimeoutsOfTheRegisteredTypes` |
| AC-039-02 | FR-010 | `TestAC_039_02_Payload` |
| AC-039-03 | FR-010 | `test_ac_039_03_*` (`tests/test_image_resize.py`) |
| AC-039-04 | FR-009 | `test_ac_038_04_*` (`tests/test_storage.py`, shared store), `TestAC_039_14_*` |
| AC-039-05 | FR-021 | `test_ac_039_05_*` |
| AC-039-06 | FR-018 | `test_ac_039_06_07_*`, `test_ac_039_06_fill_cuts_the_center` |
| AC-039-07 | FR-018 | `test_ac_039_06_07_*`, `test_ac_039_07_*` |
| AC-039-08 | FR-018 | `test_ac_039_08_*` |
| AC-039-09 | NFR | `test_ac_039_09_*` |
| AC-039-10 | FR-009 | `test_ac_039_10_*`, `test_ac_039_08_the_format_is_the_one_asked_or_the_one_of_the_input`, `TestAC_039_14_*` |
| AC-039-11 | FR-026 | `test_ac_039_11_a_cancel_stops_at_the_next_step_and_stores_nothing` |
| AC-039-12 | FR-018 | `test_ac_039_12_*`; the job `image` runs `make images` |
| AC-039-13 | NFR | `test_ac_039_13_the_log_has_sizes_and_nothing_of_the_image`, `TestAC_039_14_*` |
| AC-039-14 | FR-018 | `TestAC_039_14_APhotoIsResizedFromTheAPIToTheStorage` (Go integration) |
| AC-039-15 | FR-018 | `test_ac_039_15_the_documents_describe_the_task_type` |

## Open questions
- None.
