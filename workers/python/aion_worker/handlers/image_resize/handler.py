"""The flow of image.resize: check, download, read, resize, write, upload."""

from __future__ import annotations

import tempfile
from pathlib import Path

from aion_worker.handlers.image_resize import picture
from aion_worker.handlers.image_resize.geometry import plan
from aion_worker.handlers.image_resize.spec import parse
from aion_worker.sdk import Context, PermanentError, Result, Task
from aion_worker.storage import Store

_OUTPUTS = {
    "jpeg": ("result.jpg", "image/jpeg"),
    "png": ("result.png", "image/png"),
    "webp": ("result.webp", "image/webp"),
}


def process(task: Task, context: Context, store: Store, max_file: int) -> Result:
    spec = parse(task.payload)
    context.raise_if_cancelled()
    with tempfile.TemporaryDirectory(prefix="aion-image-") as folder:
        source = Path(folder) / "input"
        store.download(spec.input, source)
        context.raise_if_cancelled()
        original = picture.load(source)
        source_width, source_height = original.image.size
        planned = plan(original.image.size, spec)
        picture.check_size(planned.size, "width")
        context.raise_if_cancelled()
        resized = picture.resize(original.image, planned)
        context.raise_if_cancelled()
        kind = spec.format or original.format
        name, content_type = _OUTPUTS[kind]
        target = Path(folder) / name
        picture.save(resized, target, kind, spec.quality, original.icc)
        size = target.stat().st_size
        if size > max_file:
            raise PermanentError(f"output: the image is bigger than {max_file} bytes")
        context.raise_if_cancelled()
        reference = store.put(task.id, name, content_type, target)
    summary = {
        "source_width": source_width,
        "source_height": source_height,
        "width": planned.size[0],
        "height": planned.size[1],
        "format": kind,
    }
    context.info("image resized", **summary)
    return Result({"file": reference, "size": size, **summary}, refs=(reference,))
