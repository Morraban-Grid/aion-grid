from aion_worker.backoff import Backoff


# AC-037-11
def test_ac_037_11_the_waits_double_up_to_the_cap() -> None:
    backoff = Backoff(base=1.0, cap=30.0, rng=lambda: 1.0)
    assert [backoff.next() for _ in range(7)] == [1.0, 2.0, 4.0, 8.0, 16.0, 30.0, 30.0]
    backoff.reset()
    assert backoff.next() == 1.0


# AC-037-11
def test_ac_037_11_full_jitter_stays_between_zero_and_the_wait() -> None:
    backoff = Backoff(base=1.0, cap=30.0, rng=lambda: 0.5)
    assert [backoff.next() for _ in range(3)] == [0.5, 1.0, 2.0]
    assert Backoff(rng=lambda: 0.0).next() == 0.0
