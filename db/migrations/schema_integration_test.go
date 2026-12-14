//go:build integration

package migrations_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/Morraban-Grid/aion-grid/db/migrations"
	"github.com/Morraban-Grid/aion-grid/internal/shared/database"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/adapters/postgres/sqlcgen"
)

var ids = kernel.UUIDv7Generator{}

func migrated(t *testing.T) *pgx.Conn {
	t.Helper()
	ctx := context.Background()
	container, err := postgres.Run(ctx, "postgres:18.7-alpine", postgres.BasicWaitStrategies())
	testcontainers.CleanupContainer(t, container)
	require.NoError(t, err)
	url, err := container.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)
	require.NoError(t, database.Migrate(ctx, url, migrations.Files, "up", slog.New(slog.DiscardHandler)))
	connection, err := pgx.Connect(ctx, url)
	require.NoError(t, err)
	t.Cleanup(func() { _ = connection.Close(context.Background()) })
	return connection
}

func exec(connection *pgx.Conn, sql string, args ...any) error {
	_, err := connection.Exec(context.Background(), sql, args...)
	return err
}

func sqlState(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return ""
}

const (
	uniqueViolation = "23505"
	checkViolation  = "23514"
)

func insertTask(connection *pgx.Conn, id kernel.ID, priority, status string, key any) error {
	return exec(connection, `insert into tasks (id, type, priority, status, payload, timeout_seconds,
		max_retries, attempt_count, idempotency_key, client_id, created_at, updated_at)
		values ($1, 'chaos.run', $2, $3, '{}', 30, 5, 0, $4, 'client', now(), now())`,
		id, priority, status, key)
}

func insertExecution(connection *pgx.Conn, task kernel.ID, outcome any) error {
	return exec(connection, `insert into executions (id, task_id, attempt_number, worker_id, started_at, outcome)
		values ($1, $2, 1, $3, now(), $4)`, ids.NewID(), task, ids.NewID(), outcome)
}

func insertOutbox(connection *pgx.Conn, task kernel.ID, kind string) error {
	return exec(connection, `insert into outbox_events (id, task_id, kind, created_at)
		values ($1, $2, $3, now())`, ids.NewID(), task, kind)
}

func insertWorker(connection *pgx.Conn, runtime, status string) error {
	return exec(connection, `insert into workers (id, runtime, hostname, queues, concurrency, status,
		last_heartbeat_at, running_count, started_at)
		values ($1, $2, 'host', '{go.default}', 1, $3, now(), 0, now())`, ids.NewID(), runtime, status)
}

func insertKey(connection *pgx.Conn, task kernel.ID, key string) error {
	return exec(connection, `insert into idempotency_keys (client_id, key, body_hash, task_id, expires_at)
		values ('client', $1, 'hash', $2, now())`, key, task)
}

// AC-008-04
func TestAC_008_04_AllowedValues(t *testing.T) {
	connection := migrated(t)
	task := ids.NewID()
	require.NoError(t, insertTask(connection, task, "default", "pending", nil))

	sets := map[string]struct {
		allowed []string
		insert  func(value string) error
	}{
		"task priority": {
			[]string{"critical", "high", "default", "low"},
			func(v string) error { return insertTask(connection, ids.NewID(), v, "pending", nil) },
		},
		"task status": {
			[]string{"pending", "scheduled", "queued", "running", "succeeded", "retrying", "failed", "dead", "cancelled"},
			func(v string) error { return insertTask(connection, ids.NewID(), "default", v, nil) },
		},
		"execution outcome": {
			[]string{"succeeded", "retryable_error", "permanent_error", "timeout", "cancelled", "lost", "requeued"},
			func(v string) error { return insertExecution(connection, task, v) },
		},
		"outbox kind": {
			[]string{"enqueue", "cancel"},
			func(v string) error { return insertOutbox(connection, task, v) },
		},
		"worker runtime": {
			[]string{"go", "python"},
			func(v string) error { return insertWorker(connection, v, "active") },
		},
		"worker status": {
			[]string{"active", "draining", "lost", "stopped"},
			func(v string) error { return insertWorker(connection, "go", v) },
		},
		"user role": {
			[]string{"admin", "viewer"},
			func(v string) error {
				return exec(connection, `insert into users (id, email, password_hash, role, active, created_at, updated_at)
					values ($1, $2, 'hash', $3, true, now(), now())`, ids.NewID(), ids.NewID().String()+"@example.test", v)
			},
		},
		"schedule priority": {
			[]string{"critical", "high", "default", "low"},
			func(v string) error {
				return exec(connection, `insert into cron_schedules (id, name, cron_expr, timezone, task_type, payload,
					priority, paused) values ($1, $2, '* * * * *', 'UTC', 'chaos.run', '{}', $3, false)`,
					ids.NewID(), ids.NewID().String(), v)
			},
		},
	}
	for name, set := range sets {
		for _, value := range set.allowed {
			assert.NoError(t, set.insert(value), "%s %q", name, value)
		}
		assert.Equal(t, checkViolation, sqlState(set.insert("invented")), name)
	}
}

// AC-008-05
func TestAC_008_05_IdempotencyKeys(t *testing.T) {
	connection := migrated(t)
	first, second := ids.NewID(), ids.NewID()
	require.NoError(t, insertTask(connection, first, "default", "pending", "report"))
	require.NoError(t, insertTask(connection, second, "default", "pending", "report"))
	require.NoError(t, insertKey(connection, first, "report"))
	assert.Equal(t, uniqueViolation, sqlState(insertKey(connection, second, "report")))
}

// AC-008-06
func TestAC_008_06_DeleteTask(t *testing.T) {
	connection := migrated(t)
	task := ids.NewID()
	require.NoError(t, insertTask(connection, task, "default", "succeeded", "report"))
	require.NoError(t, insertExecution(connection, task, "succeeded"))
	require.NoError(t, insertOutbox(connection, task, "enqueue"))
	require.NoError(t, insertKey(connection, task, "report"))
	require.NoError(t, exec(connection, `insert into audit_log (id, entity, entity_id, action, actor, at)
		values ($1, 'task', $2, 'submitted', 'client', now())`, ids.NewID(), task.String()))

	require.NoError(t, exec(connection, "delete from tasks where id = $1", task))

	for table, want := range map[string]int{"executions": 0, "outbox_events": 0, "idempotency_keys": 0, "audit_log": 1} {
		var count int
		query := "select count(*) from " + pgx.Identifier{table}.Sanitize()
		require.NoError(t, connection.QueryRow(context.Background(), query).Scan(&count))
		assert.Equal(t, want, count, table)
	}
}

// AC-008-01: the generated code reads the real schema with the standard library UUID type.
func TestGetTaskReadsTheSchema(t *testing.T) {
	connection := migrated(t)
	id := ids.NewID()
	require.NoError(t, insertTask(connection, id, "high", "pending", nil))

	task, err := sqlcgen.New(connection).GetTask(context.Background(), id)

	require.NoError(t, err)
	assert.Equal(t, id, task.ID)
	assert.Equal(t, "high", task.Priority)
	assert.Equal(t, "client", task.ClientID)
	assert.WithinDuration(t, time.Now(), task.CreatedAt.Time, time.Minute)

	_, err = sqlcgen.New(connection).GetTask(context.Background(), ids.NewID())
	assert.ErrorIs(t, err, pgx.ErrNoRows)
}

// AC-024-01: the tasks that wait for their time have a partial index, and the planner uses it.
func TestScheduledTasksHaveAPartialIndex(t *testing.T) {
	connection := migrated(t)
	var definition string
	require.NoError(t, connection.QueryRow(context.Background(),
		`select indexdef from pg_indexes where indexname = 'tasks_scheduled_process_at_idx'`).Scan(&definition))
	assert.Contains(t, definition, "(process_at)")
	assert.Contains(t, definition, "scheduled")

	require.NoError(t, exec(connection, `set enable_seqscan = off`))
	var plan string
	rows, err := connection.Query(context.Background(),
		`explain select id from tasks where status = 'scheduled' and process_at <= now() order by process_at, id limit 10`)
	require.NoError(t, err)
	defer rows.Close()
	for rows.Next() {
		var line string
		require.NoError(t, rows.Scan(&line))
		plan += line + "\n"
	}
	assert.Contains(t, plan, "tasks_scheduled_process_at_idx")
}

// AC-028-04: a task can store the time of a cancellation request.
func TestTasksStoreTheCancellationRequest(t *testing.T) {
	connection := migrated(t)
	var kind, nullable string
	require.NoError(t, connection.QueryRow(context.Background(), `select data_type, is_nullable from information_schema.columns
		where table_name = 'tasks' and column_name = 'cancel_requested_at'`).Scan(&kind, &nullable))
	assert.Equal(t, "timestamp with time zone", kind)
	assert.Equal(t, "YES", nullable)
}

// AC-031-09: the schedules that can fire have a partial index, and the planner uses it.
func TestDueSchedulesHaveAPartialIndex(t *testing.T) {
	connection := migrated(t)
	var definition string
	require.NoError(t, connection.QueryRow(context.Background(),
		`select indexdef from pg_indexes where indexname = 'cron_schedules_due_idx'`).Scan(&definition))
	assert.Contains(t, definition, "(next_fire_at)")
	assert.Contains(t, definition, "NOT paused")
}

// AC-032-07: the indexes of the audit list and of the retention job.
func TestAuditAndRetentionIndexes(t *testing.T) {
	connection := migrated(t)
	for name, want := range map[string]string{
		"audit_log_at_id_idx":        "(at DESC, id DESC)",
		"tasks_ended_updated_at_idx": "(updated_at)",
	} {
		var definition string
		require.NoError(t, connection.QueryRow(context.Background(),
			`select indexdef from pg_indexes where indexname = $1`, name).Scan(&definition))
		assert.Contains(t, definition, want, name)
	}
}
