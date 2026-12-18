"""python -m aion_worker: the command of the Python worker."""

from __future__ import annotations

import argparse
import importlib
import os
import signal
import sys
from collections.abc import Mapping, Sequence
from typing import TextIO

from aion_worker import __version__, default_registry
from aion_worker.config import ConfigError, Settings
from aion_worker.log import StructuredLogger
from aion_worker.worker import EXIT_CONFIG, Worker


def main(
    argv: Sequence[str] | None = None,
    env: Mapping[str, str] | None = None,
    stderr: TextIO | None = None,
    install_signals: bool = False,
) -> int:
    err = stderr if stderr is not None else sys.stderr
    parser = argparse.ArgumentParser(prog="aion_worker", description="The Python worker of Aion-Grid.")
    parser.add_argument("--version", action="version", version=f"aion-worker {__version__}")
    parser.parse_args(argv)

    try:
        settings = Settings.load(os.environ if env is None else env)
    except ConfigError as error:
        err.write(f"aion_worker: {error}\n")
        return EXIT_CONFIG
    for module in settings.handler_modules:
        try:
            importlib.import_module(module)
        except ImportError:
            err.write(f"aion_worker: cannot import the handler module {module}\n")
            return EXIT_CONFIG
    if len(default_registry) == 0:
        err.write("aion_worker: no handler is registered by the modules of AION_HANDLER_MODULES\n")
        return EXIT_CONFIG
    try:
        default_registry.start(os.environ if env is None else env)
    except ConfigError as error:
        err.write(f"aion_worker: {error}\n")
        return EXIT_CONFIG

    worker = Worker(settings, default_registry, StructuredLogger(settings.log_level, settings.worker_id))
    if install_signals:
        for name in (signal.SIGTERM, signal.SIGINT):
            signal.signal(name, lambda *_: worker.stop())
    return worker.run()


if __name__ == "__main__":  # pragma: no cover
    sys.exit(main(install_signals=True))
