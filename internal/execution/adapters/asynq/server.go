package asynqadapter

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"time"

	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"

	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/execution/ports"
)

// What a delivered job answers to Asynq. Only errCounted counts as a failure (ADR-0102).
var (
	errCounted = errors.New("the attempt failed")
	errWait    = errors.New("the job waits")
	errRequeue = errors.New("the job goes back to its queue")
)

const defaultWaitDelay = 10 * time.Second

// ServerOptions configure the server of a worker. Zero delays and intervals take their defaults.
type ServerOptions struct {
	Queues      map[string]int // names and weights
	Concurrency int
	// DrainTimeout is how long a stop waits for the running handlers.
	DrainTimeout time.Duration
	// RetryBase and RetryCap give the backoff of the retries (FR-020). Without them the delay of
	// Asynq is used.
	RetryBase, RetryCap time.Duration
	// Jitter returns a number in [0, 1) for the full jitter; the default is random.
	Jitter func() float64
	// RetryDelay is a fixed wait between retries; when set it replaces the backoff.
	RetryDelay   time.Duration
	WaitDelay    time.Duration // default: 10 s
	TaskCheck    time.Duration
	DelayedCheck time.Duration
	Logger       *slog.Logger
}

// Server takes jobs from the queues and gives them to a processor.
type Server struct {
	redis     redis.UniversalClient
	processor ports.Processor
	options   ServerOptions
}

// NewServer returns a server on the Redis client of the process. It does not close it.
func NewServer(redis redis.UniversalClient, processor ports.Processor, options ServerOptions) *Server {
	if options.WaitDelay == 0 {
		options.WaitDelay = defaultWaitDelay
	}
	if options.Jitter == nil {
		options.Jitter = rand.Float64
	}
	return &Server{redis: redis, processor: processor, options: options}
}

// Run takes jobs until ctx ends. Then it takes no more, waits for the running ones and returns.
func (s *Server) Run(ctx context.Context) error {
	o := s.options
	server := asynq.NewServerFromRedisClient(s.redis, asynq.Config{
		Concurrency:              o.Concurrency,
		Queues:                   o.Queues,
		IsFailure:                func(err error) bool { return errors.Is(err, errCounted) },
		RetryDelayFunc:           s.delay,
		TaskCheckInterval:        o.TaskCheck,
		DelayedTaskCheckInterval: o.DelayedCheck,
		ShutdownTimeout:          time.Second, // the processor was drained before
		Logger:                   asynqLogger{o.Logger},
	})
	if err := server.Start(asynq.HandlerFunc(s.process)); err != nil {
		return fmt.Errorf("start the worker: %w", err)
	}
	<-ctx.Done()
	server.Stop()
	drain, cancel := context.WithTimeout(context.WithoutCancel(ctx), o.DrainTimeout)
	defer cancel()
	s.processor.Drain(drain)
	server.Shutdown()
	return nil
}

func (s *Server) process(ctx context.Context, task *asynq.Task) error {
	id, _ := asynq.GetTaskID(ctx)
	_, trace, err := Decode(task.Payload())
	if err != nil {
		s.options.Logger.ErrorContext(ctx, "job archived: it cannot be read", "task_id", id, "reason", err.Error())
		return errors.Join(err, asynq.SkipRetry)
	}
	cancelled, finished := cancellation(ctx)
	defer finished()
	switch s.processor.Run(ctx, domain.Delivery{TaskID: id, Type: task.Type(), Trace: trace, Cancelled: cancelled}) {
	case domain.VerdictRetry:
		return s.retry(ctx, id)
	case domain.VerdictWait:
		return errWait
	case domain.VerdictRequeue:
		return errRequeue
	default:
		return nil
	}
}

// cancellation returns a channel that is closed when the context of the job is cancelled: Asynq does it
// when a client asks to cancel the task (Inspector.CancelProcessing). A job that runs out of time is not a
// cancellation. The function it returns has to be called when the job ends.
func cancellation(ctx context.Context) (<-chan struct{}, func()) {
	cancelled, stop := make(chan struct{}), make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.Canceled) {
				close(cancelled)
			}
		case <-stop:
		}
	}()
	return cancelled, func() { close(stop) }
}

// retry says that the job failed and how long it waits for its next delivery. Asynq counts the
// retries it has already made, so the first retry is the one after the first failure.
func (s *Server) retry(ctx context.Context, id string) error {
	o := s.options
	retried, _ := asynq.GetRetryCount(ctx)
	if o.RetryDelay > 0 || o.RetryBase <= 0 || o.RetryCap <= 0 {
		return errCounted
	}
	wait := domain.Backoff(o.RetryBase, o.RetryCap, retried+1, o.Jitter())
	o.Logger.InfoContext(ctx, "retry scheduled", "task_id", id, "attempt", retried+1, "wait", wait)
	return &retryAfter{wait: wait}
}

// retryAfter is a counted failure that carries the wait before the next delivery.
type retryAfter struct{ wait time.Duration }

func (e *retryAfter) Error() string { return "the job failed and waits for its retry" }
func (e *retryAfter) Unwrap() error { return errCounted }

// delay says when a job is delivered again. A lost lease and any other error wait.
func (s *Server) delay(retried int, err error, task *asynq.Task) time.Duration {
	var after *retryAfter
	switch {
	case errors.As(err, &after):
		return after.wait
	case errors.Is(err, errRequeue):
		return 0
	case !errors.Is(err, errCounted):
		return s.options.WaitDelay
	case s.options.RetryDelay > 0:
		return s.options.RetryDelay
	default:
		return asynq.DefaultRetryDelayFunc(retried, err, task)
	}
}

// asynqLogger writes the log of Asynq to slog.
type asynqLogger struct{ logger *slog.Logger }

func (l asynqLogger) Debug(args ...any) { l.logger.Debug(fmt.Sprint(args...), "component", "asynq") }
func (l asynqLogger) Info(args ...any)  { l.logger.Info(fmt.Sprint(args...), "component", "asynq") }
func (l asynqLogger) Warn(args ...any)  { l.logger.Warn(fmt.Sprint(args...), "component", "asynq") }
func (l asynqLogger) Error(args ...any) { l.logger.Error(fmt.Sprint(args...), "component", "asynq") }

// Fatal is only used by Asynq for signal handling, which this server does not use.
func (l asynqLogger) Fatal(args ...any) { l.logger.Error(fmt.Sprint(args...), "component", "asynq") }
