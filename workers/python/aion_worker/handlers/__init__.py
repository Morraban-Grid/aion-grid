"""The handlers of the worker. Importing this package registers them."""

from aion_worker.handlers import csv_process
from aion_worker.sdk import default_registry

csv_process.install(default_registry)
