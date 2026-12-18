"""The object storage of the handlers, made once when the worker starts (ADR-0135)."""

from __future__ import annotations

from collections.abc import Callable, Mapping

from aion_worker.config import StorageSettings
from aion_worker.sdk import HandlerRegistry
from aion_worker.storage import ObjectStore, Store


class StorageHook:
    """What the handlers of a registry share: the store and the limit of a file."""

    store: Store
    max_file: int

    def __init__(
        self, registry: HandlerRegistry, make_store: Callable[[StorageSettings], Store] = ObjectStore
    ) -> None:
        self._make_store = make_store
        registry.on_start(self._start)

    def _start(self, env: Mapping[str, str]) -> None:
        settings = StorageSettings.load(env)
        self.store = self._make_store(settings)
        self.max_file = settings.max_file
