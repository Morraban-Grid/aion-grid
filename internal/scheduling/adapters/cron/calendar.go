// Package cron reads cron expressions with the robfig/cron library.
package cron

import (
	"errors"
	"fmt"
	"strings"
	"time"

	robfig "github.com/robfig/cron/v3"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// parser reads five fields and the descriptors @hourly, @daily, @weekly and @monthly (ADR-0116).
var parser = robfig.NewParser(robfig.Minute | robfig.Hour | robfig.Dom | robfig.Month | robfig.Dow | robfig.Descriptor)

// Calendar tells the ticks of an expression.
type Calendar struct{}

// New returns a calendar.
func New() Calendar { return Calendar{} }

// Validate returns the problems of an expression and a time zone.
func (Calendar) Validate(expr, zone string) []kernel.FieldError {
	var fields []kernel.FieldError
	if _, err := location(zone); err != nil {
		fields = append(fields, kernel.FieldError{Field: "timezone", Message: "is not a known time zone"})
	}
	if _, err := parse(expr); err != nil {
		fields = append(fields, kernel.FieldError{Field: "cron_expr", Message: err.Error()})
	}
	return fields
}

// Next returns the first tick after the instant, in UTC.
func (Calendar) Next(expr, zone string, after time.Time) (time.Time, error) {
	loc, err := location(zone)
	if err != nil {
		return time.Time{}, err
	}
	schedule, err := parse(expr)
	if err != nil {
		return time.Time{}, err
	}
	next := schedule.Next(after.In(loc))
	if next.IsZero() {
		return time.Time{}, errors.New("the expression has no tick in the next years")
	}
	return next.UTC(), nil
}

func location(zone string) (*time.Location, error) {
	if zone == "" || zone == "Local" || strings.ContainsAny(zone, " ") {
		return nil, fmt.Errorf("time zone %q", zone)
	}
	return time.LoadLocation(zone)
}

func parse(expr string) (robfig.Schedule, error) {
	trimmed := strings.TrimSpace(expr)
	switch {
	case trimmed == "":
		return nil, errors.New("must not be empty")
	case strings.HasPrefix(trimmed, "CRON_TZ=") || strings.HasPrefix(trimmed, "TZ="):
		return nil, errors.New("must not set a time zone, use the timezone field")
	case strings.HasPrefix(trimmed, "@every"):
		return nil, errors.New("@every is not supported")
	}
	if strings.HasPrefix(trimmed, "@") {
		switch trimmed {
		case "@hourly", "@daily", "@weekly", "@monthly":
		default:
			return nil, errors.New("must be @hourly, @daily, @weekly or @monthly")
		}
	} else if len(strings.Fields(trimmed)) != 5 {
		return nil, errors.New("must have 5 fields: minute hour day-of-month month day-of-week")
	}
	schedule, err := parser.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("is not a valid cron expression: %s", strings.TrimPrefix(err.Error(), "failed to parse int from "))
	}
	return schedule, nil
}
