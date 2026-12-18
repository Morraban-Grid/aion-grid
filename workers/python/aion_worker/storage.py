"""The objects that the handlers read and write (ADR-0135). Messages never carry a key or an address."""

from __future__ import annotations

import uuid
from collections.abc import Iterator
from contextlib import contextmanager
from pathlib import Path
from typing import Any, Protocol

import urllib3
from minio import Minio
from minio.error import S3Error

from aion_worker.config import StorageSettings
from aion_worker.sdk import PermanentError

_CHUNK = 64 * 1024


class StorageUnavailable(Exception):
    """The storage does not answer or fails: trying again can help."""

    def __init__(self) -> None:
        super().__init__("the file storage is not available")


class Store(Protocol):
    def download(self, reference: str, path: Path) -> None: ...

    def put(self, task_id: str, name: str, content_type: str, path: Path) -> str: ...


@contextmanager
def _answering() -> Iterator[None]:
    """Turn any failure of the client into one without the address or the key."""
    try:
        yield
    except PermanentError, StorageUnavailable:
        raise
    except Exception as error:
        raise StorageUnavailable from error


class ObjectStore:
    def __init__(self, settings: StorageSettings, client: Any = None) -> None:
        self._bucket = settings.bucket
        self._max_file = settings.max_file
        self._client = client or Minio(
            endpoint=settings.host,
            access_key=settings.access_key,
            secret_key=settings.secret_key,
            secure=settings.secure,
            region="us-east-1",
            http_client=urllib3.PoolManager(
                timeout=urllib3.Timeout(connect=5, read=60),
                retries=urllib3.Retry(total=2, backoff_factor=0.2, status_forcelist=[500, 502, 503, 504]),
            ),
        )

    def download(self, reference: str, path: Path) -> None:
        """Copy the object of s3://<bucket>/<key> into a file, no bigger than the limit."""
        bucket, _, key = reference.removeprefix("s3://").partition("/")
        if not reference.startswith("s3://") or bucket != self._bucket or not key:
            raise PermanentError("input: has to be an object of the bucket of the worker")
        with _answering():
            try:
                size = self._client.stat_object(bucket_name=bucket, object_name=key).size
            except S3Error as error:
                # A missing bucket looks like a missing object, and it is not the client's fault.
                if error.code != "NoSuchKey" or not self._client.bucket_exists(bucket_name=bucket):
                    raise
                raise PermanentError("input: the object does not exist") from None
            if (size or 0) > self._max_file:  # the copy below is limited too
                raise self._too_big()
            response = self._client.get_object(bucket_name=bucket, object_name=key)
            try:
                copied = 0
                with path.open("wb") as file:
                    for chunk in response.stream(_CHUNK):
                        copied += len(chunk)
                        if copied > self._max_file:
                            raise self._too_big()
                        file.write(chunk)
            finally:
                response.close()
                response.release_conn()

    def put(self, task_id: str, name: str, content_type: str, path: Path) -> str:
        """Store a file of a task, replacing the one of an earlier attempt, and return its reference."""
        try:
            key = f"{uuid.UUID(task_id)}/{name}"
        except ValueError:
            raise PermanentError("the task id is not a UUID") from None
        with _answering():
            # SeaweedFS creates a missing bucket on the first write, so a wrong name is noticed here.
            if not self._client.bucket_exists(bucket_name=self._bucket):
                raise StorageUnavailable
            self._client.fput_object(
                bucket_name=self._bucket, object_name=key, file_path=str(path), content_type=content_type
            )
        return f"s3://{self._bucket}/{key}"

    def _too_big(self) -> PermanentError:
        return PermanentError(f"input: the object is bigger than {self._max_file} bytes")
