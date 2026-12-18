package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
	"uuid"

	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/execution/ports"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// registryTimeout bounds each write of the registry made for a worker.
const registryTimeout = 5 * time.Second

// CommandKind says what the gateway tells a worker.
type CommandKind int

// The commands of the gateway.
const (
	CommandAssign CommandKind = iota + 1
	CommandCancel
	CommandShutdown
)

// Assignment is a job given to a worker.
type Assignment struct {
	TaskID         string
	Type           string
	Payload        []byte
	Attempt        int
	DeadlineUnixMs int64
	Trace          map[string]string
}

// Command is a message of the gateway to one worker.
type Command struct {
	Kind CommandKind
	Assignment
	// Reason says why a task is cancelled: "timeout" or "cancelled by the client".
	Reason string
	// GraceSeconds is the time that a worker has to finish before it is stopped.
	GraceSeconds int
}

// Session is the end of the stream of one worker. Send must not block for long and may be called by
// several goroutines.
type Session interface {
	Send(Command) error
	Close()
}

// ResultKind is the outcome that a worker reports.
type ResultKind int

// The outcomes that a worker reports.
const (
	ResultUnspecified ResultKind = iota
	ResultSuccess
	ResultRetryable
	ResultPermanent
	ResultCancelled
)

// WorkerResult is the end of a task that a worker reports.
type WorkerResult struct {
	TaskID string
	Kind   ResultKind
	JSON   []byte
	Refs   []string
	Error  string
}

// Registration is what a worker says about itself when it connects.
type Registration struct {
	WorkerID    string
	TaskTypes   []string
	Concurrency int
	Host        string
}

// GatewayConfig is what the gateway needs.
type GatewayConfig struct {
	Registry ports.WorkerRegistry
	Clock    kernel.Clock
	Logger   *slog.Logger
	// Interval and Misses tell when a silent worker is lost (AION_HEARTBEAT_INTERVAL, AION_HEARTBEAT_MISSES).
	Interval time.Duration
	Misses   int
	// Grace is the time that the workers get to finish when the gateway stops (AION_SHUTDOWN_GRACE).
	Grace time.Duration
	// ReserveWait is how long a job waits for a free slot before it is left for later (ADR-0128).
	ReserveWait time.Duration
	// CancelWait is how long a cancelled task waits for the result of its worker.
	CancelWait time.Duration
	// Queues are the names of the queues that the gateway serves, shown in the registry.
	Queues []string
}

// Gateway keeps the workers that are connected and gives them jobs (ADR-0128, ADR-0129).
type Gateway struct {
	config GatewayConfig
	log    *slog.Logger

	mu       sync.Mutex
	conns    map[kernel.ID]*Conn
	stopping bool
	changed  chan struct{} // closed and replaced when a slot or a worker appears
}

// NewGateway returns a gateway without workers.
func NewGateway(config GatewayConfig) *Gateway {
	return &Gateway{config: config, log: config.Logger, conns: map[kernel.ID]*Conn{}, changed: make(chan struct{})}
}

// HeartbeatInterval is the time that the workers are told to wait between heartbeats.
func (g *Gateway) HeartbeatInterval() time.Duration { return g.config.Interval }

// Conn is a connected worker.
type Conn struct {
	g       *Gateway
	id      kernel.ID
	session Session
	types   map[string]bool
	slots   int
	host    string

	// The fields below are guarded by g.mu.
	used     int
	draining bool
	gone     bool
	lastBeat time.Time
	calls    map[string]*Call
}

// WorkerID is the id that the worker registered with.
func (c *Conn) WorkerID() kernel.ID { return c.id }

func (g *Gateway) now() time.Time { return g.config.Clock.Now().UTC() }

// notify wakes the jobs that wait for a slot. The caller holds g.mu.
func (g *Gateway) notify() {
	close(g.changed)
	g.changed = make(chan struct{})
}

// write runs a change of the registry that a stream or a stop does not cancel, and logs its failure.
func (g *Gateway) write(ctx context.Context, what string, change func(context.Context) error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), registryTimeout)
	defer cancel()
	if err := change(ctx); err != nil {
		g.log.WarnContext(ctx, "gateway could not update the registry", "action", what, "reason", err.Error())
	}
}

func invalid(field, message string) error {
	return kernel.InvalidInput("the registration is not valid", kernel.FieldError{Field: field, Message: message})
}

// Register accepts a worker. An older session with the same id is replaced and its tasks are lost.
func (g *Gateway) Register(ctx context.Context, registration Registration, session Session) (*Conn, error) {
	id, err := uuid.Parse(registration.WorkerID)
	if err != nil {
		return nil, invalid("worker_id", "has to be a UUID")
	}
	types := map[string]bool{}
	for _, name := range registration.TaskTypes {
		if name == "" {
			return nil, invalid("task_types", "cannot have an empty type")
		}
		types[name] = true
	}
	if len(types) == 0 {
		return nil, invalid("task_types", "needs at least one type")
	}
	if registration.Concurrency < 1 {
		return nil, invalid("concurrency", "has to be at least 1")
	}

	now := g.now()
	conn := &Conn{
		g: g, id: id, session: session, types: types, slots: registration.Concurrency, host: registration.Host,
		lastBeat: now, calls: map[string]*Call{},
	}
	g.mu.Lock()
	old := g.conns[id]
	g.conns[id] = conn
	var lost []*Call
	if old != nil {
		old.gone = true
		lost = old.takeCalls()
	}
	g.notify()
	g.mu.Unlock()

	if old != nil {
		g.log.WarnContext(ctx, "gateway worker replaced: it connected again", "worker_id", id.String())
		fail(lost)
		old.session.Close()
	}
	g.write(ctx, "register", func(ctx context.Context) error {
		return g.config.Registry.Register(ctx, domain.Worker{
			ID: id, Runtime: "python", Host: registration.Host, Queues: g.config.Queues,
			Concurrency: registration.Concurrency, Status: domain.WorkerActive, LastHeartbeatAt: now, StartedAt: now,
		})
	})
	g.log.InfoContext(ctx, "gateway worker connected", "worker_id", id.String(),
		"task_types", registration.TaskTypes, "concurrency", registration.Concurrency)
	return conn, nil
}

// takeCalls empties the calls of the worker. The caller holds g.mu.
func (c *Conn) takeCalls() []*Call {
	calls := make([]*Call, 0, len(c.calls))
	for id, call := range c.calls {
		calls = append(calls, call)
		delete(c.calls, id)
	}
	return calls
}

func fail(calls []*Call) {
	for _, call := range calls {
		call.finish(outcome{err: domain.ErrWorkerLost})
	}
}

// retire removes a worker for good. The status is written when it is not empty. It does nothing when
// the worker is gone already.
func (g *Gateway) retire(ctx context.Context, c *Conn, status domain.WorkerStatus, reason string) {
	g.mu.Lock()
	if c.gone {
		g.mu.Unlock()
		return
	}
	c.gone = true
	if g.conns[c.id] == c {
		delete(g.conns, c.id)
	}
	calls, running := c.takeCalls(), c.used
	g.notify()
	g.mu.Unlock()

	fail(calls)
	c.session.Close()
	if status == domain.WorkerLost {
		g.log.WarnContext(ctx, "gateway worker lost", "worker_id", c.id.String(), "reason", reason, "tasks", len(calls))
	}
	g.write(ctx, "status", func(ctx context.Context) error {
		return g.config.Registry.SetStatus(ctx, c.id, status, g.now(), running)
	})
}

// Beat records a heartbeat. The registry row is registered again if it vanished.
func (c *Conn) Beat(ctx context.Context, running int) {
	g := c.g
	g.mu.Lock()
	if c.gone {
		g.mu.Unlock()
		return
	}
	c.lastBeat = g.now()
	status := domain.WorkerActive
	if c.draining {
		status = domain.WorkerDraining
	}
	g.mu.Unlock()

	g.write(ctx, "heartbeat", func(ctx context.Context) error {
		_, found, err := g.config.Registry.Beat(ctx, c.id, status, g.now(), running)
		if err != nil || found {
			return err
		}
		return g.config.Registry.Register(ctx, domain.Worker{
			ID: c.id, Runtime: "python", Host: c.host, Queues: g.config.Queues, Concurrency: c.slots,
			Status: status, LastHeartbeatAt: g.now(), RunningCount: running, StartedAt: g.now(),
		})
	})
}

// Drain says that the worker takes no more jobs. The ones that it has go on.
func (c *Conn) Drain(ctx context.Context) {
	g := c.g
	g.mu.Lock()
	if c.gone || c.draining {
		g.mu.Unlock()
		return
	}
	c.draining, c.lastBeat = true, g.now()
	running := c.used
	g.mu.Unlock()
	g.log.InfoContext(ctx, "gateway worker draining", "worker_id", c.id.String())
	g.write(ctx, "draining", func(ctx context.Context) error {
		return g.config.Registry.SetStatus(ctx, c.id, domain.WorkerDraining, g.now(), running)
	})
}

// Ended is called when the stream of the worker ends. A worker that was draining has stopped; any other
// one is lost.
func (c *Conn) Ended(ctx context.Context) {
	g := c.g
	g.mu.Lock()
	draining := c.draining
	g.mu.Unlock()
	if draining {
		g.retire(ctx, c, domain.WorkerStopped, "stopped")
		return
	}
	g.retire(ctx, c, domain.WorkerLost, "stream")
}

// Result gives the result of a task to the attempt that waits for it. A result for no task is ignored.
func (c *Conn) Result(result WorkerResult) {
	g := c.g
	g.mu.Lock()
	call, found := c.calls[result.TaskID]
	delete(c.calls, result.TaskID)
	g.mu.Unlock()
	if !found {
		g.log.Debug("gateway result ignored: nothing waits for it", "worker_id", c.id.String(), "task_id", result.TaskID)
		return
	}
	g.log.Info("gateway result received", "worker_id", c.id.String(), "task_id", result.TaskID, "outcome", result.Kind.String())
	call.finish(translate(result))
}

// String names an outcome for the logs.
func (k ResultKind) String() string {
	switch k {
	case ResultSuccess:
		return "success"
	case ResultRetryable:
		return "retryable_error"
	case ResultPermanent:
		return "permanent_error"
	case ResultCancelled:
		return "cancelled"
	default:
		return "unspecified"
	}
}

type outcome struct {
	result domain.Result
	err    error
}

// translate turns what a worker reports into what a handler returns. The runner and the tasks module
// decide the rest, including the stored cancel request (ADR-0112).
func translate(result WorkerResult) outcome {
	text := func(fallback string) error {
		if result.Error == "" {
			return errors.New(fallback)
		}
		return errors.New(result.Error)
	}
	switch result.Kind {
	case ResultSuccess:
		return outcome{result: domain.Result{JSON: result.JSON, Refs: result.Refs}}
	case ResultRetryable:
		return outcome{err: text("the worker reported an error")}
	case ResultPermanent:
		return outcome{err: domain.Permanent(text("the worker reported a permanent error"))}
	case ResultCancelled:
		return outcome{err: errors.New("the worker cancelled the task")}
	default:
		return outcome{err: errors.New("the worker sent an unknown outcome")}
	}
}

// Sweep loses the workers that did not send a heartbeat in interval × misses.
func (g *Gateway) Sweep(ctx context.Context) {
	before := domain.LostBefore(g.now(), g.config.Interval, g.config.Misses)
	var silent []*Conn
	g.mu.Lock()
	for _, c := range g.conns {
		if c.lastBeat.Before(before) {
			silent = append(silent, c)
		}
	}
	g.mu.Unlock()
	for _, c := range silent {
		g.retire(ctx, c, domain.WorkerLost, "silent")
	}
}

// Monitor looks for silent workers until ctx ends.
func (g *Gateway) Monitor(ctx context.Context) {
	period := max(g.config.Interval/2, 10*time.Millisecond)
	ticker := time.NewTicker(period)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			g.Sweep(ctx)
		}
	}
}

// Stopping says that the gateway stopped giving jobs.
func (g *Gateway) Stopping() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.stopping
}

// Shutdown stops giving jobs and tells every worker to finish in the grace time.
func (g *Gateway) Shutdown() {
	g.mu.Lock()
	g.stopping = true
	conns := make([]*Conn, 0, len(g.conns))
	for _, c := range g.conns {
		c.draining = true
		conns = append(conns, c)
	}
	g.notify()
	g.mu.Unlock()
	for _, c := range conns {
		_ = c.session.Send(Command{Kind: CommandShutdown, GraceSeconds: int(g.config.Grace / time.Second)})
	}
}

// CloseAll closes the sessions that are left and writes their workers as stopped.
func (g *Gateway) CloseAll(ctx context.Context) {
	g.mu.Lock()
	conns := make([]*Conn, 0, len(g.conns))
	for _, c := range g.conns {
		conns = append(conns, c)
	}
	g.mu.Unlock()
	for _, c := range conns {
		g.retire(ctx, c, domain.WorkerStopped, "stopped")
	}
}

// Reservation is a free slot of a worker that is held for one job.
type Reservation struct {
	g     *Gateway
	conn  *Conn
	trace string
	once  sync.Once
}

// WorkerID is the worker that holds the slot.
func (r *Reservation) WorkerID() kernel.ID { return r.conn.id }

// Release frees the slot. It can be called more than once.
func (r *Reservation) Release() {
	r.once.Do(func() {
		r.g.mu.Lock()
		r.conn.used--
		r.g.notify()
		r.g.mu.Unlock()
	})
}

// Reserve takes a slot of the worker that has the most free ones and declares the type. It waits up to
// ReserveWait for one.
func (g *Gateway) Reserve(ctx context.Context, taskType string) (*Reservation, error) {
	timer := time.NewTimer(g.config.ReserveWait)
	defer timer.Stop()
	for {
		g.mu.Lock()
		if reservation := g.take(taskType); reservation != nil {
			g.mu.Unlock()
			return reservation, nil
		}
		changed := g.changed
		g.mu.Unlock()
		select {
		case <-changed:
		case <-timer.C:
			return nil, domain.ErrNoWorker
		case <-ctx.Done():
			return nil, domain.ErrNoWorker
		}
	}
}

// take reserves a slot, or says nil. The caller holds g.mu.
func (g *Gateway) take(taskType string) *Reservation {
	if g.stopping {
		return nil
	}
	var candidates []domain.Slots
	for _, c := range g.conns {
		if c.types[taskType] && !c.draining && !c.gone {
			candidates = append(candidates, domain.Slots{ID: c.id, Free: c.slots - c.used})
		}
	}
	id, found := domain.ChooseWorker(candidates)
	if !found {
		return nil
	}
	chosen := g.conns[id]
	chosen.used++
	return &Reservation{g: g, conn: chosen}
}

// Call is a job that a worker runs.
type Call struct {
	conn   *Conn
	taskID string
	done   chan outcome
}

func (c *Call) finish(result outcome) {
	select {
	case c.done <- result:
	default:
	}
}

// Assign sends the job to the worker of the reservation.
func (r *Reservation) Assign(assignment Assignment) (*Call, error) {
	g, c := r.g, r.conn
	if assignment.Trace == nil && r.trace != "" {
		assignment.Trace = map[string]string{"traceparent": r.trace}
	}
	call := &Call{conn: c, taskID: assignment.TaskID, done: make(chan outcome, 1)}
	g.mu.Lock()
	if c.gone {
		g.mu.Unlock()
		return nil, domain.ErrWorkerLost
	}
	c.calls[assignment.TaskID] = call
	g.mu.Unlock()

	if err := c.session.Send(Command{Kind: CommandAssign, Assignment: assignment}); err != nil {
		g.retire(context.Background(), c, domain.WorkerLost, "write")
		return nil, fmt.Errorf("the job could not be sent: %w", domain.ErrWorkerLost)
	}
	g.log.Info("gateway assignment sent", "worker_id", c.id.String(), "task_id", assignment.TaskID, "attempt", assignment.Attempt)
	return call, nil
}

// Wait returns what the worker answers. When ctx ends first (the task timed out or was cancelled) the worker
// is told to cancel and gets CancelWait to answer; a late result is ignored.
func (call *Call) Wait(ctx context.Context) (domain.Result, error) {
	g := call.conn.g
	defer func() {
		g.mu.Lock()
		if call.conn.calls[call.taskID] == call {
			delete(call.conn.calls, call.taskID)
		}
		g.mu.Unlock()
	}()
	select {
	case answer := <-call.done:
		return answer.result, answer.err
	case <-ctx.Done():
	}
	reason := "cancelled by the client"
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		reason = "timeout"
	}
	_ = call.conn.session.Send(Command{Kind: CommandCancel, Assignment: Assignment{TaskID: call.taskID}, Reason: reason})
	timer := time.NewTimer(g.config.CancelWait)
	defer timer.Stop()
	select {
	case answer := <-call.done:
		if answer.err != nil {
			return domain.Result{}, answer.err
		}
		return answer.result, nil
	case <-timer.C:
		return domain.Result{}, ctx.Err()
	}
}

// Handlers returns the handlers of the types that the connected workers declare.
func (g *Gateway) Handlers() ports.HandlerSet { return remoteHandlers{g: g} }

type remoteHandlers struct{ g *Gateway }

func (h remoteHandlers) Handler(taskType string) (ports.Handler, bool) {
	h.g.mu.Lock()
	defer h.g.mu.Unlock()
	for _, c := range h.g.conns {
		if c.types[taskType] && !c.gone {
			return remoteHandler{}, true
		}
	}
	return nil, false
}

type reservationKey struct{}

// remoteHandler gives the job of the reservation in its context to a Python worker and waits for it.
type remoteHandler struct{}

func (remoteHandler) Handle(ctx context.Context, input domain.Input) (domain.Result, error) {
	reservation, held := ctx.Value(reservationKey{}).(*Reservation)
	if !held {
		return domain.Result{}, errors.New("the job has no slot of a worker")
	}
	assignment := Assignment{
		TaskID: input.TaskID.String(), Type: input.Type, Payload: input.Payload, Attempt: input.Attempt,
	}
	if deadline, ok := ctx.Deadline(); ok {
		assignment.DeadlineUnixMs = deadline.UnixMilli()
	}
	call, err := reservation.Assign(assignment)
	if err != nil {
		return domain.Result{}, err
	}
	return call.Wait(ctx)
}

// GatewayProcessor runs the jobs of the python queues on the connected workers.
type GatewayProcessor struct {
	gateway *Gateway
	runner  *Runner
}

// NewGatewayProcessor returns the processor that the Asynq server of the gateway uses. The runner has to
// be built with gateway.Handlers().
func NewGatewayProcessor(gateway *Gateway, runner *Runner) *GatewayProcessor {
	return &GatewayProcessor{gateway: gateway, runner: runner}
}

// Run holds a slot of a worker, runs the job with it and frees it. Without a slot the job waits.
func (p *GatewayProcessor) Run(ctx context.Context, delivery domain.Delivery) domain.Verdict {
	g := p.gateway
	if g.Stopping() {
		return domain.VerdictRequeue
	}
	reservation, err := g.Reserve(ctx, delivery.Type)
	if err != nil {
		g.log.InfoContext(ctx, "gateway job waits: no worker has a free slot for it",
			"task_id", delivery.TaskID, "trace_id", delivery.Trace, "type", delivery.Type)
		return domain.VerdictWait
	}
	defer reservation.Release()
	reservation.trace = delivery.Trace
	delivery.WorkerID = reservation.WorkerID()
	return p.runner.Run(context.WithValue(ctx, reservationKey{}, reservation), delivery)
}

// Drain tells the workers to stop and waits for the jobs that they have. When ctx ends the jobs left are
// interrupted and go back to their queue.
func (p *GatewayProcessor) Drain(ctx context.Context) {
	p.gateway.Shutdown()
	p.runner.Drain(ctx)
}
