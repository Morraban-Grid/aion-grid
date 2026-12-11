package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
)

// maxChaosSleep is the longest sleep_ms of the schema (ADR-0087).
const maxChaosSleep = int64(time.Hour / time.Millisecond)

// Chaos is the handler of chaos.run, the test task whose payload says how it behaves (ADR-0087).
// It has no effect outside its result, so it is safe to repeat.
type Chaos struct{}

type chaosPayload struct {
	SleepMS            int64 `json:"sleep_ms"`
	FailTimes          int   `json:"fail_times"`
	FailPermanently    bool  `json:"fail_permanently"`
	Panic              bool  `json:"panic"`
	IgnoreCancellation bool  `json:"ignore_cancellation"`
}

// Handle sleeps, and then panics, fails or succeeds, in that order.
func (Chaos) Handle(ctx context.Context, input domain.Input) (domain.Result, error) {
	var payload chaosPayload
	decoder := json.NewDecoder(bytes.NewReader(input.Payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&payload); err != nil || payload.SleepMS < 0 || payload.SleepMS > maxChaosSleep {
		return domain.Result{}, domain.Permanent(errors.New("the payload of chaos.run is not valid"))
	}

	if err := sleep(ctx, time.Duration(payload.SleepMS)*time.Millisecond, payload.IgnoreCancellation); err != nil {
		return domain.Result{}, err
	}
	switch {
	case payload.Panic:
		panic("chaos.run was asked to panic")
	case payload.FailPermanently:
		return domain.Result{}, domain.Permanent(errors.New("chaos.run was asked to fail permanently"))
	case input.Attempt <= payload.FailTimes:
		return domain.Result{}, fmt.Errorf("chaos.run was asked to fail %d times; this is attempt %d",
			payload.FailTimes, input.Attempt)
	}
	result, err := json.Marshal(map[string]int64{"slept_ms": payload.SleepMS, "attempt": int64(input.Attempt)})
	if err != nil {
		return domain.Result{}, fmt.Errorf("write the result: %w", err)
	}
	return domain.Result{JSON: result}, nil
}

func sleep(ctx context.Context, duration time.Duration, ignoreCancellation bool) error {
	if ignoreCancellation {
		time.Sleep(duration)
		return nil
	}
	select {
	case <-time.After(duration):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
