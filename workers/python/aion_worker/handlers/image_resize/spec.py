"""The checks of the payload of image.resize. Errors name the field and never a value."""

from __future__ import annotations

from dataclasses import dataclass
from typing import Any

from aion_worker.sdk import PermanentError

MODES = ("fit", "fill", "stretch")
FORMATS = ("jpeg", "png", "webp")


@dataclass(frozen=True)
class ImageSpec:
    input: str
    width: int | None
    height: int | None
    mode: str
    format: str | None
    quality: int
    allow_upscale: bool


def _wrong(field: str, message: str) -> PermanentError:
    return PermanentError(f"{field}: {message}")


def _number(payload: dict[str, Any], field: str, most: int) -> int | None:
    if field not in payload:
        return None
    value = payload[field]
    # A JSON Schema takes 100.0 as the integer 100, and so does this.
    whole = type(value) is int or (type(value) is float and value.is_integer())
    if not whole or not 1 <= value <= most:
        raise _wrong(field, f"has to be an integer from 1 to {most}")
    return int(value)


def parse(payload: Any) -> ImageSpec:
    if not isinstance(payload, dict):
        raise _wrong("payload", "has to be an object")
    known = {"input", "width", "height", "mode", "format", "quality", "allow_upscale"}
    if not set(payload) <= known:
        raise _wrong("payload", "has unknown properties")
    source = payload.get("input")
    if not isinstance(source, str) or not source.startswith("s3://"):
        raise _wrong("input", "has to be a reference s3://<bucket>/<key>")
    width, height = _number(payload, "width", 10000), _number(payload, "height", 10000)
    mode = payload.get("mode", "fit")
    if mode not in MODES:
        raise _wrong("mode", "has to be fit, fill or stretch")
    if width is None and height is None:
        raise _wrong("width", "width or height is required")
    if mode != "fit" and (width is None or height is None):
        raise _wrong("width" if width is None else "height", f"is required by {mode}")
    wanted = payload.get("format")
    if "format" in payload and wanted not in FORMATS:
        raise _wrong("format", "has to be jpeg, png or webp")
    quality = _number(payload, "quality", 100)
    allow_upscale = payload.get("allow_upscale", False)
    if not isinstance(allow_upscale, bool):
        raise _wrong("allow_upscale", "has to be true or false")
    return ImageSpec(source, width, height, mode, wanted, quality or 85, allow_upscale)
