import io
import json

from aion_worker.log import StructuredLogger


# AC-037-12
def test_ac_037_12_a_line_is_json_with_the_worker_id_and_the_fields() -> None:
    out = io.StringIO()
    log = StructuredLogger("info", "worker-1", out)
    log.info("assignment started", task_id="t-1", attempt=2)
    log.debug("not shown")
    log.error("failed", reason="boom")
    lines = [json.loads(line) for line in out.getvalue().splitlines()]
    assert len(lines) == 2
    assert lines[0]["msg"] == "assignment started"
    assert lines[0]["level"] == "info"
    assert (lines[0]["worker_id"], lines[0]["task_id"], lines[0]["attempt"]) == ("worker-1", "t-1", 2)
    assert lines[0]["service"] == "aion" and lines[0]["role"] == "python-worker"
    assert lines[0]["time"].endswith("Z")
    assert lines[1]["level"] == "error"


def test_the_level_filters() -> None:
    out = io.StringIO()
    StructuredLogger("debug", "w", out).debug("shown")
    assert "shown" in out.getvalue()
    out = io.StringIO()
    StructuredLogger("warn", "w", out).info("hidden")
    assert out.getvalue() == ""
