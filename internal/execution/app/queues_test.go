package app_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/audit"
	"github.com/Morraban-Grid/aion-grid/internal/execution/app"
	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// fakeControl keeps the state of the queues in memory.
type fakeControl struct {
	states map[string]domain.QueueState
	calls  []string
	err    error
}

func newControl() *fakeControl { return &fakeControl{states: map[string]domain.QueueState{}} }

func (f *fakeControl) State(_ context.Context, queue domain.Queue) (domain.QueueState, error) {
	f.calls = append(f.calls, "state "+queue.String())
	if f.err != nil {
		return domain.QueueState{}, f.err
	}
	return f.states[queue.String()], nil
}

func (f *fakeControl) Pause(_ context.Context, queue domain.Queue) (bool, error) {
	f.calls = append(f.calls, "pause "+queue.String())
	if f.err != nil {
		return false, f.err
	}
	state := f.states[queue.String()]
	was := state.Paused
	state.Paused = true
	f.states[queue.String()] = state
	return was, nil
}

func (f *fakeControl) Resume(_ context.Context, queue domain.Queue) (bool, error) {
	f.calls = append(f.calls, "resume "+queue.String())
	if f.err != nil {
		return false, f.err
	}
	state := f.states[queue.String()]
	was := state.Paused
	state.Paused = false
	f.states[queue.String()] = state
	return was, nil
}

type fakeAudit struct {
	entries []audit.Entry
	fail    error
}

func (f *fakeAudit) Record(_ context.Context, entry audit.Entry) error {
	if f.fail != nil {
		return f.fail
	}
	f.entries = append(f.entries, entry)
	return nil
}

var weights = domain.Weights{Critical: 8, High: 4, Default: 2, Low: 1}

func newQueues(control *fakeControl, log *fakeAudit) *app.Queues {
	return app.NewQueues(app.QueuesConfig{Control: control, Audit: log, Weights: weights})
}

// AC-033-01, AC-033-02
func TestAC_033_01_02_ListHasTheEightQueues(t *testing.T) {
	control := newControl()
	control.states["go.default"] = domain.QueueState{
		Depth: domain.Depth{Pending: 3, Active: 1, Scheduled: 2, Retry: 4, Archived: 5}, ProcessedToday: 9, FailedToday: 2,
		Latency: 7 * time.Second,
	}
	control.states["py.low"] = domain.QueueState{Paused: true}
	stats, err := newQueues(control, &fakeAudit{}).List(context.Background())
	require.NoError(t, err)
	require.Len(t, stats, 8)
	assert.Equal(t, "go.critical", stats[0].Queue.String())
	assert.Equal(t, 8, stats[0].Weight)
	assert.Equal(t, 2, stats[2].Weight)
	assert.Equal(t, domain.Depth{Pending: 3, Active: 1, Scheduled: 2, Retry: 4, Archived: 5}, stats[2].Depth)
	assert.Equal(t, 9, stats[2].ProcessedToday)
	assert.Equal(t, 2, stats[2].FailedToday)
	assert.Equal(t, 7*time.Second, stats[2].Latency)
	assert.False(t, stats[0].Paused)
	assert.True(t, stats[7].Paused)
	assert.Equal(t, domain.Depth{}, stats[1].Depth, "a queue that nobody used has zeros")
}

// AC-033-12: a broker that does not answer is not hidden.
func TestAC_033_12_ListWhenTheBrokerFails(t *testing.T) {
	control := newControl()
	control.err = kernel.NewError(kernel.KindUnavailable, "the broker is not available")
	_, err := newQueues(control, &fakeAudit{}).List(context.Background())
	require.Error(t, err)
	assert.Equal(t, kernel.KindUnavailable, kernel.KindOf(err))
}

// AC-033-03, AC-033-05, AC-033-08
func TestAC_033_03_05_08_PauseAndResumeAreAudited(t *testing.T) {
	control, log := newControl(), &fakeAudit{}
	queues := newQueues(control, log)

	paused, err := queues.Pause(context.Background(), "go.high", "client-a")
	require.NoError(t, err)
	assert.True(t, paused.Paused)
	assert.Equal(t, "go.high", paused.Queue.String())
	assert.Equal(t, 4, paused.Weight)
	require.Len(t, log.entries, 1)
	assert.Equal(t, audit.Entry{
		Entity: "queue", EntityID: "go.high", Action: "pause", FromState: "active", ToState: "paused", Actor: "client-a",
	}, log.entries[0])

	resumed, err := queues.Resume(context.Background(), "go.high", "client-b")
	require.NoError(t, err)
	assert.False(t, resumed.Paused)
	require.Len(t, log.entries, 2)
	assert.Equal(t, audit.Entry{
		Entity: "queue", EntityID: "go.high", Action: "resume", FromState: "paused", ToState: "active", Actor: "client-b",
	}, log.entries[1])
}

// AC-033-06, AC-033-08: repeating the call changes nothing, and the entry shows equal states.
func TestAC_033_06_08_RepeatingIsAllowed(t *testing.T) {
	control, log := newControl(), &fakeAudit{}
	queues := newQueues(control, log)
	_, err := queues.Pause(context.Background(), "py.low", "c")
	require.NoError(t, err)
	again, err := queues.Pause(context.Background(), "py.low", "c")
	require.NoError(t, err)
	assert.True(t, again.Paused)
	require.Len(t, log.entries, 2)
	assert.Equal(t, "paused", log.entries[1].FromState)
	assert.Equal(t, "paused", log.entries[1].ToState)

	_, err = queues.Resume(context.Background(), "go.low", "c")
	require.NoError(t, err)
	require.Len(t, log.entries, 3)
	assert.Equal(t, "active", log.entries[2].FromState)
	assert.Equal(t, "active", log.entries[2].ToState)
}

// AC-033-07: an unknown name is not found, and nothing is changed or written.
func TestAC_033_07_UnknownQueue(t *testing.T) {
	control, log := newControl(), &fakeAudit{}
	queues := newQueues(control, log)
	for _, name := range []string{"", "go", "go.urgent", "x\x00y", "../go.default"} {
		_, err := queues.Pause(context.Background(), name, "c")
		require.Error(t, err, name)
		assert.Equal(t, kernel.KindNotFound, kernel.KindOf(err), name)
		_, err = queues.Resume(context.Background(), name, "c")
		require.Error(t, err, name)
		assert.Equal(t, kernel.KindNotFound, kernel.KindOf(err), name)
	}
	assert.Empty(t, control.calls)
	assert.Empty(t, log.entries)
}

// AC-033-12: a failure of the broker writes nothing to the audit log.
func TestAC_033_12_BrokerDownWritesNoAudit(t *testing.T) {
	control, log := newControl(), &fakeAudit{}
	control.err = kernel.NewError(kernel.KindUnavailable, "the broker is not available")
	queues := newQueues(control, log)
	_, err := queues.Pause(context.Background(), "go.default", "c")
	assert.Equal(t, kernel.KindUnavailable, kernel.KindOf(err))
	_, err = queues.Resume(context.Background(), "go.default", "c")
	assert.Equal(t, kernel.KindUnavailable, kernel.KindOf(err))
	assert.Empty(t, log.entries)
}

// AC-033-13: when the entry cannot be written the queue keeps its state, and repeating writes it.
func TestAC_033_13_AuditFailureKeepsTheState(t *testing.T) {
	control, log := newControl(), &fakeAudit{fail: errors.New("database down")}
	queues := newQueues(control, log)
	_, err := queues.Pause(context.Background(), "go.default", "c")
	require.Error(t, err)
	assert.True(t, control.states["go.default"].Paused, "the queue stays paused")

	log.fail = nil
	_, err = queues.Pause(context.Background(), "go.default", "c")
	require.NoError(t, err)
	require.Len(t, log.entries, 1)
	assert.Equal(t, "pause", log.entries[0].Action)
}
