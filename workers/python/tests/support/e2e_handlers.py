"""The handler of the end-to-end test: the Go test sends the mode in the payload (AC-037-14)."""

from aion_worker import Context, PermanentError, Task, handler


@handler("chaos.run")
def run(task: Task, context: Context) -> dict[str, object]:
    mode = task.payload.get("mode", "ok")
    if mode == "retryable":
        raise RuntimeError("try again later")
    if mode == "permanent":
        raise PermanentError("this input can never work")
    if mode == "wait":
        context.cancelled.wait(120)
        context.raise_if_cancelled()
    return {"echo": task.payload, "attempt": task.attempt}
