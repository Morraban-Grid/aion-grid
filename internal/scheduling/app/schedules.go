// Package app holds the use cases of the scheduling module.
package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"reflect"
	"strings"

	"uuid"

	"github.com/Morraban-Grid/aion-grid/internal/audit"
	"github.com/Morraban-Grid/aion-grid/internal/scheduling/domain"
	"github.com/Morraban-Grid/aion-grid/internal/scheduling/ports"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// Pages of the list.
const (
	DefaultLimit = 50
	MaxLimit     = 200
)

// Auditor records audit entries in the transaction of the context.
type Auditor interface {
	Record(ctx context.Context, entry audit.Entry) error
}

// SchedulesConfig is what Schedules works with.
type SchedulesConfig struct {
	Repository ports.ScheduleRepository
	Transactor ports.Transactor
	Calendar   ports.Calendar
	Tasks      ports.TaskSubmitter
	Audit      Auditor
	Clock      kernel.Clock
	IDs        kernel.IDGenerator
	MaxPayload int64
	Logger     *slog.Logger
}

// Schedules are the operations of the API on the schedules.
type Schedules struct{ config SchedulesConfig }

// NewSchedules returns the operations.
func NewSchedules(config SchedulesConfig) *Schedules { return &Schedules{config: config} }

// CreateInput is a new schedule. Empty fields take their defaults.
type CreateInput struct {
	Name     string
	CronExpr string
	Timezone string
	TaskType string
	Payload  []byte
	Priority string
	Paused   bool
	Actor    string
}

// PatchInput is what changes of a schedule. A nil field stays.
type PatchInput struct {
	Name     *string
	CronExpr *string
	Timezone *string
	TaskType *string
	Payload  []byte
	Priority *string
	Actor    string
}

// Page is a page of schedules. NextCursor is empty on the last one.
type Page struct {
	Items      []domain.Schedule
	NextCursor string
}

// Create stores a schedule.
func (s *Schedules) Create(ctx context.Context, in CreateInput) (domain.Schedule, error) {
	schedule := s.build(in)
	if err := s.check(schedule); err != nil {
		return domain.Schedule{}, err
	}
	now := s.config.Clock.Now()
	if !schedule.Paused {
		next, err := s.config.Calendar.Next(schedule.CronExpr, schedule.Timezone, now)
		if err != nil {
			return domain.Schedule{}, err
		}
		schedule.NextFireAt = &next
	}
	err := s.config.Transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		if err := s.config.Repository.Insert(ctx, schedule); err != nil {
			return err
		}
		return s.record(ctx, schedule, "create", "", in.Actor)
	})
	if err != nil {
		return domain.Schedule{}, err
	}
	return schedule, nil
}

// Problems returns what is wrong with the values of a new schedule, without storing anything.
func (s *Schedules) Problems(in CreateInput) []kernel.FieldError {
	var invalid *kernel.Error
	if err := s.check(s.build(in)); errors.As(err, &invalid) {
		return invalid.Fields
	}
	return nil
}

// build gives a new schedule its ID and the defaults of what the client left out.
func (s *Schedules) build(in CreateInput) domain.Schedule {
	schedule := domain.Schedule{
		ID: s.config.IDs.NewID(), Name: in.Name, CronExpr: in.CronExpr, Timezone: in.Timezone,
		TaskType: in.TaskType, Payload: in.Payload, Priority: in.Priority, Paused: in.Paused,
	}
	if schedule.Timezone == "" {
		schedule.Timezone = domain.DefaultTimezone
	}
	if schedule.Priority == "" {
		schedule.Priority = domain.DefaultPriority
	}
	if schedule.Payload == nil {
		schedule.Payload = []byte("{}")
	}
	return schedule
}

// Get returns a schedule.
func (s *Schedules) Get(ctx context.Context, id kernel.ID) (domain.Schedule, error) {
	return s.config.Repository.Get(ctx, id)
}

// List returns a page of schedules by name. A limit of 0 is the default.
func (s *Schedules) List(ctx context.Context, limit int, cursor string) (Page, error) {
	if limit == 0 {
		limit = DefaultLimit
	}
	if limit < 1 || limit > MaxLimit {
		return Page{}, kernel.InvalidInput("Invalid page.", kernel.FieldError{Field: "limit", Message: "must be between 1 and 200"})
	}
	var after *ports.Position
	if cursor != "" {
		position, err := decodeCursor(cursor)
		if err != nil {
			return Page{}, err
		}
		after = &position
	}
	items, err := s.config.Repository.List(ctx, after, limit+1)
	if err != nil {
		return Page{}, err
	}
	page := Page{Items: items}
	if len(items) > limit {
		page.Items = items[:limit]
		last := page.Items[limit-1]
		page.NextCursor = encodeCursor(ports.Position{Name: last.Name, ID: last.ID})
	}
	return page, nil
}

// Patch changes some fields of a schedule.
func (s *Schedules) Patch(ctx context.Context, id kernel.ID, in PatchInput) (domain.Schedule, error) {
	var result domain.Schedule
	err := s.config.Transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		schedule, err := s.config.Repository.GetForUpdate(ctx, id)
		if err != nil {
			return err
		}
		system := domain.IsSystem(schedule.Name)
		if system {
			if err := protectedChange(schedule, in); err != nil {
				return err
			}
		}
		recalculate := false
		if in.Name != nil {
			schedule.Name = *in.Name
		}
		if in.CronExpr != nil {
			recalculate = recalculate || *in.CronExpr != schedule.CronExpr
			schedule.CronExpr = *in.CronExpr
		}
		if in.Timezone != nil {
			recalculate = recalculate || *in.Timezone != schedule.Timezone
			schedule.Timezone = *in.Timezone
		}
		if in.TaskType != nil {
			schedule.TaskType = *in.TaskType
		}
		if in.Payload != nil {
			schedule.Payload = in.Payload
		}
		if in.Priority != nil {
			schedule.Priority = *in.Priority
		}
		if err := s.checkName(schedule, !system); err != nil {
			return err
		}
		if recalculate && !schedule.Paused {
			next, err := s.config.Calendar.Next(schedule.CronExpr, schedule.Timezone, s.config.Clock.Now())
			if err != nil {
				return err
			}
			schedule.NextFireAt = &next
		}
		if err := s.config.Repository.Update(ctx, schedule); err != nil {
			return err
		}
		result = schedule
		return s.record(ctx, schedule, "update", stateOf(schedule), in.Actor)
	})
	return result, err
}

// Pause stops a schedule from firing.
func (s *Schedules) Pause(ctx context.Context, id kernel.ID, actor string) (domain.Schedule, error) {
	return s.toggle(ctx, id, actor, "pause", func(schedule *domain.Schedule) (bool, error) {
		return schedule.Pause(), nil
	})
}

// Resume lets a schedule fire again from its next tick after now.
func (s *Schedules) Resume(ctx context.Context, id kernel.ID, actor string) (domain.Schedule, error) {
	return s.toggle(ctx, id, actor, "resume", func(schedule *domain.Schedule) (bool, error) {
		if !schedule.Paused {
			return false, nil
		}
		next, err := s.config.Calendar.Next(schedule.CronExpr, schedule.Timezone, s.config.Clock.Now())
		if err != nil {
			return false, err
		}
		return schedule.Resume(next), nil
	})
}

func (s *Schedules) toggle(ctx context.Context, id kernel.ID, actor, action string, change func(*domain.Schedule) (bool, error)) (domain.Schedule, error) {
	var result domain.Schedule
	err := s.config.Transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		schedule, err := s.config.Repository.GetForUpdate(ctx, id)
		if err != nil {
			return err
		}
		from := stateOf(schedule)
		changed, err := change(&schedule)
		if err != nil {
			return err
		}
		result = schedule
		if !changed {
			return nil
		}
		if err := s.config.Repository.Update(ctx, schedule); err != nil {
			return err
		}
		return s.record(ctx, schedule, action, from, actor)
	})
	return result, err
}

// Delete removes a schedule. The tasks that it created stay.
func (s *Schedules) Delete(ctx context.Context, id kernel.ID, actor string) error {
	return s.config.Transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		schedule, err := s.config.Repository.GetForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if domain.IsSystem(schedule.Name) {
			return kernel.NewError(kernel.KindConflict, "A system schedule cannot be deleted.")
		}
		if _, err := s.config.Repository.Delete(ctx, id); err != nil {
			return err
		}
		return s.config.Audit.Record(ctx, audit.Entry{
			Entity: "schedule", EntityID: id.String(), Action: "delete", FromState: stateOf(schedule),
			Actor: actor, At: s.config.Clock.Now(),
		})
	})
}

// check returns an invalid input error naming every wrong field of a schedule.
func (s *Schedules) check(schedule domain.Schedule) error { return s.checkName(schedule, true) }

// checkName is check; the name of a schedule that is already stored as a system one is not checked again.
func (s *Schedules) checkName(schedule domain.Schedule, name bool) error {
	var fields []kernel.FieldError
	if name {
		fields = domain.CheckName(schedule.Name)
	}
	fields = append(fields, domain.CheckPriority(schedule.Priority)...)
	fields = append(fields, s.config.Calendar.Validate(schedule.CronExpr, schedule.Timezone)...)
	if int64(len(schedule.Payload)) > s.config.MaxPayload {
		fields = append(fields, kernel.FieldError{Field: "payload", Message: "is larger than the maximum size"})
	}
	if err := s.config.Tasks.Check(schedule.TaskType, schedule.Payload, schedule.Priority); err != nil {
		if invalid, ok := err.(*kernel.Error); ok && kernel.KindOf(err) == kernel.KindInvalidInput {
			for _, field := range invalid.Fields {
				if field.Field == "type" {
					field.Field = "task_type"
				}
				if field.Field == "priority" && len(domain.CheckPriority(schedule.Priority)) > 0 {
					continue
				}
				fields = append(fields, field)
			}
		} else {
			return err
		}
	}
	if len(fields) > 0 {
		return kernel.InvalidInput("the schedule is not valid", fields...)
	}
	return nil
}

func (s *Schedules) record(ctx context.Context, schedule domain.Schedule, action, from, actor string) error {
	return s.config.Audit.Record(ctx, audit.Entry{
		Entity: "schedule", EntityID: schedule.ID.String(), Action: action, FromState: from,
		ToState: stateOf(schedule), Actor: actor, At: s.config.Clock.Now(),
	})
}

func stateOf(schedule domain.Schedule) string {
	if schedule.Paused {
		return "paused"
	}
	return "active"
}

func encodeCursor(p ports.Position) string {
	return base64.RawURLEncoding.EncodeToString([]byte(p.ID.String() + "|" + p.Name))
}

func decodeCursor(cursor string) (ports.Position, error) {
	invalid := kernel.InvalidInput("Invalid page.", kernel.FieldError{Field: "cursor", Message: "not a cursor of this list"})
	data, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return ports.Position{}, invalid
	}
	rawID, name, found := strings.Cut(string(data), "|")
	if !found {
		return ports.Position{}, invalid
	}
	id, err := uuid.Parse(rawID)
	if err != nil {
		return ports.Position{}, invalid
	}
	return ports.Position{Name: name, ID: id}, nil
}

// protectedChange refuses a change of what a system schedule is (ADR-0119). A value equal to the stored one is
// not a change.
func protectedChange(schedule domain.Schedule, in PatchInput) error {
	changed := func(new *string, old string) bool { return new != nil && *new != old }
	if changed(in.Name, schedule.Name) || changed(in.TaskType, schedule.TaskType) || changed(in.Priority, schedule.Priority) ||
		(in.Payload != nil && !sameJSON(in.Payload, schedule.Payload)) {
		return kernel.NewError(kernel.KindConflict, "A system schedule only lets its cron_expr and timezone change.")
	}
	return nil
}

func sameJSON(a, b []byte) bool {
	var left, right any
	return json.Unmarshal(a, &left) == nil && json.Unmarshal(b, &right) == nil && reflect.DeepEqual(left, right)
}
