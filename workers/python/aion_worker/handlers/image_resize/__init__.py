"""image.resize: resize and store an image (spec 039, ADR-0136)."""

from __future__ import annotations

from aion_worker.handlers.image_resize.handler import process
from aion_worker.handlers.storage_hook import StorageHook
from aion_worker.sdk import Context, HandlerRegistry, Result, Task

TASK_TYPE = "image.resize"


def install(registry: HandlerRegistry, storage: StorageHook) -> None:
    """Register the handler; it uses the storage of the hook."""

    def run(task: Task, context: Context) -> Result:
        return process(task, context, storage.store, storage.max_file)

    registry.register(TASK_TYPE, run)
