package asynqadapter

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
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
	RetryDelay   time.Duration // default: the delay of Asynq, which grows with each retry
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
	switch s.processor.Run(ctx, domain.Delivery{TaskID: id, Type: task.Type(), Trace: trace}) {
	case domain.VerdictRetry:
		return errCounted
	case domain.VerdictWait:
		return errWait
	case domain.VerdictRequeue:
		return errRequeue
	default:
		return nil
	}
}

// delay says when a job is delivered again. A lost lease and any other error wait.
func (s *Server) delay(retried int, err error, task *asynq.Task) time.Duration {
	switch {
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
