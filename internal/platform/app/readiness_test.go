package app_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/Morraban-Grid/aion-grid/internal/platform/app"
	"github.com/Morraban-Grid/aion-grid/internal/platform/domain"
	"github.com/Morraban-Grid/aion-grid/internal/platform/ports"
)

type checker struct {
	name  string
	check func(context.Context) error
}

func (c checker) Name() string                    { return c.name }
func (c checker) Check(ctx context.Context) error { return c.check(ctx) }

func ok(context.Context) error { return nil }

// AC-007-05
func TestReadiness(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	release := make(chan struct{})
	defer close(release)
	checkers := []ports.HealthChecker{
		checker{"fine", ok},
		checker{"broken", func(context.Context) error { return errors.New("dial tcp: refused") }},
		// Ignores its context: the use case must not wait for it.
		checker{"stuck", func(context.Context) error { <-release; return nil }},
	}
	readiness := app.NewReadiness(logger, 50*time.Millisecond, checkers...)

	started := time.Now()
	report := readiness.Check(context.Background())

	assert.Less(t, time.Since(started), time.Second)
	assert.Equal(t, domain.StatusUnavailable, report.Status)
	assert.Equal(t, domain.CheckOK, report.Checks["fine"])
	assert.Equal(t, domain.CheckUnreachable, report.Checks["broken"])
	assert.Equal(t, domain.CheckUnreachable, report.Checks["stuck"])
	assert.Contains(t, logs.String(), "dial tcp: refused", "the cause is logged")
}

// AC-007-05
func TestReadinessWhileStopping(t *testing.T) {
	readiness := app.NewReadiness(slog.New(slog.DiscardHandler), time.Second, checker{"fine", ok})
	assert.Equal(t, domain.StatusOK, readiness.Check(context.Background()).Status)
	readiness.Stopping()
	assert.Equal(t, domain.StatusUnavailable, readiness.Check(context.Background()).Status)
}
