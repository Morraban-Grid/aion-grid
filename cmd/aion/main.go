// Command aion is the single binary that runs every Aion-Grid role and its migrations.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Morraban-Grid/aion-grid/internal/audit"
	auditpg "github.com/Morraban-Grid/aion-grid/internal/audit/adapters/postgres"
	"github.com/Morraban-Grid/aion-grid/internal/execution"
	asynqadapter "github.com/Morraban-Grid/aion-grid/internal/execution/adapters/asynq"
	executionpg "github.com/Morraban-Grid/aion-grid/internal/execution/adapters/postgres"
	"github.com/Morraban-Grid/aion-grid/internal/identity"
	identityredis "github.com/Morraban-Grid/aion-grid/internal/identity/adapters/redis"
	"github.com/Morraban-Grid/aion-grid/internal/platform"
	"github.com/Morraban-Grid/aion-grid/internal/platform/adapters/postgres"
	"github.com/Morraban-Grid/aion-grid/internal/platform/adapters/redis"
	"github.com/Morraban-Grid/aion-grid/internal/scheduling"
	schedulingpg "github.com/Morraban-Grid/aion-grid/internal/scheduling/adapters/postgres"
	"github.com/Morraban-Grid/aion-grid/internal/shared/api"
	"github.com/Morraban-Grid/aion-grid/internal/shared/config"
	"github.com/Morraban-Grid/aion-grid/internal/shared/database"
	"github.com/Morraban-Grid/aion-grid/internal/shared/httpserver"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/shared/observability"
	"github.com/Morraban-Grid/aion-grid/internal/tasks"
	taskspg "github.com/Morraban-Grid/aion-grid/internal/tasks/adapters/postgres"
)

// defaultAddresses lists the roles with their default AION_HTTP_ADDR (ADR-0079).
var defaultAddresses = map[string]string{
	"api":       "127.0.0.1:8080",
	"scheduler": "127.0.0.1:8081",
	"worker":    "127.0.0.1:8082",
	"gateway":   "127.0.0.1:8083",
}

const usage = `usage: aion <role>
       aion migrate up|down|status
       aion admin create --email <email> [--if-missing]
       aion admin dashboard-client

roles:
  api         HTTP API
  scheduler   background coordinator
  worker      Go worker
  gateway     Worker Gateway
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	// After the first signal the default behaviour returns, so a second one ends the process.
	context.AfterFunc(ctx, stop)
	os.Exit(run(ctx, os.Args[1:], os.LookupEnv, os.Stdout, os.Stderr))
}

// run executes a command until it ends or ctx is done, and returns the exit code.
func run(ctx context.Context, args []string, lookup func(string) (string, bool), stdout, stderr io.Writer) int {
	var err error
	switch {
	case isMigration(args):
		err = migrate(ctx, args[1], lookup, stdout)
	case len(args) == 2 && args[0] == "admin" && args[1] == "dashboard-client":
		err = registerDashboard(ctx, lookup, stdout)
	case isAdminCreate(args):
		email, ifMissing, ok := adminOptions(args[2:])
		if !ok {
			_, _ = fmt.Fprint(stderr, usage)
			return 2
		}
		err = createAdmin(ctx, email, ifMissing, lookup, stdout)
	case len(args) == 1 && defaultAddresses[args[0]] != "":
		err = serve(ctx, args[0], lookup, stdout)
	default:
		_, _ = fmt.Fprint(stderr, usage)
		return 2
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "aion %s: %v\n", args[0], err)
		return 1
	}
	return 0
}

func serve(ctx context.Context, role string, lookup func(string) (string, bool), stdout io.Writer) error {
	settings, settingsErr := config.Load(lookup)
	server, serverErr := config.LoadServer(defaultAddresses[role], lookup)
	if err := errors.Join(settingsErr, serverErr); err != nil {
		return err
	}
	logger := observability.NewLogger(stdout, "aion", role, settings.LogLevel)

	pool, err := database.NewPostgres(ctx, server.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	broker, err := database.NewRedis(server.RedisURL)
	if err != nil {
		return err
	}
	defer func() { _ = broker.Close() }()

	events := platform.NewEvents(redis.NewEventPublisher(broker), kernel.SystemClock{}, logger)

	metrics := platform.NewMetrics()

	// Built before listening, so that a wrong default stops the start.
	var taskModule *tasks.Module
	var scheduleModule *scheduling.Module
	var identityModule *identity.Module
	var users *identity.Users
	var auth config.Auth
	if role == "api" {
		auth, err = config.LoadAuth(lookup)
		if err != nil {
			return err
		}
		identityModule, err = identity.New(
			identity.Settings{Issuer: auth.Issuer, JWKSURL: auth.JWKSURL, Audience: auth.Audience},
			identity.Dependencies{Clock: kernel.SystemClock{}, Logger: logger})
		if err != nil {
			return err
		}
		clock, ids := kernel.SystemClock{}, kernel.UUIDv7Generator{}
		users = newUsers(pool)
		repository := taskspg.NewRepository(pool)
		taskModule, err = tasks.New(tasks.Settings{
			DefaultTimeout:    settings.DefaultTimeout,
			DefaultMaxRetries: settings.DefaultMaxRetries,
			MaxPayload:        settings.MaxPayload,
			IdempotencyTTL:    settings.IdempotencyTTL,
		}, tasks.Dependencies{
			Metrics:    metrics,
			Tasks:      repository,
			Reader:     repository,
			DLQ:        repository,
			Canceller:  repository,
			Executions: execution.New(executionpg.NewRepository(pool)),
			Outbox:     repository,
			Transactor: repository,
			Audit:      audit.New(newEventAudit(auditpg.NewRepository(pool), events), clock, ids),
			Clock:      clock,
			IDs:        ids,
			Logger:     logger,
		})
		if err != nil {
			return err
		}
		submitter, err := newCronSubmitter(settings, repository, clock, ids, logger, pool, events, metrics)
		if err != nil {
			return err
		}
		scheduleModule = scheduling.New(scheduling.Settings{MaxPayload: settings.MaxPayload}, scheduling.Dependencies{
			Repository: schedulingpg.NewRepository(pool), Transactor: schedulingpg.NewRepository(pool), Tasks: submitter,
			Audit: audit.New(newEventAudit(auditpg.NewRepository(pool), events), clock, ids), Clock: clock, IDs: ids, Logger: logger,
		})
	}

	var relays []*execution.Relay
	if role == "scheduler" {
		clock := kernel.SystemClock{}
		repository := taskspg.NewRepository(pool)
		dispatcher, err := tasks.NewDispatcher(tasks.Settings{
			DefaultTimeout:    settings.DefaultTimeout,
			DefaultMaxRetries: settings.DefaultMaxRetries,
		}, tasks.DispatcherDependencies{
			Claims:     repository,
			Tasks:      repository,
			Broker:     asynqadapter.NewBroker(broker),
			Transactor: repository,
			Audit:      audit.New(newEventAudit(auditpg.NewRepository(pool), events), clock, kernel.UUIDv7Generator{}),
			Clock:      clock,
			Logger:     logger,
		})
		if err != nil {
			return err
		}
		loop := execution.RelaySettings{
			Poll: settings.OutboxPoll, Batch: settings.OutboxBatch, Grace: settings.ShutdownGrace, ErrorWait: time.Second,
		}
		releaser := tasks.NewReleaser(tasks.ReleaserDependencies{
			Due:        repository,
			Tasks:      repository,
			Transactor: repository,
			Audit:      audit.New(newEventAudit(auditpg.NewRepository(pool), events), clock, kernel.UUIDv7Generator{}),
			Clock:      clock,
			Logger:     logger,
		})
		submitter, err := newCronSubmitter(settings, repository, clock, kernel.UUIDv7Generator{}, logger, pool, events, metrics)
		if err != nil {
			return err
		}
		lock := schedulingpg.NewLock(pool)
		// The lock goes back before the pool closes.
		defer func() { _ = lock.Release(context.Background()) }()
		// Only the scheduler measures the whole system, so that it is counted once (ADR-0144).
		metrics.Gauges(logger, systemSources(repository, executionpg.NewRepository(pool),
			execution.NewQueueList(asynqadapter.NewControl(broker), execution.Weights(settings.QueueWeights))))
		ticker := scheduling.NewTicker(scheduling.TickerDependencies{
			Repository: schedulingpg.NewRepository(pool), Transactor: schedulingpg.NewRepository(pool), Tasks: submitter,
			Lock: lock, Clock: clock, Logger: logger,
		})
		// The outbox relay publishes new tasks; the releaser queues the delayed ones when their time comes.
		relays = []*execution.Relay{
			execution.NewRelay(dispatcher, loop, logger),
			execution.NewRelay(releaser, execution.RelaySettings{
				Name: "scheduled", Poll: loop.Poll, Batch: loop.Batch, Grace: loop.Grace, ErrorWait: loop.ErrorWait,
			}, logger),
			// The detector of the lost workers runs once per heartbeat interval (spec 029).
			execution.NewRelay(execution.NewLostDetector(execution.DetectorConfig{
				Registry: newEventRegistry(executionpg.NewRepository(pool), events), Interval: settings.HeartbeatInterval,
				Misses: settings.HeartbeatMisses, Retention: settings.WorkerRetention, Clock: clock, Logger: logger,
			}), execution.RelaySettings{
				Name: "workers", Poll: settings.HeartbeatInterval, Batch: loop.Batch, Grace: loop.Grace, ErrorWait: settings.HeartbeatInterval,
			}, logger),
			// The queues whose numbers changed are published for the dashboard (spec 034).
			execution.NewRelay(execution.NewQueueWatcher(asynqadapter.NewControl(broker), execution.Weights(settings.QueueWeights),
				queueNotifier{events: events}), execution.RelaySettings{
				Name: "queue events", Poll: settings.EventsQueuePoll, Batch: loop.Batch, Grace: loop.Grace, ErrorWait: settings.EventsQueuePoll,
			}, logger),
			// Only the leader scheduler fires the cron ticks (spec 031).
			execution.NewRelay(ticker, execution.RelaySettings{
				Name: "cron", Poll: settings.CronPoll, Batch: loop.Batch, Grace: loop.Grace, ErrorWait: time.Second,
			}, logger),
		}
	}

	var consumer interface{ Run(context.Context) error }
	switch role {
	case "worker":
		consumer, err = newWorker(settings, pool, broker, lookup, logger, events, metrics)
		if err != nil {
			return err
		}
	case "gateway":
		gateway, err := config.LoadGateway(lookup)
		if err != nil {
			return err
		}
		consumer, err = newGateway(settings, gateway, pool, broker, logger, events, metrics)
		if err != nil {
			return err
		}
	}

	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", server.HTTPAddr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", server.HTTPAddr, err)
	}
	var hub *platform.Hub
	module := platform.New(logger, postgres.NewChecker(pool), redis.NewChecker(broker))
	handler := measuredHealth(module.Handler(), metrics)
	if role == "api" {
		limit := platform.RateLimit(
			platform.RateLimitSettings{
				Rate: settings.RateLimitClient.RequestsPerSecond, Burst: settings.RateLimitClient.Burst,
				UserRate: settings.RateLimitUser.RequestsPerSecond, UserBurst: settings.RateLimitUser.Burst,
			},
			platform.RateLimitDependencies{Store: redis.NewTokenBucket(broker), Logger: logger, ClientOf: clientOf, UserOf: userOf})
		sessions := identity.NewSessions(identity.SessionsDependencies{
			Repository: newUserRepository(pool), Limiter: identityredis.NewLoginLimiter(broker), AdminURL: auth.HydraAdminURL, Audience: auth.Audience,
			Logger: logger,
		})
		queueModule := execution.NewHTTP(execution.QueueAPIConfig{
			Control: asynqadapter.NewControl(broker), Workers: executionpg.NewRepository(pool),
			Audit:   audit.New(auditpg.NewRepository(pool), kernel.SystemClock{}, kernel.UUIDv7Generator{}),
			Weights: execution.Weights(settings.QueueWeights),
		})
		hub = platform.NewHub(redis.NewEventSubscriber(broker), kernel.SystemClock{}, settings.SSEMaxClients, logger)
		streamer := platform.NewStreamer(hub, settings.SSEHeartbeat)
		handler = apiHandler(logger, auth.TrustedProxies, module.Handler(), metrics, apiServer{taskModule.HTTP(), scheduleModule.HTTP(), audit.NewHTTP(auditpg.NewRepository(pool)), queueModule, streamer, users.HTTP(), sessions.HTTP()},
			identityModule.Middleware(slices.Concat(tasks.Scopes(), scheduling.Scopes(), audit.Scopes(), execution.Scopes(), platform.Scopes(), identity.UserScopes(), identity.SessionScopes())), limit,
			taskModule.Middleware(), scheduleModule.Middleware(), users.Middleware(), sessions.Middleware())
	}
	logger.Info("listening", "addr", listener.Addr().String())

	// The relay and the worker run beside the health server. The roles with background work keep serving
	// the health endpoints while that work stops, and they answer not ready from the signal on (spec 030);
	// the others stop serving at the signal.
	serving, stopServing := context.WithCancel(ctx)
	defer stopServing()
	if hub != nil {
		go func() { _ = hub.Run(serving) }() // the streams end when the API stops
	}
	stopping := func() {
		if hub != nil {
			hub.Close() // a stream never ends by itself, and the stop waits for open requests
		}
		module.Stopping()
		logger.Info("stopping")
	}
	onHTTPStop, httpContext, stopHTTP := stopping, serving, func() {}
	if len(relays) > 0 || consumer != nil {
		var cancelHTTP context.CancelFunc
		httpContext, cancelHTTP = context.WithCancel(context.WithoutCancel(ctx))
		defer cancelHTTP()
		stopHTTP = cancelHTTP
		go func() {
			<-serving.Done()
			stopping()
		}()
		onHTTPStop = func() {}
	}
	background, stopBackground := context.WithCancel(serving)
	backgroundDone := make(chan error, 1)
	go func() {
		var err error
		switch {
		case len(relays) > 0:
			err = runRelays(background, relays)
		case consumer != nil:
			err = consumer.Run(background)
		}
		if err != nil {
			logger.Error("background work stopped", "reason", err.Error())
			stopServing() // a role that cannot do its work ends
		}
		backgroundDone <- err
		stopHTTP()
	}()
	err = httpserver.Serve(httpContext, listener, handler, settings.ShutdownGrace, onHTTPStop)
	stopServing()
	stopBackground()
	backgroundErr := <-backgroundDone // the work in progress finishes first
	if err := errors.Join(err, backgroundErr); err != nil {
		return err
	}
	logger.Info("stopped")
	return nil
}

// runRelays runs the loops of the scheduler side by side until ctx ends.
func runRelays(ctx context.Context, relays []*execution.Relay) error {
	errs := make([]error, len(relays))
	var wg sync.WaitGroup
	for i, relay := range relays {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = relay.Run(ctx)
		}()
	}
	wg.Wait()
	return errors.Join(errs...)
}

// clientOf tells which client made an authenticated request.
func clientOf(ctx context.Context) (string, bool) {
	principal, ok := identity.PrincipalFrom(ctx)
	return principal.ClientID, ok
}

// userOf tells which person made an authenticated request, if one did.
func userOf(ctx context.Context) (string, bool) {
	principal, ok := identity.PrincipalFrom(ctx)
	if !ok || identity.AuthorizeUser(principal) != nil {
		return "", false
	}
	return principal.Subject, true
}

// apiServer joins the operations of the modules into the generated server interface.
type apiServer struct {
	*tasks.HTTPHandler
	*scheduleHandler
	*auditHandler
	*queueHandler
	*platform.Streamer
	*usersHandler
	*sessionsHandler
}

// sessionsHandler is the handler of login, consent and logout.
type sessionsHandler = identity.SessionsHandler

// usersHandler is the handler of the dashboard users.
type usersHandler = identity.UsersHandler

// scheduleHandler has its own name, because both handlers are called HTTPHandler.
type scheduleHandler = scheduling.HTTPHandler

// auditHandler is the handler of GET /audit.
type auditHandler = audit.HTTPHandler

// queueHandler is the handler of the queues and the workers.
type queueHandler = execution.HTTPHandler

// apiHandler serves the REST contract, with the health endpoints of the platform module.
func apiHandler(logger *slog.Logger, proxies []string, health http.Handler, metrics *platform.Metrics,
	server api.StrictServerInterface,
	middlewares ...gin.HandlerFunc) http.Handler {
	router := api.NewRouter(logger, kernel.UUIDv7Generator{})
	// The address of a request limits the logins, so a header is believed only from a known proxy.
	// The networks were checked with the configuration.
	_ = router.SetTrustedProxies(proxies)
	router.RemoteIPHeaders = []string{"X-Forwarded-For"}
	router.Use(metrics.Middleware()) // before the routes, so that it measures all of them
	router.GET("/metrics", gin.WrapH(metrics.Handler()))
	router.GET("/healthz", gin.WrapH(health))
	router.GET("/readyz", gin.WrapH(health))
	api.Register(router, server, middlewares...)
	return router
}
