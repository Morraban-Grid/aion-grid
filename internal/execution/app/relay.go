package app

import (
	"context"
	"log/slog"
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/execution/ports"
)

// RelaySettings are the times and sizes of the outbox relay.
type RelaySettings struct {
	// Name tells the loop in the logs: "<name> round failed". It is "outbox" when empty.
	Name string
	// Poll is how long to wait when a round did not take a full batch (AION_OUTBOX_POLL).
	Poll time.Duration
	// Batch is how many events a round takes at most (AION_OUTBOX_BATCH).
	Batch int
	// Grace is how long a round that is in progress may take once the relay is asked to stop.
	Grace time.Duration
	// ErrorWait is how long to wait after a failed round.
	ErrorWait time.Duration
}

// Relay publishes the outbox again and again until it is stopped (FR-016, ADR-0100).
type Relay struct {
	dispatcher ports.Dispatcher
	settings   RelaySettings
	log        *slog.Logger
}

// NewRelay returns a relay.
func NewRelay(dispatcher ports.Dispatcher, settings RelaySettings, log *slog.Logger) *Relay {
	if settings.Name == "" {
		settings.Name = "outbox"
	}
	return &Relay{dispatcher: dispatcher, settings: settings, log: log}
}

// Run works until ctx ends. A round that is in progress when that happens is not cancelled: it is
// given the grace period to finish, and then Run returns.
func (r *Relay) Run(ctx context.Context) error {
	for ctx.Err() == nil {
		round, cancel := context.WithTimeout(context.WithoutCancel(ctx), r.settings.Grace)
		taken, err := r.dispatcher.DispatchBatch(round, r.settings.Batch)
		cancel()

		wait := r.settings.Poll
		switch {
		case err != nil:
			r.log.WarnContext(ctx, r.settings.Name+" round failed", "error", err.Error())
			wait = r.settings.ErrorWait
		case taken >= r.settings.Batch:
			continue // there is more: go on at once
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
		case <-timer.C:
		}
	}
	return nil
}
