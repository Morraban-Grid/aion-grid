import io
import subprocess
import sys

import pytest

from aion_worker import HandlerRegistry, __version__
from aion_worker.__main__ import main


# AC-037-13
def test_ac_037_13_version() -> None:
    out = subprocess.run(
        [sys.executable, "-m", "aion_worker", "--version"], capture_output=True, text=True, check=True
    )
    assert out.stdout.strip() == f"aion-worker {__version__}"


# AC-037-02
def test_ac_037_02_a_missing_token_ends_with_code_2_and_names_the_variable() -> None:
    err = io.StringIO()
    assert main([], env={}, stderr=err) == 2
    assert "AION_GATEWAY_TOKEN" in err.getvalue()


# AC-037-04
def test_ac_037_04_the_handler_modules_are_imported_and_no_handler_is_code_2(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    monkeypatch.setattr("aion_worker.__main__.default_registry", HandlerRegistry())
    err = io.StringIO()
    code = main([], env={"AION_GATEWAY_TOKEN": "t", "AION_HANDLER_MODULES": "aion_worker"}, stderr=err)
    assert code == 2
    assert "no handler" in err.getvalue()


# AC-037-04
def test_ac_037_04_a_module_that_cannot_be_imported_is_code_2() -> None:
    err = io.StringIO()
    code = main([], env={"AION_GATEWAY_TOKEN": "t", "AION_HANDLER_MODULES": "does.not.exist"}, stderr=err)
    assert code == 2
    assert "does.not.exist" in err.getvalue()


def test_unknown_arguments_are_code_2() -> None:
    with pytest.raises(SystemExit) as stop:
        main(["--nope"], env={}, stderr=io.StringIO())
    assert stop.value.code == 2


# AC-038-12
def test_ac_038_12_the_default_handlers_need_the_storage_settings() -> None:
    out = subprocess.run(
        [sys.executable, "-m", "aion_worker"],
        capture_output=True,
        text=True,
        env={"AION_GATEWAY_TOKEN": "t", "AION_S3_ACCESS_KEY": "the-access-key"},
        check=False,
        timeout=30,
    )
    assert out.returncode == 2
    assert "AION_S3_ENDPOINT" in out.stderr and "AION_S3_SECRET_KEY" in out.stderr
    assert "the-access-key" not in out.stderr
