//go:build integration

package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// AC-026-01, AC-026-02, AC-026-04, AC-026-05
func TestAC_026_01_02_04_05_ATimeoutIsRecordedAsATimeout(t *testing.T) {
	rig := newRelayRig(t)
	logs := quickWorker(t, rig, nil)

	slow := rig.chaosJob(t, `{"sleep_ms":60000}`, 1, 1)
	broken := rig.chaosJob(t, `{"fail_times":100}`, 30, 1)
	rig.waitFor(t, slow, "dead")
	rig.waitFor(t, broken, "dead")

	assert.Equal(t, "1:timeout 2:timeout", rig.executions(t, slow), "a timeout is retried and spends a retry")
	assert.Equal(t, 2, rig.attemptCount(t, slow))
	assert.Contains(t, rig.lastError(t, slow), "timeout")
	assert.Equal(t, 1, retrying(t, rig, slow))
	assert.Equal(t, "1:retryable_error 2:retryable_error", rig.executions(t, broken), "an error is not a timeout")

	assert.Contains(t, logs.String(), "attempt timed out")
	assert.Contains(t, logs.String(), slow.String())
	assert.NotContains(t, logs.String(), "sleep_ms", "the payload is not logged")
}
