package asynqadapter

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"sync"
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
	jobs      *listening
}

// NewServer returns a server on the Redis client of the process. It does not close it.
func NewServer(redis redis.UniversalClient, processor ports.Processor, options ServerOptions) *Server {
	if options.WaitDelay == 0 {
		options.WaitDelay = defaultWaitDelay
	}
	if options.Jitter == nil {
		options.Jitter = rand.Float64
	}
	return &Server{redis: redis, processor: processor, options: options, jobs: &listening{jobs: map[string]chan struct{}{}}}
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
	listenCtx, stopListening := context.WithCancel(ctx)
	defer stopListening()
	s.listen(listenCtx)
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
	cancelled, forget := s.jobs.add(id)
	defer forget()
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

// listening keeps the jobs that run here, to close the channel of the one that a client cancelled.
type listening struct {
	mu   sync.Mutex
	jobs map[string]chan struct{}
}

// add registers a job and returns its channel and a function that forgets it.
func (l *listening) add(id string) (<-chan struct{}, func()) {
	channel := make(chan struct{})
	l.mu.Lock()
	l.jobs[id] = channel
	l.mu.Unlock()
	return channel, func() {
		l.mu.Lock()
		delete(l.jobs, id)
		l.mu.Unlock()
	}
}

// cancel closes the channel of a job that runs here; any other id is not for this worker.
func (l *listening) cancel(id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if channel, ok := l.jobs[id]; ok {
		close(channel)
		delete(l.jobs, id)
	}
}

// listen hears the cancellations until ctx ends.
func (s *Server) listen(ctx context.Context) {
	subscription := s.redis.Subscribe(ctx, cancelChannel)
	_, _ = subscription.Receive(ctx) // wait for the subscription, so that no cancellation is missed
	go func() {
		defer func() { _ = subscription.Close() }()
		messages := subscription.Channel()
		for {
			select {
			case <-ctx.Done():
				return
			case message, open := <-messages:
				if !open {
					return
				}
				s.jobs.cancel(message.Payload)
			}
		}
	}()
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
