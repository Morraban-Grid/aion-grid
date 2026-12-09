package domain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// AC-017-02
func TestAC_017_02_QueueNames(t *testing.T) {
	for runtime, prefix := range map[string]string{"go": "go", "python": "py"} {
		for _, priority := range []string{"critical", "high", "default", "low"} {
			queue, err := domain.NewQueue(runtime, priority)
			require.NoError(t, err, "%s %s", runtime, priority)
			assert.Equal(t, prefix+"."+priority, queue.String())
		}
	}
	for _, bad := range [][2]string{{"", "default"}, {"rust", "default"}, {"Go", "default"}, {"go", ""}, {"go", "urgent"}, {"go", "Default"}, {"go", "go.default"}} {
		_, err := domain.NewQueue(bad[0], bad[1])
		require.Error(t, err, "%v", bad)
		assert.Equal(t, kernel.KindInvalidInput, kernel.KindOf(err), "%v", bad)
	}
}

// AC-017-03
func TestAC_017_03_Weights(t *testing.T) {
	got, err := domain.Queues("go", domain.Weights{Critical: 8, High: 4, Default: 2, Low: 1})
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"go.critical": 8, "go.high": 4, "go.default": 2, "go.low": 1}, got)

	got, err = domain.Queues("python", domain.Weights{Critical: 9, High: 5, Default: 3, Low: 2})
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"py.critical": 9, "py.high": 5, "py.default": 3, "py.low": 2}, got)

	_, err = domain.Queues("rust", domain.Weights{Critical: 8, High: 4, Default: 2, Low: 1})
	assert.Error(t, err)
	for _, weights := range []domain.Weights{{0, 4, 2, 1}, {8, 0, 2, 1}, {8, 4, 0, 1}, {8, 4, 2, 0}, {8, 4, 2, -1}} {
		_, err = domain.Queues("go", weights)
		require.Error(t, err, "%+v", weights)
		assert.Equal(t, kernel.KindInvalidInput, kernel.KindOf(err))
	}
}

func goDefault(t *testing.T) domain.Queue {
	t.Helper()
	queue, err := domain.NewQueue("go", "default")
	require.NoError(t, err)
	return queue
}

func TestJobValidate(t *testing.T) {
	good := domain.Job{
		TaskID: "0190f3c4-0000-7000-8000-000000000001", Type: "chaos.run", Queue: goDefault(t),
		Payload: []byte(`{"sleep_ms":1}`), Timeout: time.Minute, MaxRetry: 5,
	}
	require.NoError(t, good.Validate())

	for name, change := range map[string]func(*domain.Job){
		"no task id":       func(j *domain.Job) { j.TaskID = "" },
		"no type":          func(j *domain.Job) { j.Type = "" },
		"no queue":         func(j *domain.Job) { j.Queue = domain.Queue{} },
		"no payload":       func(j *domain.Job) { j.Payload = nil },
		"zero timeout":     func(j *domain.Job) { j.Timeout = 0 },
		"negative timeout": func(j *domain.Job) { j.Timeout = -time.Second },
		"negative retries": func(j *domain.Job) { j.MaxRetry = -1 },
	} {
		job := good
		change(&job)
		err := job.Validate()
		require.Error(t, err, name)
		assert.Equal(t, kernel.KindInvalidInput, kernel.KindOf(err), name)
	}

	zero := good
	zero.MaxRetry = 0
	assert.NoError(t, zero.Validate(), "no retries is valid")
}

func TestErrorsAreConflicts(t *testing.T) {
	assert.Equal(t, kernel.KindConflict, kernel.KindOf(domain.ErrAlreadyEnqueued))
	assert.Equal(t, kernel.KindConflict, kernel.KindOf(domain.ErrActive))
	assert.False(t, errors.Is(domain.ErrActive, domain.ErrAlreadyEnqueued))
}
