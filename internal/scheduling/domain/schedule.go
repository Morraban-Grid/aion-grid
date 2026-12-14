// Package domain holds the rules of a cron schedule.
package domain

import (
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

const (
	// MaxNameLength is the longest name of a schedule, in characters.
	MaxNameLength = 100
	// ReservedPrefix starts the names of the built-in schedules (ADR-0116).
	ReservedPrefix = "system."
	// LateTolerance is how late a tick may be and still fire. A later one is skipped (ADR-0116).
	LateTolerance = time.Minute
	// DefaultTimezone is the zone of a schedule that names none.
	DefaultTimezone = "UTC"
	// DefaultPriority is the priority of a schedule that names none.
	DefaultPriority = "default"
)

// Priorities are the priorities that a task may have.
var Priorities = []string{"critical", "high", "default", "low"}

// Schedule is a recurring task: when to create it and what it is.
type Schedule struct {
	ID          kernel.ID
	Name        string
	CronExpr    string
	Timezone    string
	TaskType    string
	Payload     []byte
	Priority    string
	Paused      bool
	LastFiredAt *time.Time
	NextFireAt  *time.Time
}

// CheckName returns the problems of a name.
func CheckName(name string) []kernel.FieldError {
	field := func(message string) []kernel.FieldError {
		return []kernel.FieldError{{Field: "name", Message: message}}
	}
	switch {
	case strings.TrimSpace(name) == "":
		return field("must not be empty")
	case strings.ContainsFunc(name, unicode.IsControl):
		return field("must not have control characters")
	case utf8.RuneCountInString(name) > MaxNameLength:
		return field("must have at most 100 characters")
	case strings.HasPrefix(name, ReservedPrefix):
		return field("must not start with \"system.\", which is reserved")
	}
	return nil
}

// CheckPriority returns the problems of a priority.
func CheckPriority(priority string) []kernel.FieldError {
	if slices.Contains(Priorities, priority) {
		return nil
	}
	return []kernel.FieldError{{Field: "priority", Message: "must be critical, high, default or low"}}
}

// Pause stops the schedule from firing. It reports whether something changed.
func (s *Schedule) Pause() bool {
	if s.Paused {
		return false
	}
	s.Paused, s.NextFireAt = true, nil
	return true
}

// Resume lets the schedule fire at next, the first tick after now. It reports whether something changed.
func (s *Schedule) Resume(next time.Time) bool {
	if !s.Paused {
		return false
	}
	s.Paused, s.NextFireAt = false, &next
	return true
}

// Due reports whether the tick of the schedule has come.
func (s *Schedule) Due(now time.Time) bool {
	return !s.Paused && s.NextFireAt != nil && !s.NextFireAt.After(now)
}

// OnTime reports whether the tick is recent enough to fire.
func (s *Schedule) OnTime(now time.Time) bool {
	return s.NextFireAt != nil && now.Sub(*s.NextFireAt) <= LateTolerance
}

// Fired moves the schedule after the tick that it fired.
func (s *Schedule) Fired(next time.Time) {
	tick := *s.NextFireAt
	s.LastFiredAt, s.NextFireAt = &tick, &next
}

// Skipped moves the schedule to next without firing.
func (s *Schedule) Skipped(next time.Time) { s.NextFireAt = &next }

// IsSystem reports whether the name is one of a built-in schedule (ADR-0119).
func IsSystem(name string) bool { return strings.HasPrefix(name, ReservedPrefix) }
