"""The handlers of the worker. Importing this package registers them."""

from aion_worker.handlers import csv_process, image_resize
from aion_worker.handlers.storage_hook import StorageHook
from aion_worker.sdk import default_registry

_storage = StorageHook(default_registry)
csv_process.install(default_registry, _storage)
image_resize.install(default_registry, _storage)
