"""Python worker of Aion-Grid: the SDK to write handlers and the worker that runs them."""

from importlib.metadata import PackageNotFoundError, version

from aion_worker.sdk import (
    Cancelled,
    Context,
    HandlerRegistry,
    PermanentError,
    Result,
    Task,
    default_registry,
    handler,
)

try:
    __version__ = version("aion-worker")
except PackageNotFoundError:  # pragma: no cover - the package is always installed
    __version__ = "0.0.0"

__all__ = [
    "Cancelled",
    "Context",
    "HandlerRegistry",
    "PermanentError",
    "Result",
    "Task",
    "__version__",
    "default_registry",
    "handler",
]
