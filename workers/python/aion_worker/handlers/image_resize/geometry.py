"""The size of the output and the part of the source that fills it (ADR-0136)."""

from __future__ import annotations

from dataclasses import dataclass

from aion_worker.handlers.image_resize.spec import ImageSpec

Box = tuple[float, float, float, float]


@dataclass(frozen=True)
class Plan:
    size: tuple[int, int]
    box: Box | None = None  # the part of the source to use; None is all of it


def _round(value: float) -> int:
    return max(1, int(value + 0.5))


def plan(source: tuple[int, int], spec: ImageSpec) -> Plan:
    width, height = source
    if spec.mode == "stretch":
        assert spec.width and spec.height  # noqa: S101 - parse requires both
        if spec.allow_upscale:
            return Plan((spec.width, spec.height))
        return Plan((min(spec.width, width), min(spec.height, height)))
    scales = [wanted / side for wanted, side in ((spec.width, width), (spec.height, height)) if wanted]
    if spec.mode == "fit":
        scale = min(scales) if spec.allow_upscale else min(*scales, 1.0)
        return Plan((_round(width * scale), _round(height * scale)))
    assert spec.width and spec.height  # noqa: S101 - parse requires both
    scale = max(scales)
    cut_width, cut_height = min(width, spec.width / scale), min(height, spec.height / scale)
    left, top = (width - cut_width) / 2, (height - cut_height) / 2
    box = (left, top, left + cut_width, top + cut_height)
    if scale > 1 and not spec.allow_upscale:
        return Plan((_round(cut_width), _round(cut_height)), box)
    return Plan((spec.width, spec.height), box)
