package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/scheduling/domain"
	"github.com/Morraban-Grid/aion-grid/internal/scheduling/ports"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// TickerConfig is what a Ticker works with.
type TickerConfig struct {
	Repository ports.ScheduleRepository
	Transactor ports.Transactor
	Calendar   ports.Calendar
	Tasks      ports.TaskSubmitter
	Lock       ports.LeaderLock
	Clock      kernel.Clock
	Logger     *slog.Logger
}

// Ticker is what the leader scheduler does at each poll: it fires the ticks that have come (ADR-0116).
type Ticker struct {
	config TickerConfig
	leader bool
}

// NewTicker returns a ticker.
func NewTicker(config TickerConfig) *Ticker { return &Ticker{config: config} }

// DispatchBatch fires up to limit due schedules and returns how many it took. A scheduler that is not
// the leader takes none.
func (t *Ticker) DispatchBatch(ctx context.Context, limit int) (int, error) {
	held, err := t.config.Lock.Acquire(ctx)
	if err != nil {
		t.changeLeader(ctx, false)
		return 0, fmt.Errorf("cron leader: %w", err)
	}
	t.changeLeader(ctx, held)
	if !held {
		return 0, nil
	}
	taken := 0
	for taken < limit {
		more, err := t.fireOne(ctx)
		if err != nil {
			return taken, err
		}
		if !more {
			break
		}
		taken++
	}
	return taken, nil
}

func (t *Ticker) changeLeader(ctx context.Context, held bool) {
	if held == t.leader {
		return
	}
	t.leader = held
	state := "lost"
	if held {
		state = "acquired"
	}
	t.config.Logger.InfoContext(ctx, "cron leader", "state", state)
}

// fireOne takes the oldest due schedule and fires or skips its tick, all in one transaction. It reports
// whether there was one.
func (t *Ticker) fireOne(ctx context.Context) (bool, error) {
	found := false
	err := t.config.Transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		now := t.config.Clock.Now()
		due, err := t.config.Repository.ClaimDue(ctx, now, 1)
		if err != nil || len(due) == 0 {
			return err
		}
		found = true
		schedule := due[0]
		tick := *schedule.NextFireAt
		next, err := t.config.Calendar.Next(schedule.CronExpr, schedule.Timezone, now)
		if err != nil {
			// The stored expression cannot be read: pause the schedule instead of failing at every poll.
			t.config.Logger.ErrorContext(ctx, "schedule tick failed", "schedule_id", schedule.ID.String(), "reason", err.Error())
			schedule.Pause()
			return t.config.Repository.Update(ctx, schedule)
		}
		if !schedule.OnTime(now) {
			t.config.Logger.WarnContext(ctx, "schedule ticks skipped", "schedule_id", schedule.ID.String(), "tick", tick)
			schedule.Skipped(next)
			return t.config.Repository.Update(ctx, schedule)
		}
		taskID, err := t.config.Tasks.Submit(ctx, requestOf(schedule, tick.Unix()))
		if err != nil {
			if kernel.KindOf(err) == kernel.KindInvalidInput || kernel.KindOf(err) == kernel.KindNotFound {
				return t.failed(ctx, schedule, next, err)
			}
			return err
		}
		schedule.Fired(next)
		if err := t.config.Repository.Update(ctx, schedule); err != nil {
			return err
		}
		t.config.Logger.InfoContext(ctx, "schedule fired", "schedule_id", schedule.ID.String(), "task_id", taskID, "tick", tick)
		return nil
	})
	return found, err
}

// failed leaves a tick that cannot create its task and moves the schedule on.
func (t *Ticker) failed(ctx context.Context, schedule domain.Schedule, next time.Time, cause error) error {
	t.config.Logger.ErrorContext(ctx, "schedule tick failed", "schedule_id", schedule.ID.String(), "reason", cause.Error())
	schedule.Skipped(next)
	return t.config.Repository.Update(ctx, schedule)
}

func requestOf(schedule domain.Schedule, tick int64) ports.TaskRequest {
	body, _ := json.Marshal(struct {
		Type     string          `json:"type"`
		Payload  json.RawMessage `json:"payload"`
		Priority string          `json:"priority"`
	}{schedule.TaskType, schedule.Payload, schedule.Priority})
	sum := sha256.Sum256(body)
	return ports.TaskRequest{
		ClientID: "cron:" + schedule.Name, Type: schedule.TaskType, Payload: schedule.Payload, Priority: schedule.Priority,
		Key: fmt.Sprintf("cron:%s:%d", schedule.ID, tick), BodyHash: hex.EncodeToString(sum[:]),
	}
}
