package domain_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel/kerneltest"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/domain"
)

var start = time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)

func validParams() domain.NewTaskParams {
	return domain.NewTaskParams{
		Type:       "chaos.run",
		ClientID:   "client-a",
		Priority:   domain.PriorityDefault,
		Payload:    []byte(`{"sleep_ms":1}`),
		Timeout:    time.Minute,
		MaxRetries: 2,
	}
}

func newTask(t *testing.T, params domain.NewTaskParams) *domain.Task {
	t.Helper()
	task, err := domain.NewTask(params, kerneltest.NewIDs(uuid.NewV7()), kerneltest.NewClock(start))
	if err != nil {
		t.Fatalf("NewTask: %v", err)
	}
	return task
}

func fieldNames(t *testing.T, err error) []string {
	t.Helper()
	var target *kernel.Error
	if !errors.As(err, &target) || target.Kind != kernel.KindInvalidInput {
		t.Fatalf("error = %v, want invalid input", err)
	}
	var names []string
	for _, field := range target.Fields {
		names = append(names, field.Field)
	}
	return names
}

func TestAC_010_01_NewTask(t *testing.T) {
	id := uuid.NewV7()
	zone := time.FixedZone("local", -5*60*60)
	processAt := start.Add(time.Hour).In(zone)
	params := validParams()
	params.ProcessAt = &processAt
	params.IdempotencyKey = "key-1"
	params.TraceID = "trace-1"

	task, err := domain.NewTask(params, kerneltest.NewIDs(id), kerneltest.NewClock(start))
	if err != nil {
		t.Fatalf("NewTask: %v", err)
	}
	utc := start.Add(time.Hour)
	want := domain.Snapshot{
		ID:             id,
		Type:           "chaos.run",
		ClientID:       "client-a",
		Priority:       domain.PriorityDefault,
		Status:         domain.StatusPending,
		Payload:        []byte(`{"sleep_ms":1}`),
		ProcessAt:      &utc,
		Timeout:        time.Minute,
		MaxRetries:     2,
		IdempotencyKey: "key-1",
		TraceID:        "trace-1",
		CreatedAt:      start,
		UpdatedAt:      start,
	}
	if got := task.Snapshot(); !reflect.DeepEqual(got, want) {
		t.Errorf("snapshot = %+v\nwant %+v", got, want)
	}

	// The task does not share memory with its caller.
	params.Payload[0] = 'x'
	processAt = processAt.Add(time.Hour)
	snapshot := task.Snapshot()
	snapshot.Payload[1] = 'x'
	*snapshot.ProcessAt = start
	if got := task.Snapshot(); !reflect.DeepEqual(got, want) {
		t.Errorf("snapshot changed from outside: %+v", got)
	}
}

func TestAC_010_02_InvalidTask(t *testing.T) {
	tests := []struct {
		name   string
		change func(*domain.NewTaskParams)
		fields []string
	}{
		{"missing type", func(p *domain.NewTaskParams) { p.Type = " " }, []string{"type"}},
		{"missing client", func(p *domain.NewTaskParams) { p.ClientID = "" }, []string{"client_id"}},
		{"unknown priority", func(p *domain.NewTaskParams) { p.Priority = "urgent" }, []string{"priority"}},
		{"zero timeout", func(p *domain.NewTaskParams) { p.Timeout = 0 }, []string{"timeout_seconds"}},
		{"negative timeout", func(p *domain.NewTaskParams) { p.Timeout = -time.Second }, []string{"timeout_seconds"}},
		{"fraction of a second", func(p *domain.NewTaskParams) { p.Timeout = 1500 * time.Millisecond }, []string{"timeout_seconds"}},
		{"negative retries", func(p *domain.NewTaskParams) { p.MaxRetries = -1 }, []string{"max_retries"}},
		{"no payload", func(p *domain.NewTaskParams) { p.Payload = nil }, []string{"payload"}},
		{"broken payload", func(p *domain.NewTaskParams) { p.Payload = []byte(`{`) }, []string{"payload"}},
		{
			"everything",
			func(p *domain.NewTaskParams) { *p = domain.NewTaskParams{MaxRetries: -1} },
			[]string{"type", "client_id", "priority", "timeout_seconds", "max_retries", "payload"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			params := validParams()
			tt.change(&params)
			// No ID is available: a rejected task must not take one.
			task, err := domain.NewTask(params, kerneltest.NewIDs(), kerneltest.NewClock(start))
			if task != nil {
				t.Error("a task was returned")
			}
			if got := fieldNames(t, err); !slices.Equal(got, tt.fields) {
				t.Errorf("fields = %v, want %v", got, tt.fields)
			}
		})
	}
	for _, priority := range []domain.Priority{
		domain.PriorityCritical, domain.PriorityHigh, domain.PriorityDefault, domain.PriorityLow,
	} {
		params := validParams()
		params.Priority = priority
		newTask(t, params)
	}
}

// A stored task is loaded again and goes on from its state (spec 018).
func TestRestoreKeepsTheDataAndTheStateMachine(t *testing.T) {
	original := newTask(t, validParams())
	snapshot := original.Snapshot()

	restored := domain.Restore(snapshot)
	if !reflect.DeepEqual(snapshot, restored.Snapshot()) {
		t.Fatalf("restored data = %+v, want %+v", restored.Snapshot(), snapshot)
	}
	if restored.Status() != domain.StatusPending {
		t.Fatalf("status = %s", restored.Status())
	}

	transition, err := restored.Publish(snapshot.CreatedAt.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if transition.From != domain.StatusPending || transition.To != domain.StatusQueued {
		t.Fatalf("transition = %+v", transition)
	}
	if _, err := restored.Publish(snapshot.CreatedAt.Add(time.Second)); err == nil {
		t.Fatal("a restored task has to keep the rules of its state")
	}

	// Changing the snapshot that was given does not change the task.
	snapshot.Payload[0] = 'X'
	if restored.Snapshot().Payload[0] == 'X' {
		t.Fatal("Restore has to copy the data")
	}
}
