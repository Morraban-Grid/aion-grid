package app

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/platform/domain"
	"github.com/Morraban-Grid/aion-grid/internal/platform/ports"
)

// Readiness answers whether a role can do its work.
type Readiness struct {
	logger   *slog.Logger
	timeout  time.Duration
	checkers []ports.HealthChecker
	stopping atomic.Bool
}

// NewReadiness returns the use case. Each check gets at most timeout.
func NewReadiness(logger *slog.Logger, timeout time.Duration, checkers ...ports.HealthChecker) *Readiness {
	return &Readiness{logger: logger, timeout: timeout, checkers: checkers}
}

// Stopping makes every later report unavailable.
func (r *Readiness) Stopping() { r.stopping.Store(true) }

// Check runs all checks at the same time.
func (r *Readiness) Check(ctx context.Context) domain.Report {
	results := make([]bool, len(r.checkers))
	var wg sync.WaitGroup
	for i, checker := range r.checkers {
		wg.Go(func() { results[i] = r.check(ctx, checker) })
	}
	wg.Wait()

	reachable := make(map[string]bool, len(r.checkers))
	for i, checker := range r.checkers {
		reachable[checker.Name()] = results[i]
	}
	return domain.NewReport(reachable, r.stopping.Load())
}

// check does not wait for a checker that ignores its context.
func (r *Readiness) check(ctx context.Context, checker ports.HealthChecker) bool {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- checker.Check(ctx) }()

	var err error
	select {
	case err = <-result:
	case <-ctx.Done():
		err = ctx.Err()
	}
	if err != nil {
		r.logger.WarnContext(ctx, "readiness check failed", "check", checker.Name(), "error", err.Error())
	}
	return err == nil
}
