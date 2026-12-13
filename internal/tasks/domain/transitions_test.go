package domain_test

import (
	"bytes"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/domain"
)

type operation struct {
	name  string
	apply func(*domain.Task, time.Time) (domain.Transition, error)
}

var (
	publish = operation{"publish", (*domain.Task).Publish}
	release = operation{"release", (*domain.Task).Release}
	begin   = operation{"start", (*domain.Task).Start}
	succeed = operation{"succeed", func(task *domain.Task, at time.Time) (domain.Transition, error) {
		return task.Succeed(nil, nil, at)
	}}
	retryable = operation{"fail retryable", func(task *domain.Task, at time.Time) (domain.Transition, error) {
		return task.FailRetryable("temporary", at)
	}}
	permanent = operation{"fail permanent", func(task *domain.Task, at time.Time) (domain.Transition, error) {
		return task.FailPermanent("broken", at)
	}}
	requeue  = operation{"requeue", (*domain.Task).Requeue}
	backoff  = operation{"backoff elapsed", (*domain.Task).BackoffElapsed}
	cancel   = operation{"cancel", (*domain.Task).Cancel}
	confirm  = operation{"confirm cancellation", (*domain.Task).ConfirmCancellation}
	request  = operation{"request cancellation", (*domain.Task).RequestCancellation}
	retryDLQ = operation{"retry from dlq", (*domain.Task).RetryFromDLQ}
	discard  = operation{"discard", (*domain.Task).Discard}

	operations = []operation{
		publish, release, begin, succeed, retryable, permanent,
		requeue, backoff, cancel, confirm, request, retryDLQ, discard,
	}
)

// apply runs operations one second apart, after the last change of the task.
func apply(t *testing.T, task *domain.Task, ops ...operation) {
	t.Helper()
	for _, op := range ops {
		if _, err := op.apply(task, task.Snapshot().UpdatedAt.Add(time.Second)); err != nil {
			t.Fatalf("%s from %s: %v", op.name, task.Status(), err)
		}
	}
}

// taskIn returns a task that reached status. It may retry unless status is dead.
func taskIn(t *testing.T, status domain.Status) *domain.Task {
	t.Helper()
	params := validParams()
	if status == domain.StatusDead {
		params.MaxRetries = 0
	}
	if status == domain.StatusScheduled {
		processAt := start.Add(time.Second)
		params.ProcessAt = &processAt
	}
	task := newTask(t, params)
	paths := map[domain.Status][]operation{
		domain.StatusPending:   {},
		domain.StatusQueued:    {publish},
		domain.StatusRunning:   {publish, begin},
		domain.StatusSucceeded: {publish, begin, succeed},
		domain.StatusRetrying:  {publish, begin, retryable},
		domain.StatusFailed:    {publish, begin, permanent},
		domain.StatusDead:      {publish, begin, retryable},
		domain.StatusCancelled: {cancel},
	}
	if status == domain.StatusScheduled {
		if _, err := task.Publish(start); err != nil {
			t.Fatalf("publish: %v", err)
		}
	} else {
		apply(t, task, paths[status]...)
	}
	if task.Status() != status {
		t.Fatalf("status = %s, want %s", task.Status(), status)
	}
	return task
}

func later(task *domain.Task) time.Time { return task.Snapshot().UpdatedAt.Add(time.Hour) }

func assertStatus(t *testing.T, task *domain.Task, status domain.Status) {
	t.Helper()
	if task.Status() != status {
		t.Errorf("status = %s, want %s", task.Status(), status)
	}
}

func assertFinished(t *testing.T, task *domain.Task, at *time.Time) {
	t.Helper()
	if got := task.Snapshot().FinishedAt; !reflect.DeepEqual(got, at) {
		t.Errorf("finished_at = %v, want %v", got, at)
	}
}

func TestAC_010_03_PublishAndRelease(t *testing.T) {
	for name, offset := range map[string]time.Duration{"past": -time.Hour, "now": 0} {
		params := validParams()
		processAt := start.Add(offset)
		params.ProcessAt = &processAt
		task := newTask(t, params)
		if _, err := task.Publish(start); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		assertStatus(t, task, domain.StatusQueued)
	}
	assertStatus(t, taskIn(t, domain.StatusQueued), domain.StatusQueued)

	task := taskIn(t, domain.StatusScheduled)
	due := *task.Snapshot().ProcessAt
	_, err := task.Release(due.Add(-time.Nanosecond))
	if kernel.KindOf(err) != kernel.KindConflict {
		t.Errorf("early release: error = %v, want conflict", err)
	}
	assertStatus(t, task, domain.StatusScheduled)
	if _, err := task.Release(due); err != nil {
		t.Fatalf("release when due: %v", err)
	}
	assertStatus(t, task, domain.StatusQueued)
}

func TestAC_010_04_Start(t *testing.T) {
	task := taskIn(t, domain.StatusQueued)
	apply(t, task, begin)
	assertStatus(t, task, domain.StatusRunning)
	if got := task.Snapshot().AttemptCount; got != 1 {
		t.Errorf("attempt_count = %d, want 1", got)
	}
}

func TestAC_010_05_Succeed(t *testing.T) {
	largest := []byte(`"` + strings.Repeat("a", 64*1024-2) + `"`)
	task := taskIn(t, domain.StatusRunning)
	refs := []string{"reports/1.pdf"}
	result := bytes.Clone(largest)
	at := later(task)
	if _, err := task.Succeed(result, refs, at); err != nil {
		t.Fatalf("Succeed: %v", err)
	}
	result[1], refs[0] = 'x', "changed"
	assertStatus(t, task, domain.StatusSucceeded)
	assertFinished(t, task, &at)
	snapshot := task.Snapshot()
	if !bytes.Equal(snapshot.Result, largest) || !slices.Equal(snapshot.ResultRefs, []string{"reports/1.pdf"}) {
		t.Errorf("result or references not kept: %v", snapshot.ResultRefs)
	}

	empty := taskIn(t, domain.StatusRunning)
	apply(t, empty, succeed)
	if s := empty.Snapshot(); s.Result != nil || s.ResultRefs != nil {
		t.Errorf("result = %q, refs = %v, want none", s.Result, s.ResultRefs)
	}

	tests := []struct {
		name   string
		result []byte
		refs   []string
		field  string
	}{
		{"not json", []byte(`{secret`), nil, "result"},
		{"empty result", []byte{}, nil, "result"},
		{"too large", []byte(`"` + strings.Repeat("a", 64*1024-1) + `"`), nil, "result"},
		{"empty reference", nil, []string{"a", " "}, "result_refs"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			task := taskIn(t, domain.StatusRunning)
			before := task.Snapshot()
			_, err := task.Succeed(tt.result, tt.refs, later(task))
			if got := fieldNames(t, err); !slices.Equal(got, []string{tt.field}) {
				t.Errorf("fields = %v, want %s", got, tt.field)
			}
			if strings.Contains(err.Error(), "secret") {
				t.Errorf("error repeats the result: %v", err)
			}
			if !reflect.DeepEqual(task.Snapshot(), before) {
				t.Error("the task changed")
			}
		})
	}
}

func TestAC_010_06_RetryableFailure(t *testing.T) {
	for _, maxRetries := range []int{0, 1, 3} {
		params := validParams()
		params.MaxRetries = maxRetries
		task := newTask(t, params)
		apply(t, task, publish, begin)
		attempts := 1
		for {
			apply(t, task, retryable)
			if task.Status() != domain.StatusRetrying {
				break
			}
			assertFinished(t, task, nil)
			apply(t, task, backoff)
			assertStatus(t, task, domain.StatusQueued)
			apply(t, task, begin)
			attempts++
		}
		assertStatus(t, task, domain.StatusDead)
		if attempts != maxRetries+1 {
			t.Errorf("max_retries %d: %d attempts, want %d", maxRetries, attempts, maxRetries+1)
		}
		snapshot := task.Snapshot()
		if snapshot.LastError != "temporary" {
			t.Errorf("last_error = %q", snapshot.LastError)
		}
		assertFinished(t, task, &snapshot.UpdatedAt)
	}
}

func TestAC_010_07_PermanentFailure(t *testing.T) {
	task := taskIn(t, domain.StatusRunning)
	at := later(task)
	if _, err := task.FailPermanent("broken", at); err != nil {
		t.Fatalf("FailPermanent: %v", err)
	}
	assertStatus(t, task, domain.StatusFailed)
	assertFinished(t, task, &at)
	if got := task.Snapshot().LastError; got != "broken" {
		t.Errorf("last_error = %q", got)
	}
}

func TestAC_010_08_Requeue(t *testing.T) {
	params := validParams()
	params.MaxRetries = 0
	task := newTask(t, params)
	apply(t, task, publish, begin, requeue)
	assertStatus(t, task, domain.StatusQueued)
	assertFinished(t, task, nil)
	if got := task.Snapshot().AttemptCount; got != 0 {
		t.Errorf("attempt_count = %d, want 0", got)
	}
	apply(t, task, begin)
	if got := task.Snapshot().AttemptCount; got != 1 {
		t.Errorf("attempt_count = %d, want 1", got)
	}
}

func TestAC_010_09_Cancel(t *testing.T) {
	for _, status := range []domain.Status{
		domain.StatusPending, domain.StatusScheduled, domain.StatusQueued, domain.StatusRetrying,
	} {
		task := taskIn(t, status)
		at := later(task)
		if _, err := task.Cancel(at); err != nil {
			t.Fatalf("cancel from %s: %v", status, err)
		}
		assertStatus(t, task, domain.StatusCancelled)
		assertFinished(t, task, &at)
	}

	task := taskIn(t, domain.StatusRunning)
	if _, err := task.Cancel(later(task)); kernel.KindOf(err) != kernel.KindConflict {
		t.Errorf("cancel while running: error = %v, want conflict", err)
	}
	assertStatus(t, task, domain.StatusRunning)
	at := later(task)
	if _, err := task.ConfirmCancellation(at); err != nil {
		t.Fatalf("ConfirmCancellation: %v", err)
	}
	assertStatus(t, task, domain.StatusCancelled)
	assertFinished(t, task, &at)
}

func TestAC_010_10_RetryFromDLQ(t *testing.T) {
	for _, status := range []domain.Status{domain.StatusFailed, domain.StatusDead} {
		task := taskIn(t, status)
		lastError := task.Snapshot().LastError
		apply(t, task, retryDLQ)
		assertStatus(t, task, domain.StatusQueued)
		assertFinished(t, task, nil)
		snapshot := task.Snapshot()
		if snapshot.AttemptCount != 0 || snapshot.LastError != lastError {
			t.Errorf("attempt_count = %d, last_error = %q", snapshot.AttemptCount, snapshot.LastError)
		}
	}
}

func TestAC_010_11_Discard(t *testing.T) {
	for _, status := range []domain.Status{domain.StatusFailed, domain.StatusDead} {
		task := taskIn(t, status)
		at := later(task)
		if _, err := task.Discard(at); err != nil {
			t.Fatalf("discard from %s: %v", status, err)
		}
		assertStatus(t, task, domain.StatusCancelled)
		assertFinished(t, task, &at)
	}
}

func TestAC_010_12_EveryStateAndOperation(t *testing.T) {
	const (
		pending   = domain.StatusPending
		scheduled = domain.StatusScheduled
		queued    = domain.StatusQueued
		running   = domain.StatusRunning
		succeeded = domain.StatusSucceeded
		retrying  = domain.StatusRetrying
		failed    = domain.StatusFailed
		dead      = domain.StatusDead
		cancelled = domain.StatusCancelled
	)
	// Written from the diagram of section 6.2 and ADR-0084. Anything absent is a conflict.
	allowed := map[string]map[domain.Status]domain.Status{
		publish.name:   {pending: queued},
		release.name:   {scheduled: queued},
		begin.name:     {queued: running},
		succeed.name:   {running: succeeded},
		retryable.name: {running: retrying},
		permanent.name: {running: failed},
		requeue.name:   {running: queued},
		backoff.name:   {retrying: queued},
		cancel.name:    {pending: cancelled, scheduled: cancelled, queued: cancelled, retrying: cancelled},
		confirm.name:   {running: cancelled},
		request.name:   {running: running},
		retryDLQ.name:  {failed: queued, dead: queued},
		discard.name:   {failed: cancelled, dead: cancelled},
	}
	statuses := []domain.Status{
		pending, scheduled, queued, running, succeeded, retrying, failed, dead, cancelled,
	}
	for _, op := range operations {
		for _, status := range statuses {
			t.Run(op.name+" from "+string(status), func(t *testing.T) {
				task := taskIn(t, status)
				before := task.Snapshot()
				transition, err := op.apply(task, later(task))
				if want, ok := allowed[op.name][status]; ok {
					if err != nil {
						t.Fatalf("error = %v", err)
					}
					assertStatus(t, task, want)
					return
				}
				if kernel.KindOf(err) != kernel.KindConflict {
					t.Errorf("error = %v, want conflict", err)
				}
				if transition != (domain.Transition{}) {
					t.Errorf("transition = %+v, want none", transition)
				}
				if !reflect.DeepEqual(task.Snapshot(), before) {
					t.Error("the task changed")
				}
			})
		}
	}
}

func TestAC_010_13_TransitionReport(t *testing.T) {
	task := newTask(t, validParams())
	local := start.Add(time.Minute).In(time.FixedZone("local", -5*60*60))
	got, err := task.Publish(local)
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}
	want := domain.Transition{From: domain.StatusPending, To: domain.StatusQueued, At: start.Add(time.Minute)}
	if got != want {
		t.Errorf("transition = %+v, want %+v", got, want)
	}
	snapshot := task.Snapshot()
	if !snapshot.UpdatedAt.Equal(want.At) || snapshot.UpdatedAt.Location() != time.UTC {
		t.Errorf("updated_at = %v", snapshot.UpdatedAt)
	}
	if !snapshot.CreatedAt.Equal(start) {
		t.Errorf("created_at = %v", snapshot.CreatedAt)
	}
}

// AC-028-04
func TestAC_028_04_RequestCancellation(t *testing.T) {
	task := taskIn(t, domain.StatusRunning)
	before := task.Snapshot()
	at := later(task)
	transition, err := task.RequestCancellation(at)
	if err != nil {
		t.Fatalf("RequestCancellation: %v", err)
	}
	if want := (domain.Transition{From: domain.StatusRunning, To: domain.StatusRunning, At: at}); transition != want {
		t.Errorf("transition = %+v, want %+v", transition, want)
	}
	snapshot := task.Snapshot()
	if snapshot.CancelRequestedAt == nil || !snapshot.CancelRequestedAt.Equal(at) {
		t.Errorf("cancel_requested_at = %v, want %v", snapshot.CancelRequestedAt, at)
	}
	if !snapshot.UpdatedAt.Equal(at) || snapshot.Status != domain.StatusRunning || snapshot.FinishedAt != nil ||
		snapshot.AttemptCount != before.AttemptCount {
		t.Errorf("the task changed more than its request: %+v", snapshot)
	}
	// The copy is not shared with the task.
	*snapshot.CancelRequestedAt = at.Add(time.Hour)
	if got := task.Snapshot().CancelRequestedAt; !got.Equal(at) {
		t.Errorf("the snapshot shares its time with the task: %v", got)
	}

	apply(t, task, confirm)
	assertStatus(t, task, domain.StatusCancelled)
}
