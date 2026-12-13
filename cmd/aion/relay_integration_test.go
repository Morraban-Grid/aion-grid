//go:build integration

package main

import (
	"context"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	asynqadapter "github.com/Morraban-Grid/aion-grid/internal/execution/adapters/asynq"
	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// relayRig is a migrated database and a Redis, with what is needed to look at both.
type relayRig struct {
	databaseURL string
	redisURL    string
	pool        *pgxpool.Pool
	redis       *goredis.Client
	inspector   *asynq.Inspector
}

func newRelayRig(t *testing.T) relayRig {
	t.Helper()
	databaseURL := emptyDatabase(t)
	runMigrate(t, databaseURL, "up")
	redisURL := emptyRedis(t)
	options, err := goredis.ParseURL(redisURL)
	require.NoError(t, err)
	client := goredis.NewClient(options)
	t.Cleanup(func() { _ = client.Close() })
	inspector := asynq.NewInspectorFromRedisClient(client)
	t.Cleanup(func() { _ = inspector.Close() })
	return relayRig{databaseURL: databaseURL, redisURL: redisURL, pool: openPool(t, databaseURL), redis: client, inspector: inspector}
}

// values are the settings of a role that works on the rig, with a fast poll.
func (r relayRig) values(overrides map[string]string) map[string]string {
	values := settings(map[string]string{
		"AION_DATABASE_URL": r.databaseURL, "AION_REDIS_URL": r.redisURL,
		"AION_OUTBOX_POLL": "50ms", "AION_SHUTDOWN_GRACE": "5s",
	})
	for name, value := range overrides {
		values[name] = value
	}
	return values
}

// startRole runs a role and returns its output and a function that stops it and gives its exit code.
func startRole(t *testing.T, role string, values map[string]string) (*syncBuffer, func() int) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	stdout, stderr := &syncBuffer{}, &syncBuffer{}
	code := make(chan int, 1)
	go func() { code <- run(ctx, []string{role}, lookup(values), stdout, stderr) }()
	var once sync.Once
	var exit int
	stop := func() int {
		once.Do(func() {
			cancel()
			select {
			case exit = <-code:
			case <-time.After(30 * time.Second):
				exit = -1
			}
		})
		return exit
	}
	t.Cleanup(func() { stop() })
	address(t, stdout)
	return stdout, stop
}

// seed stores a task and an outbox event, as the API would, and returns the task id.
func (r relayRig) seed(t *testing.T, mutate func(*relaySeed)) kernel.ID {
	t.Helper()
	task := relaySeed{
		Type: "chaos.run", Priority: "default", Status: "pending", Payload: `{"sleep_ms":1}`,
		Timeout: 300, MaxRetries: 5, Trace: "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01", Kind: "enqueue",
	}
	if mutate != nil {
		mutate(&task)
	}
	id := kernel.UUIDv7Generator{}.NewID()
	now := time.Now().UTC()
	_, err := r.pool.Exec(context.Background(), `insert into tasks (id, type, priority, status, payload, process_at,
		timeout_seconds, max_retries, attempt_count, client_id, trace_id, created_at, updated_at)
		values ($1, $2, $3, $4, $5::jsonb, $6, $7, $8, 0, 'client-a', $9, $10, $10)`,
		id, task.Type, task.Priority, task.Status, task.Payload, task.ProcessAt, task.Timeout, task.MaxRetries, task.Trace, now)
	require.NoError(t, err)
	if task.NoEvent {
		return id
	}
	_, err = r.pool.Exec(context.Background(),
		`insert into outbox_events (id, task_id, kind, created_at) values ($1, $2, $3, $4)`,
		kernel.UUIDv7Generator{}.NewID(), id, task.Kind, now)
	require.NoError(t, err)
	return id
}

type relaySeed struct {
	Type, Priority, Status, Payload, Trace, Kind string
	ProcessAt                                    *time.Time
	Timeout, MaxRetries                          int
	// NoEvent stores the task without an outbox event.
	NoEvent bool
}

func (r relayRig) status(t *testing.T, id kernel.ID) string {
	t.Helper()
	var status string
	require.NoError(t, r.pool.QueryRow(context.Background(), `select status from tasks where id = $1`, id).Scan(&status))
	return status
}

func (r relayRig) published(t *testing.T, id kernel.ID) bool {
	t.Helper()
	var done bool
	require.NoError(t, r.pool.QueryRow(context.Background(),
		`select published_at is not null from outbox_events where task_id = $1`, id).Scan(&done))
	return done
}

func (r relayRig) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, r.pool.QueryRow(context.Background(), query, args...).Scan(&n))
	return n
}

func (r relayRig) waitFor(t *testing.T, id kernel.ID, status string) {
	t.Helper()
	require.Eventually(t, func() bool { return r.status(t, id) == status }, 20*time.Second, 50*time.Millisecond,
		"task %s should be %s, it is %s", id, status, r.status(t, id))
}

// AC-018-01
func TestAC_018_01_PublishesASubmittedTask(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	status, body := submit(t, api, chaosTask, "key-1")
	require.Equal(t, 202, status, body)
	id := decode(t, body).ID
	taskID, err := uuid.Parse(id)
	require.NoError(t, err)
	require.Equal(t, "pending", rig.status(t, taskID), "nothing publishes until the scheduler runs")

	logs, _ := startRole(t, "scheduler", rig.values(nil))
	rig.waitFor(t, taskID, "queued")

	info, err := rig.inspector.GetTaskInfo("go.default", id)
	require.NoError(t, err, "the job is in the queue of its runtime and priority, with the id of the task")
	assert.Equal(t, asynq.TaskStatePending, info.State)
	assert.Equal(t, "chaos.run", info.Type)
	payload, trace, err := asynqadapter.Decode(info.Payload)
	require.NoError(t, err)
	assert.JSONEq(t, `{"sleep_ms":1}`, string(payload))
	assert.Equal(t, 6, info.MaxRetry, "one more than the task (ADR-0102)")
	assert.Equal(t, 5*time.Minute+30*time.Second, info.Timeout, "30 s more than the task (ADR-0102)")
	_ = trace // the API does not store a trace id yet; the relaySeed tasks of the next tests check it

	assert.True(t, rig.published(t, taskID))
	var entry string
	require.NoError(t, rig.pool.QueryRow(context.Background(), `select concat_ws(' ', entity, action, from_state, to_state, actor)
		from audit_log where entity_id = $1 and action = 'publish'`, id).Scan(&entry))
	assert.Equal(t, "task publish pending queued scheduler", entry)
	require.NotNil(t, logs.entry("task published"))
	assert.Equal(t, id, logs.entry("task published")["task_id"])
	assert.NotContains(t, logs.String(), "sleep_ms")
}

// AC-018-02
func TestAC_018_02_QueueOfEachPriority(t *testing.T) {
	rig := newRelayRig(t)
	ids := map[string]kernel.ID{}
	for _, priority := range []string{"critical", "high", "default", "low"} {
		ids[priority] = rig.seed(t, func(s *relaySeed) { s.Priority = priority })
	}
	startRole(t, "scheduler", rig.values(nil))
	for priority, id := range ids {
		rig.waitFor(t, id, "queued")
		info, err := rig.inspector.GetTaskInfo("go."+priority, id.String())
		require.NoError(t, err, priority)
		assert.Equal(t, "go."+priority, info.Queue)
		_, trace, err := asynqadapter.Decode(info.Payload)
		require.NoError(t, err)
		assert.Equal(t, "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01", trace)
	}
}

// AC-018-03
func TestAC_018_03_ScheduledTask(t *testing.T) {
	rig := newRelayRig(t)
	at := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	id := rig.seed(t, func(s *relaySeed) { s.ProcessAt = &at })
	startRole(t, "scheduler", rig.values(nil))
	rig.waitFor(t, id, "scheduled")

	info, err := rig.inspector.GetTaskInfo("go.default", id.String())
	require.NoError(t, err)
	assert.Equal(t, asynq.TaskStateScheduled, info.State)
	assert.WithinDuration(t, at, info.NextProcessAt, time.Second)
	assert.True(t, rig.published(t, id))
}

// AC-018-04
func TestAC_018_04_AlreadyInTheBroker(t *testing.T) {
	rig := newRelayRig(t)
	id := rig.seed(t, nil)
	queue, err := domain.NewQueue("go", "default")
	require.NoError(t, err)
	require.NoError(t, asynqadapter.NewBroker(rig.redis).Enqueue(context.Background(), domain.Job{
		TaskID: id.String(), Type: "chaos.run", Queue: queue, Payload: []byte(`{"sleep_ms":1}`), Timeout: time.Minute,
	}), "published by a relay that died before it could mark the event")
	require.False(t, rig.published(t, id))

	startRole(t, "scheduler", rig.values(nil))
	rig.waitFor(t, id, "queued")
	assert.True(t, rig.published(t, id))
	queueInfo, err := rig.inspector.GetQueueInfo("go.default")
	require.NoError(t, err)
	assert.Equal(t, 1, queueInfo.Pending, "still one job")
}

// AC-018-05
func TestAC_018_05_TwoRelays(t *testing.T) {
	rig := newRelayRig(t)
	const total = 200
	for range total {
		rig.seed(t, nil)
	}
	first, _ := startRole(t, "scheduler", rig.values(map[string]string{"AION_OUTBOX_BATCH": "20"}))
	second, _ := startRole(t, "scheduler", rig.values(map[string]string{"AION_OUTBOX_BATCH": "20"}))

	require.Eventually(t, func() bool {
		return rig.count(t, `select count(*) from tasks where status = 'queued'`) == total
	}, 60*time.Second, 100*time.Millisecond)
	assert.Equal(t, total, rig.count(t, `select count(*) from outbox_events where published_at is not null`))
	assert.Equal(t, total, rig.count(t, `select count(*) from audit_log where action = 'publish'`), "each task was published once")
	queueInfo, err := rig.inspector.GetQueueInfo("go.default")
	require.NoError(t, err)
	assert.Equal(t, total, queueInfo.Pending, "one job for each task")
	for _, logs := range []*syncBuffer{first, second} {
		assert.Nil(t, logs.entry("outbox round failed"), "%s", logs)
	}
}

// proxy forwards connections to a target and can be made to refuse them.
type proxy struct {
	listener net.Listener
	up       atomic.Bool
}

func newProxy(t *testing.T, target string) *proxy {
	t.Helper()
	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	p := &proxy{listener: listener}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			if !p.up.Load() {
				_ = client.Close()
				continue
			}
			upstream, err := net.Dial("tcp", target)
			if err != nil {
				_ = client.Close()
				continue
			}
			go func() { _, _ = io.Copy(upstream, client); _ = upstream.Close() }()
			go func() { _, _ = io.Copy(client, upstream); _ = client.Close() }()
		}
	}()
	return p
}

// AC-018-06
func TestAC_018_06_BrokerDown(t *testing.T) {
	rig := newRelayRig(t)
	options, err := goredis.ParseURL(rig.redisURL)
	require.NoError(t, err)
	front := newProxy(t, options.Addr)
	ids := []kernel.ID{rig.seed(t, nil), rig.seed(t, nil), rig.seed(t, nil)}

	logs, _ := startRole(t, "scheduler", rig.values(map[string]string{"AION_REDIS_URL": "redis://" + front.listener.Addr().String() + "/0"}))
	require.Eventually(t, func() bool { return logs.entry("outbox round failed") != nil }, 20*time.Second, 50*time.Millisecond, "%s", logs)
	for _, id := range ids {
		assert.Equal(t, "pending", rig.status(t, id))
		assert.False(t, rig.published(t, id))
	}
	assert.Equal(t, "WARN", logs.entry("outbox round failed")["level"])
	assert.NotContains(t, logs.String(), "sleep_ms")

	front.up.Store(true) // the broker is back
	for _, id := range ids {
		rig.waitFor(t, id, "queued")
		assert.True(t, rig.published(t, id))
	}
}

// AC-018-07
func TestAC_018_07_TaskNoLongerPending(t *testing.T) {
	rig := newRelayRig(t)
	id := rig.seed(t, func(s *relaySeed) { s.Status = "cancelled" })
	startRole(t, "scheduler", rig.values(nil))
	require.Eventually(t, func() bool { return rig.published(t, id) }, 20*time.Second, 50*time.Millisecond)

	assert.Equal(t, "cancelled", rig.status(t, id))
	_, err := rig.inspector.GetTaskInfo("go.default", id.String())
	assert.Error(t, err, "nothing was sent to the broker")
	assert.Equal(t, 0, rig.count(t, `select count(*) from audit_log where action = 'publish'`))
}

// AC-018-08
func TestAC_018_08_Settings(t *testing.T) {
	rig := newRelayRig(t)
	var ids []kernel.ID
	for range 10 {
		ids = append(ids, rig.seed(t, nil))
	}
	startRole(t, "scheduler", rig.values(map[string]string{"AION_OUTBOX_BATCH": "3", "AION_OUTBOX_POLL": "100ms"}))
	for _, id := range ids {
		rig.waitFor(t, id, "queued")
	}
}

// AC-018-09
func TestAC_018_09_StopsOnSigterm(t *testing.T) {
	rig := newRelayRig(t)
	logs, stop := startRole(t, "scheduler", rig.values(nil))
	started := time.Now()
	assert.Equal(t, 0, stop())
	assert.Less(t, time.Since(started), 10*time.Second)
	assert.NotNil(t, logs.entry("stopped"))
}

func TestAC_018_09_OnlySchedulerRelays(t *testing.T) {
	rig := newRelayRig(t)
	id := rig.seed(t, nil)
	for _, role := range []string{"api", "worker", "gateway"} {
		startRole(t, role, rig.values(nil))
	}
	time.Sleep(1500 * time.Millisecond)
	assert.Equal(t, "pending", rig.status(t, id))
	assert.False(t, rig.published(t, id))
}

// AC-018-10
func TestAC_018_10_DatabaseFailureLeavesNothingHalfSaved(t *testing.T) {
	rig := newRelayRig(t)
	id := rig.seed(t, nil)
	_, err := rig.pool.Exec(context.Background(), `alter table tasks add constraint refuse_queued check (status <> 'queued') not valid`)
	require.NoError(t, err)

	logs, _ := startRole(t, "scheduler", rig.values(nil))
	require.Eventually(t, func() bool { return logs.entry("outbox round failed") != nil }, 20*time.Second, 50*time.Millisecond, "%s", logs)
	assert.Equal(t, "pending", rig.status(t, id))
	assert.False(t, rig.published(t, id))
	assert.Equal(t, 0, rig.count(t, `select count(*) from audit_log where action = 'publish'`))

	_, err = rig.pool.Exec(context.Background(), `alter table tasks drop constraint refuse_queued`)
	require.NoError(t, err)
	rig.waitFor(t, id, "queued") // the job was sent before; the broker says so and that counts as published
	assert.True(t, rig.published(t, id))
	assert.Equal(t, 1, rig.count(t, `select count(*) from audit_log where action = 'publish'`))
}

// AC-018-11: a cancel event publishes nothing. Since spec 028 the relay handles it, and for a task that is
// not cancelled there is nothing to do, so the event is only marked as published.
func TestAC_018_11_OtherKinds(t *testing.T) {
	rig := newRelayRig(t)
	id := rig.seed(t, func(s *relaySeed) { s.Kind = "cancel" })
	startRole(t, "scheduler", rig.values(nil))
	require.Eventually(t, func() bool { return rig.published(t, id) }, 20*time.Second, 50*time.Millisecond)
	assert.Equal(t, "pending", rig.status(t, id))
	_, err := rig.inspector.GetTaskInfo("go.default", id.String())
	assert.Error(t, err)
}
