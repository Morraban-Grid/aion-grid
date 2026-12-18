# ADR-0136 — image.resize has three modes and never enlarges unless asked
Status: Accepted
Date: 2026-12-18
## Context
`docs/SPEC.md` says that `image.resize` resizes an image of SeaweedFS with Pillow and stores the output. It does not say
how the requested size applies to an image with other proportions, which formats it takes, or whether it enlarges.
## Decision
The payload of `image.resize` is an object without other properties:

- `input` (required): `s3://<bucket>/<key>`, as in `csv.process` (ADR-0135).
- `width`, `height`: integers from 1 to 10000. `fit` needs at least one of them; `fill` and `stretch` need both.
- `mode` (optional): `fit` (default) keeps the proportions inside the box; `fill` covers the box and cuts the center;
  `stretch` gives the box even if the image is deformed.
- `format` (optional): `jpeg`, `png` or `webp`; by default the one of the input, which is one of the three.
- `quality` (optional): 1 to 100, 85 by default, for `jpeg` and `webp`; it has no effect on `png`.
- `allow_upscale` (optional, false): without it the image is never enlarged. `fit` keeps the size of the image; `fill`
  gives the largest size with the proportions of the box that the image covers; `stretch` caps each side.

The EXIF orientation is applied and the metadata (EXIF with its location, comments) are removed; the color profile is
kept. Transparency is put on white for `jpeg`. An image of more than 40 million pixels (input or output) and an animated
image are permanent failures.

The output is `result.jpg`, `result.png` or `result.webp`. The result JSON has `file`, `format`, `width`, `height`,
`size`, `source_width` and `source_height` (after the orientation).
## Alternatives considered
Only `fit` (too little for thumbnails of a fixed size); enlarging by default (blurry results without being asked).
## Consequences
Cropping at a chosen point, filters, rotation and animation need a new spec. Pillow is a new dependency of the worker.
