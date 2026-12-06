package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// Runtime is the kind of worker that runs a task type.
type Runtime string

// The runtimes.
const (
	RuntimeGo     Runtime = "go"
	RuntimePython Runtime = "python"
)

// MaxClientRetries is the largest max_retries of any task (ADR-0087).
const MaxClientRetries = 100

// TaskType is the declaration of one kind of task (FR-010). It is defined in code.
type TaskType struct {
	Name              string
	Runtime           Runtime
	Schema            []byte // JSON Schema of the payload
	DefaultPriority   Priority
	DefaultTimeout    time.Duration
	MaxTimeout        time.Duration
	DefaultMaxRetries int
}

// Check rejects a declaration with inconsistent values. The schema is checked when it is compiled.
func (t TaskType) Check() error {
	var errs []error
	if strings.TrimSpace(t.Name) == "" {
		errs = append(errs, errors.New("a task type needs a name"))
	}
	if t.Runtime != RuntimeGo && t.Runtime != RuntimePython {
		errs = append(errs, errors.New("unknown runtime"))
	}
	if !t.DefaultPriority.valid() {
		errs = append(errs, errors.New("unknown default priority"))
	}
	if !wholeSeconds(t.DefaultTimeout) || !wholeSeconds(t.MaxTimeout) || t.DefaultTimeout > t.MaxTimeout {
		errs = append(errs, errors.New("timeouts must be whole seconds, the default not above the maximum"))
	}
	if t.DefaultMaxRetries < 0 || t.DefaultMaxRetries > MaxClientRetries {
		errs = append(errs, errors.New("default max retries out of range"))
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("task type %q: %w", t.Name, err)
	}
	return nil
}

// Options are the values a client may choose for a task. A nil value takes the one of the type.
type Options struct {
	Priority   *Priority
	Timeout    *time.Duration
	MaxRetries *int
}

// Resolved are the values a new task gets.
type Resolved struct {
	Priority   Priority
	Timeout    time.Duration
	MaxRetries int
}

// Resolve completes the options with the values of the type, or returns an invalid input error
// naming every option the type does not allow.
func (t TaskType) Resolve(options Options) (Resolved, error) {
	resolved := Resolved{Priority: t.DefaultPriority, Timeout: t.DefaultTimeout, MaxRetries: t.DefaultMaxRetries}
	var fields []kernel.FieldError
	wrong := func(field, message string) {
		fields = append(fields, kernel.FieldError{Field: field, Message: message})
	}
	if p := options.Priority; p != nil {
		resolved.Priority = *p
		if !p.valid() {
			wrong("priority", "must be critical, high, default or low")
		}
	}
	if d := options.Timeout; d != nil {
		resolved.Timeout = *d
		if !wholeSeconds(*d) || *d > t.MaxTimeout {
			wrong("timeout_seconds", fmt.Sprintf("must be from 1 to %d", int64(t.MaxTimeout/time.Second)))
		}
	}
	if n := options.MaxRetries; n != nil {
		resolved.MaxRetries = *n
		if *n < 0 || *n > MaxClientRetries {
			wrong("max_retries", fmt.Sprintf("must be from 0 to %d", MaxClientRetries))
		}
	}
	if len(fields) > 0 {
		return Resolved{}, kernel.InvalidInput("the task is not valid", fields...)
	}
	return resolved, nil
}

// wholeSeconds reports whether d is a positive number of whole seconds.
func wholeSeconds(d time.Duration) bool { return d > 0 && d%time.Second == 0 }
