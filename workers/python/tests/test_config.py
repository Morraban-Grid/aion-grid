import uuid

import pytest

from aion_worker.config import ConfigError, Settings

TOKEN = {"AION_GATEWAY_TOKEN": "s3cr3t-token"}


# AC-037-02
def test_ac_037_02_the_defaults() -> None:
    settings = Settings.load(TOKEN)
    assert settings.gateway_addr == "127.0.0.1:50061"
    assert settings.token == "s3cr3t-token"
    assert uuid.UUID(settings.worker_id)
    assert settings.concurrency == 4
    assert settings.grace == 30.0
    assert settings.log_level == "info"
    assert settings.handler_modules == ("aion_worker.handlers",)
    assert Settings.load(TOKEN).worker_id != settings.worker_id, "a new id each start"


# AC-037-02
def test_ac_037_02_the_values_of_the_environment() -> None:
    worker_id = str(uuid.uuid4())
    settings = Settings.load(
        TOKEN
        | {
            "AION_GATEWAY_ADDR": "gateway:50051",
            "AION_WORKER_ID": worker_id,
            "AION_WORKER_CONCURRENCY": "7",
            "AION_SHUTDOWN_GRACE": "1m",
            "AION_LOG_LEVEL": "debug",
            "AION_HANDLER_MODULES": "a.b, c",
        }
    )
    assert (settings.gateway_addr, settings.worker_id, settings.concurrency) == (
        "gateway:50051",
        worker_id,
        7,
    )
    assert (settings.grace, settings.log_level, settings.handler_modules) == (60.0, "debug", ("a.b", "c"))


# AC-037-02
@pytest.mark.parametrize(("value", "seconds"), [("30s", 30.0), ("2m", 120.0), ("500ms", 0.5), ("1h", 3600.0)])
def test_ac_037_02_durations(value: str, seconds: float) -> None:
    assert Settings.load(TOKEN | {"AION_SHUTDOWN_GRACE": value}).grace == seconds


# AC-037-02
@pytest.mark.parametrize(
    ("name", "value"),
    [
        ("AION_WORKER_CONCURRENCY", "0"),
        ("AION_WORKER_CONCURRENCY", "many"),
        ("AION_SHUTDOWN_GRACE", "soon"),
        ("AION_SHUTDOWN_GRACE", "0s"),
        ("AION_WORKER_ID", "not-a-uuid"),
        ("AION_LOG_LEVEL", "loud"),
        ("AION_GATEWAY_ADDR", "no-port"),
        ("AION_HANDLER_MODULES", ",,"),
    ],
)
def test_ac_037_02_a_wrong_value_names_the_variable_and_hides_the_value(name: str, value: str) -> None:
    with pytest.raises(ConfigError) as error:
        Settings.load(TOKEN | {name: value})
    assert name in str(error.value)
    assert value not in str(error.value) or value in name


# AC-037-02
def test_ac_037_02_the_token_is_required_and_every_error_is_listed() -> None:
    with pytest.raises(ConfigError) as error:
        Settings.load({"AION_WORKER_CONCURRENCY": "0"})
    assert "AION_GATEWAY_TOKEN" in str(error.value)
    assert "AION_WORKER_CONCURRENCY" in str(error.value)
