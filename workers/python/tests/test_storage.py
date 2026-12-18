from pathlib import Path
from typing import Any

import pytest
from minio.error import S3Error

from aion_worker import PermanentError
from aion_worker.config import ConfigError, StorageSettings
from aion_worker.storage import ObjectStore, StorageUnavailable

TASK = "01890000-0000-7000-8000-000000000001"
ENV = {"AION_S3_ENDPOINT": "http://127.0.0.1:8333", "AION_S3_ACCESS_KEY": "ak", "AION_S3_SECRET_KEY": "sk"}


def s3_error(code: str) -> S3Error:
    return S3Error(response=None, code=code, message="m", resource="r", request_id="i", host_id="h")  # type: ignore[arg-type]


class Response:
    def __init__(self, content: bytes) -> None:
        self.content, self.closed = content, False

    def stream(self, size: int) -> Any:
        for start in range(0, len(self.content), 4):
            yield self.content[start : start + 4]

    def close(self) -> None:
        self.closed = True

    def release_conn(self) -> None:
        pass


class Info:
    def __init__(self, size: int) -> None:
        self.size = size


class Client:
    def __init__(self, objects: dict[str, bytes] | None = None) -> None:
        self.objects = objects or {}
        self.bucket = True
        self.broken = False
        self.declared: int | None = None
        self.puts: list[tuple[str, str, str, bytes]] = []

    def _check(self) -> None:
        if self.broken:
            raise OSError("connection refused to 10.0.0.1 secret-key")

    def bucket_exists(self, bucket_name: str) -> bool:
        self._check()
        return self.bucket

    def stat_object(self, bucket_name: str, object_name: str) -> Info:
        self._check()
        if object_name not in self.objects:
            raise s3_error("NoSuchKey")
        return Info(len(self.objects[object_name]) if self.declared is None else self.declared)

    def get_object(self, bucket_name: str, object_name: str) -> Response:
        return Response(self.objects[object_name])

    def fput_object(self, bucket_name: str, object_name: str, file_path: str, content_type: str) -> None:
        self._check()
        self.puts.append((bucket_name, object_name, content_type, Path(file_path).read_bytes()))


def store(client: Client, max_file: str = "1KiB") -> ObjectStore:
    return ObjectStore(StorageSettings.load({**ENV, "AION_MAX_FILE": max_file}), client)


# AC-038-04
def test_ac_038_04_an_object_is_downloaded_into_a_file(tmp_path: Path) -> None:
    store(Client({"in/a b.csv": b"hello, world"})).download("s3://aion-files/in/a b.csv", tmp_path / "in")
    assert (tmp_path / "in").read_bytes() == b"hello, world"


# AC-038-04
@pytest.mark.parametrize(
    "reference",
    [
        "s3://other/in/a.csv",
        "s3://aion-files/missing",
        "s3://aion-files/",
        "http://aion-files/a",
        "s3://aion-files/big",
    ],
)
def test_ac_038_04_what_cannot_work_is_permanent(tmp_path: Path, reference: str) -> None:
    with pytest.raises(PermanentError) as error:
        store(Client({"big": b"x" * 2000, "a": b""})).download(reference, tmp_path / "in")
    assert "missing" not in str(error.value)
    assert "other" not in str(error.value)


# AC-038-04
def test_ac_038_04_an_object_that_grows_past_the_limit_is_permanent(tmp_path: Path) -> None:
    client = Client({"big": b"x" * 2000})
    client.declared = 1
    with pytest.raises(PermanentError):
        store(client).download("s3://aion-files/big", tmp_path / "in")


# AC-038-04
@pytest.mark.parametrize("fault", ["broken", "bucket"])
def test_ac_038_04_a_storage_that_does_not_work_is_retryable(tmp_path: Path, fault: str) -> None:
    client = Client()
    if fault == "broken":
        client.broken = True
    else:
        client.bucket = False
    with pytest.raises(StorageUnavailable) as error:
        store(client).download("s3://aion-files/a", tmp_path / "in")
    assert str(error.value) == "the file storage is not available"


# AC-038-10
def test_ac_038_10_a_file_is_stored_under_the_task(tmp_path: Path) -> None:
    (tmp_path / "out").write_bytes(b"a,b\n")
    client = Client()
    reference = store(client).put(TASK, "result.csv", "text/csv", tmp_path / "out")
    assert reference == f"s3://aion-files/{TASK}/result.csv"
    assert client.puts == [("aion-files", f"{TASK}/result.csv", "text/csv", b"a,b\n")]


# AC-038-10
def test_ac_038_10_a_task_id_that_is_not_a_uuid_is_not_used_in_a_key(tmp_path: Path) -> None:
    with pytest.raises(PermanentError):
        store(Client()).put("../x", "result.csv", "text/csv", tmp_path / "out")


# AC-038-04
@pytest.mark.parametrize("fault", ["broken", "bucket"])
def test_ac_038_04_a_write_that_fails_is_retryable(tmp_path: Path, fault: str) -> None:
    (tmp_path / "out").write_bytes(b"x")
    client = Client()
    if fault == "broken":
        client.broken = True
    else:
        client.bucket = False
    with pytest.raises(StorageUnavailable):
        store(client).put(TASK, "result.csv", "text/csv", tmp_path / "out")


# AC-038-12
def test_ac_038_12_the_settings_have_defaults() -> None:
    settings = StorageSettings.load(ENV)
    assert (settings.bucket, settings.max_file) == ("aion-files", 32 * 1024 * 1024)
    assert (settings.host, settings.secure) == ("127.0.0.1:8333", False)
    assert StorageSettings.load({**ENV, "AION_S3_ENDPOINT": "https://s3.local/"}).secure
    ObjectStore(settings)  # the real client is built without connecting


# AC-038-12
@pytest.mark.parametrize(
    ("name", "value"),
    [
        ("AION_S3_ENDPOINT", ""),
        ("AION_S3_ENDPOINT", "127.0.0.1:8333"),
        ("AION_S3_ENDPOINT", "http://host/path"),
        ("AION_S3_ENDPOINT", "http://user:pw@host"),
        ("AION_S3_ACCESS_KEY", ""),
        ("AION_S3_SECRET_KEY", ""),
        ("AION_MAX_FILE", "12"),
        ("AION_MAX_FILE", "0MiB"),
    ],
)
def test_ac_038_12_a_wrong_setting_names_the_variable_and_not_the_value(name: str, value: str) -> None:
    with pytest.raises(ConfigError) as error:
        StorageSettings.load({**ENV, name: value})
    assert name in str(error.value)
    if value:
        assert value not in str(error.value)
