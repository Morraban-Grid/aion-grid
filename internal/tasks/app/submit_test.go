package app_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/audit"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel/kerneltest"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/app"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/domain"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/ports"
)

var now = time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)

// store is an in-memory repository, outbox, audit log and transactor.
type store struct {
	measures []string
	tasks    []domain.Snapshot
	events   []domain.OutboxEvent
	entries  []audit.Entry
	keys     map[string]ports.KeyRecord

	// lostRaces makes the next claims fail as if another request had just claimed the key.
	lostRaces int
	rival     ports.KeyRecord
	auditErr  error
}

func (s *store) Insert(_ context.Context, task domain.Snapshot) error {
	s.tasks = append(s.tasks, task)
	return nil
}

func (s *store) FindKey(_ context.Context, client, key string, at time.Time) (ports.ExistingKey, bool, error) {
	record, found := s.keys[client+"/"+key]
	if !found || !record.ExpiresAt.After(at) {
		return ports.ExistingKey{}, false, nil
	}
	return ports.ExistingKey{BodyHash: record.BodyHash, TaskID: record.TaskID, Status: domain.StatusQueued}, true, nil
}

func (s *store) ClaimKey(_ context.Context, record ports.KeyRecord, at time.Time) (bool, error) {
	if s.lostRaces > 0 {
		s.lostRaces--
		return false, nil
	}
	id := record.ClientID + "/" + record.Key
	if held, found := s.keys[id]; found && held.ExpiresAt.After(at) {
		return false, nil
	}
	s.keys[id] = record
	return true, nil
}

func (s *store) UpdateStatus(context.Context, domain.Snapshot) error { return nil }

func (s *store) Add(_ context.Context, event domain.OutboxEvent) error {
	s.events = append(s.events, event)
	return nil
}

func (s *store) Record(_ context.Context, entry audit.Entry) error {
	if s.auditErr != nil {
		return s.auditErr
	}
	s.entries = append(s.entries, entry)
	return nil
}

// WithinTransaction undoes the writes of fn when it fails.
func (s *store) WithinTransaction(ctx context.Context, fn func(context.Context) error) error {
	tasks, events, entries := len(s.tasks), len(s.events), len(s.entries)
	err := fn(ctx)
	if err != nil {
		s.tasks, s.events, s.entries = s.tasks[:tasks], s.events[:events], s.entries[:entries]
		if s.rival.Key != "" {
			s.keys[s.rival.ClientID+"/"+s.rival.Key] = s.rival
		}
	}
	return err
}

type fixture struct {
	store     *store
	clock     *kerneltest.Clock
	submitter *app.Submitter
	logs      *bytes.Buffer
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	s := &store{keys: map[string]ports.KeyRecord{}}
	clock := kerneltest.NewClock(now)
	logs := &bytes.Buffer{}
	return fixture{store: s, clock: clock, logs: logs, submitter: app.NewSubmitter(app.SubmitterConfig{
		Metrics:  s,
		Registry: registry(t), Tasks: s, Outbox: s, Transactor: s, Audit: s,
		Clock: clock, IDs: kernel.UUIDv7Generator{}, KeyTTL: 24 * time.Hour,
		Logger: slog.New(slog.NewJSONHandler(logs, nil)),
	})}
}

func command(key, hash string) app.SubmitCommand {
	return app.SubmitCommand{
		ClientID: "anonymous", Request: chaos(`{"sleep_ms":7}`), Key: key, BodyHash: hash,
	}
}

func (f fixture) submit(t *testing.T, c app.SubmitCommand) app.Submitted {
	t.Helper()
	result, err := f.submitter.Submit(context.Background(), c)
	require.NoError(t, err)
	return result
}

// AC-012-01, AC-012-02
func TestSubmitStoresEverything(t *testing.T) {
	f := newFixture(t)
	later := now.Add(time.Hour)
	c := command("key-s3cr3t", "hash-1")
	c.ProcessAt = &later
	result := f.submit(t, c)

	assert.Equal(t, domain.StatusPending, result.Status)
	assert.False(t, result.Replayed)
	require.Len(t, f.store.tasks, 1)
	task := f.store.tasks[0]
	assert.Equal(t, result.ID, task.ID)
	assert.Equal(t, "anonymous", task.ClientID)
	assert.Equal(t, domain.PriorityDefault, task.Priority)
	assert.Equal(t, 5*time.Minute, task.Timeout)
	assert.Equal(t, 5, task.MaxRetries)
	assert.Equal(t, &later, task.ProcessAt)
	assert.Equal(t, "key-s3cr3t", task.IdempotencyKey)
	require.Len(t, f.store.events, 1)
	assert.Equal(t, domain.OutboxEnqueue, f.store.events[0].Kind)
	assert.Equal(t, task.ID, f.store.events[0].TaskID)
	assert.Equal(t, []audit.Entry{{
		Entity: "task", EntityID: task.ID.String(), Action: "submit", ToState: "pending",
		Actor: "anonymous", At: now,
	}}, f.store.entries)
	assert.Equal(t, now.Add(24*time.Hour), f.store.keys["anonymous/key-s3cr3t"].ExpiresAt)
	assert.Contains(t, f.logs.String(), task.ID.String())
	assert.NotContains(t, f.logs.String(), "s3cr3t")
	assert.NotContains(t, f.logs.String(), "sleep_ms")
}

// AC-012-02
func TestSubmitFailureStoresNothing(t *testing.T) {
	f := newFixture(t)
	f.store.auditErr = errors.New("disk full")
	_, err := f.submitter.Submit(context.Background(), command("", ""))
	assert.Equal(t, kernel.KindInternal, kernel.KindOf(err))
	assert.Empty(t, f.store.tasks)
	assert.Empty(t, f.store.events)
	assert.Empty(t, f.logs.String())
}

// AC-012-03
func TestAC_012_03_Invalid(t *testing.T) {
	f := newFixture(t)
	c := command("key", "hash")
	c.Request = chaos(`{"panic":1}`)
	_, err := f.submitter.Submit(context.Background(), c)
	assert.Equal(t, []string{"payload.panic"}, fields(t, err))
	assert.Empty(t, f.store.tasks)
	assert.Empty(t, f.store.keys)
}

// AC-012-06
func TestAC_012_06_Replay(t *testing.T) {
	f := newFixture(t)
	first := f.submit(t, command("key", "hash"))
	f.clock.Advance(24*time.Hour - time.Second)
	again := f.submit(t, command("key", "hash"))
	assert.Equal(t, app.Submitted{ID: first.ID, Status: domain.StatusQueued, Replayed: true}, again)
	assert.Len(t, f.store.tasks, 1)

	// Without a key nothing is deduplicated.
	f.submit(t, command("", "hash"))
	f.submit(t, command("", "hash"))
	assert.Len(t, f.store.tasks, 3)
}

// AC-012-07
func TestAC_012_07_DifferentData(t *testing.T) {
	f := newFixture(t)
	f.submit(t, command("key", "hash"))
	_, err := f.submitter.Submit(context.Background(), command("key", "other"))
	assert.Equal(t, kernel.KindConflict, kernel.KindOf(err))
	assert.NotContains(t, err.Error(), "key-")
	assert.Len(t, f.store.tasks, 1)
}

// AC-012-08
func TestAC_012_08_ExpiredKey(t *testing.T) {
	f := newFixture(t)
	first := f.submit(t, command("key", "hash"))
	f.clock.Advance(24 * time.Hour)
	second := f.submit(t, command("key", "other"))
	assert.False(t, second.Replayed)
	assert.NotEqual(t, first.ID, second.ID)
	assert.Equal(t, second.ID, f.store.keys["anonymous/key"].TaskID)
}

// AC-012-09: a request that loses the claim stores nothing and answers with the winner's task.
func TestSubmitLosingTheRace(t *testing.T) {
	f := newFixture(t)
	winner := kernel.UUIDv7Generator{}.NewID()
	f.store.lostRaces = 1
	f.store.rival = ports.KeyRecord{
		ClientID: "anonymous", Key: "key", BodyHash: "hash", TaskID: winner, ExpiresAt: now.Add(time.Hour),
	}
	result := f.submit(t, command("key", "hash"))
	assert.Equal(t, winner, result.ID)
	assert.True(t, result.Replayed)
	assert.Empty(t, f.store.tasks)
	assert.Empty(t, f.store.events)
	assert.Empty(t, f.store.entries)
}

// A claim that keeps failing without a live key ends in an error, not in a loop.
func TestSubmitGivesUp(t *testing.T) {
	f := newFixture(t)
	f.store.lostRaces = 100
	_, err := f.submitter.Submit(context.Background(), command("key", "hash"))
	assert.Equal(t, kernel.KindInternal, kernel.KindOf(err))
	assert.Empty(t, f.store.tasks)
}

func (s *store) Submitted(taskType, priority string) {
	s.measures = append(s.measures, taskType+" "+priority)
}

func (s *store) Ended(string, string, time.Duration) {}

func TestAC_051_02_ASubmittedTaskIsCountedOnce(t *testing.T) {
	f := newFixture(t)
	c := command("key", "hash")
	f.submit(t, c)
	f.submit(t, c) // the same key answers with the first task
	require.Len(t, f.store.measures, 1)
	assert.True(t, strings.HasPrefix(f.store.measures[0], c.Type+" "), f.store.measures[0])
}
