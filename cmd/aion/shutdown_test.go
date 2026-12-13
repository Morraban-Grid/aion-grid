package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// AC-030-04
func TestAC_030_04_TheHandlersAndTheReserveFitTheGrace(t *testing.T) {
	for grace, drain := range map[time.Duration]time.Duration{
		30 * time.Second: 22 * time.Second,
		16 * time.Second: 8 * time.Second,
		6 * time.Second:  3 * time.Second,
		4 * time.Second:  2 * time.Second,
		time.Second:      500 * time.Millisecond,
	} {
		assert.Equal(t, drain, drainTimeout(grace), grace)
	}
	for _, grace := range []time.Duration{time.Second, 3 * time.Second, 10 * time.Second, 30 * time.Second, 5 * time.Minute} {
		reserve := grace - drainTimeout(grace)
		assert.Positive(t, drainTimeout(grace), grace)
		assert.LessOrEqual(t, reserve, grace/2, grace)
		assert.GreaterOrEqual(t, reserve, min(8*time.Second, grace/2), "time to save the attempts, the status and to close Asynq")
	}
}
