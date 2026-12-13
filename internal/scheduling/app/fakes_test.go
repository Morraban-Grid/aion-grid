package app_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"
	"uuid"

	"github.com/Morraban-Grid/aion-grid/internal/audit"
	"github.com/Morraban-Grid/aion-grid/internal/scheduling/domain"
	"github.com/Morraban-Grid/aion-grid/internal/scheduling/ports"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

var start = time.Date(2026, 12, 13, 10, 0, 30, 0, time.UTC)

type clock struct{ now time.Time }

func (c *clock) Now() time.Time { return c.now }

type ids struct{}

func (ids) NewID() kernel.ID { return uuid.New() }

// memory is a schedule repository, a transactor and an auditor in memory. A transaction keeps a copy
// and restores it when the function fails.
type memory struct {
	schedules map[kernel.ID]domain.Schedule
	audits    []audit.Entry
	failWith  error
}

func newMemory() *memory { return &memory{schedules: map[kernel.ID]domain.Schedule{}} }

func (m *memory) WithinTransaction(ctx context.Context, fn func(context.Context) error) error {
	savedSchedules := make(map[kernel.ID]domain.Schedule, len(m.schedules))
	for k, v := range m.schedules {
		savedSchedules[k] = v
	}
	savedAudits := slices.Clone(m.audits)
	if err := fn(ctx); err != nil {
		m.schedules, m.audits = savedSchedules, savedAudits
		return err
	}
	return nil
}

func (m *memory) Record(_ context.Context, entry audit.Entry) error {
	m.audits = append(m.audits, entry)
	return nil
}

func (m *memory) actions() []string {
	var out []string
	for _, entry := range m.audits {
		out = append(out, entry.Action)
	}
	return out
}

func (m *memory) nameTaken(name string, except kernel.ID) bool {
	for id, s := range m.schedules {
		if s.Name == name && id != except {
			return true
		}
	}
	return false
}

func (m *memory) Insert(_ context.Context, s domain.Schedule) error {
	if m.failWith != nil {
		return m.failWith
	}
	if m.nameTaken(s.Name, s.ID) {
		return kernel.NewError(kernel.KindConflict, "taken")
	}
	m.schedules[s.ID] = s
	return nil
}

func (m *memory) Get(_ context.Context, id kernel.ID) (domain.Schedule, error) {
	s, ok := m.schedules[id]
	if !ok {
		return domain.Schedule{}, kernel.NewError(kernel.KindNotFound, "no")
	}
	return s, nil
}

func (m *memory) GetForUpdate(ctx context.Context, id kernel.ID) (domain.Schedule, error) {
	return m.Get(ctx, id)
}

func (m *memory) List(_ context.Context, after *ports.Position, limit int) ([]domain.Schedule, error) {
	var all []domain.Schedule
	for _, s := range m.schedules {
		all = append(all, s)
	}
	slices.SortFunc(all, func(a, b domain.Schedule) int {
		return strings.Compare(a.Name+a.ID.String(), b.Name+b.ID.String())
	})
	var out []domain.Schedule
	for _, s := range all {
		if after != nil && strings.Compare(s.Name+s.ID.String(), after.Name+after.ID.String()) <= 0 {
			continue
		}
		out = append(out, s)
	}
	return out[:min(limit, len(out))], nil
}

func (m *memory) Update(_ context.Context, s domain.Schedule) error {
	if m.nameTaken(s.Name, s.ID) {
		return kernel.NewError(kernel.KindConflict, "taken")
	}
	m.schedules[s.ID] = s
	return nil
}

func (m *memory) Delete(_ context.Context, id kernel.ID) (bool, error) {
	_, ok := m.schedules[id]
	delete(m.schedules, id)
	return ok, nil
}

func (m *memory) ClaimDue(_ context.Context, now time.Time, limit int) ([]domain.Schedule, error) {
	var due []domain.Schedule
	for _, s := range m.schedules {
		if s.Due(now) {
			due = append(due, s)
		}
	}
	slices.SortFunc(due, func(a, b domain.Schedule) int { return a.NextFireAt.Compare(*b.NextFireAt) })
	return due[:min(limit, len(due))], nil
}

// calendar ticks at the start of every minute, and knows the zones "UTC" and "Mars".
type calendar struct{}

func (calendar) Validate(expr, zone string) []kernel.FieldError {
	var fields []kernel.FieldError
	if expr != "* * * * *" {
		fields = append(fields, kernel.FieldError{Field: "cron_expr", Message: "bad"})
	}
	if zone != "UTC" {
		fields = append(fields, kernel.FieldError{Field: "timezone", Message: "bad"})
	}
	return fields
}

func (calendar) Next(expr, zone string, after time.Time) (time.Time, error) {
	if expr != "* * * * *" || zone != "UTC" {
		return time.Time{}, errors.New("cannot read the expression")
	}
	return after.Truncate(time.Minute).Add(time.Minute), nil
}

// tasks is a task submitter that knows the type "email.send".
type tasks struct {
	submitted []ports.TaskRequest
	failWith  error
}

func (tasks) Check(taskType string, payload []byte, priority string) error {
	var fields []kernel.FieldError
	if taskType != "email.send" {
		fields = append(fields, kernel.FieldError{Field: "type", Message: "is not a registered task type"})
	}
	if string(payload) == `{"bad":true}` {
		fields = append(fields, kernel.FieldError{Field: "payload.to", Message: "is required"})
	}
	if len(fields) > 0 {
		return kernel.InvalidInput("the task is not valid", fields...)
	}
	return nil
}

func (t *tasks) Submit(_ context.Context, request ports.TaskRequest) (string, error) {
	if err := t.Check(request.Type, request.Payload, request.Priority); err != nil {
		return "", err
	}
	if t.failWith != nil {
		return "", t.failWith
	}
	t.submitted = append(t.submitted, request)
	return uuid.New().String(), nil
}

type lock struct {
	held bool
	err  error
}

func (l *lock) Acquire(context.Context) (bool, error) { return l.held, l.err }
func (l *lock) Release(context.Context) error         { l.held = false; return nil }

type logs struct {
	mu    sync.Mutex
	lines strings.Builder
}

func (l *logs) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.lines.Write(p)
}

func (l *logs) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.lines.String()
}

func newLogger(w io.Writer) *slog.Logger { return slog.New(slog.NewJSONHandler(w, nil)) }
