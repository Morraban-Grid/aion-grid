package app_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/execution/app"
	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
)

func chaos(ctx context.Context, payload string, attempt int) (domain.Result, error) {
	return app.Chaos{}.Handle(ctx, domain.Input{Type: "chaos.run", Payload: []byte(payload), Attempt: attempt})
}

// AC-021-01, AC-021-02
func TestAC_021_01_02_ChaosSucceeds(t *testing.T) {
	result, err := chaos(context.Background(), `{}`, 1)
	require.NoError(t, err)
	assert.JSONEq(t, `{"slept_ms":0,"attempt":1}`, string(result.JSON))
	assert.Empty(t, result.Refs)

	began := time.Now()
	result, err = chaos(context.Background(), `{"sleep_ms":60}`, 3)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, time.Since(began), 60*time.Millisecond)
	assert.JSONEq(t, `{"slept_ms":60,"attempt":3}`, string(result.JSON))
}

// AC-021-03, AC-021-08
func TestAC_021_03_08_ChaosAndItsContext(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	began := time.Now()
	_, err := chaos(ctx, `{"sleep_ms":60000}`, 1)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.False(t, domain.IsPermanent(err))
	assert.Less(t, time.Since(began), 5*time.Second)

	began = time.Now()
	_, err = chaos(ctx, `{"sleep_ms":100,"ignore_cancellation":true}`, 1)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, time.Since(began), 100*time.Millisecond, "it does not stop when asked")
}

// AC-021-04, AC-021-05, AC-021-07
func TestAC_021_04_05_07_ChaosFails(t *testing.T) {
	for attempt := 1; attempt <= 2; attempt++ {
		_, err := chaos(context.Background(), `{"fail_times":2}`, attempt)
		require.Error(t, err)
		assert.False(t, domain.IsPermanent(err))
	}
	_, err := chaos(context.Background(), `{"fail_times":2}`, 3)
	assert.NoError(t, err)

	_, err = chaos(context.Background(), `{"fail_permanently":true,"fail_times":5}`, 1)
	assert.True(t, domain.IsPermanent(err), "permanent comes before fail_times")

	assert.Panics(t, func() { _, _ = chaos(context.Background(), `{"panic":true,"fail_permanently":true}`, 1) })

	for _, bad := range []string{`[`, `{"sleep_ms":"x"}`, `{"unknown":1}`, `{"sleep_ms":-1}`, `{"sleep_ms":3600001}`} {
		_, err := chaos(context.Background(), bad, 1)
		assert.True(t, domain.IsPermanent(err), bad)
	}
}

// AC-021-06
func TestAC_021_06_PermanentErrors(t *testing.T) {
	cause := errors.New("boom")
	assert.True(t, domain.IsPermanent(domain.Permanent(cause)))
	assert.True(t, domain.IsPermanent(fmt.Errorf("wrapped: %w", domain.Permanent(cause))))
	assert.ErrorIs(t, domain.Permanent(cause), cause)
	assert.Equal(t, "boom", domain.Permanent(cause).Error())
	assert.False(t, domain.IsPermanent(cause))
	assert.False(t, domain.IsPermanent(nil))
	assert.NoError(t, domain.Permanent(nil))

	a := running(time.Minute)
	r, _ := runner(a, func(context.Context, domain.Input) (domain.Result, error) {
		return domain.Result{}, domain.Permanent(cause)
	})
	assert.Equal(t, domain.VerdictDone, r.Run(context.Background(), deliveryOf(a)))
	ending := a.ending(t)
	assert.Equal(t, domain.EndRejected, ending.Kind)
	assert.Equal(t, "boom", ending.Error)
}
