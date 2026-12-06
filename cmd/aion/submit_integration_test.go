//go:build integration

package main

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/tasks"
	taskspg "github.com/Morraban-Grid/aion-grid/internal/tasks/adapters/postgres"
)

// migratedAPI runs the api role against a new migrated database.
func migratedAPI(t *testing.T) (string, *pgxpool.Pool, *syncBuffer) {
	t.Helper()
	url := emptyDatabase(t)
	runMigrate(t, url, "up")
	pool, err := pgxpool.New(context.Background(), url)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	base, logs := startAPI(t, settings(map[string]string{"AION_DATABASE_URL": url}))
	return base, pool, logs
}

type accepted struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

func decode(t *testing.T, body string) accepted {
	t.Helper()
	var result accepted
	require.NoError(t, json.Unmarshal([]byte(body), &result), body)
	return result
}

func count(t *testing.T, pool *pgxpool.Pool, table string) int {
	t.Helper()
	var n int
	require.NoError(t, pool.QueryRow(context.Background(), "select count(*) from "+table).Scan(&n))
	return n
}

func execute(t *testing.T, pool *pgxpool.Pool, statement string) {
	t.Helper()
	_, err := pool.Exec(context.Background(), statement)
	require.NoError(t, err)
}

func assertStored(t *testing.T, pool *pgxpool.Pool, want int) {
	t.Helper()
	for _, table := range []string{"tasks", "outbox_events", "audit_log"} {
		assert.Equal(t, want, count(t, pool, table), table)
	}
}

// AC-012-01
func TestAC_012_01_Submit(t *testing.T) {
	base, pool, logs := migratedAPI(t)
	status, body := submit(t, base, chaosTask, "key-1")
	require.Equal(t, 202, status, body)
	got := decode(t, body)
	assert.Equal(t, "pending", got.Status)

	var row struct {
		kind, priority, state, payload, client, key string
		timeout, retries, attempts                  int
	}
	require.NoError(t, pool.QueryRow(context.Background(), `select type, priority, status, payload::text,
		client_id, idempotency_key, timeout_seconds, max_retries, attempt_count from tasks where id = $1`,
		got.ID).Scan(&row.kind, &row.priority, &row.state, &row.payload, &row.client, &row.key,
		&row.timeout, &row.retries, &row.attempts))
	assert.Equal(t, []string{"chaos.run", "default", "pending", `{"sleep_ms": 1}`, testClient, "key-1"},
		[]string{row.kind, row.priority, row.state, row.payload, row.client, row.key})
	assert.Equal(t, []int{300, 5, 0}, []int{row.timeout, row.retries, row.attempts})

	var event, entry string
	require.NoError(t, pool.QueryRow(context.Background(),
		`select kind from outbox_events where task_id = $1 and published_at is null`, got.ID).Scan(&event))
	assert.Equal(t, "enqueue", event)
	require.NoError(t, pool.QueryRow(context.Background(), `select concat_ws(' ', entity, action,
		coalesce(from_state, '-'), to_state, actor) from audit_log where entity_id = $1`, got.ID).Scan(&entry))
	assert.Equal(t, "task submit - pending "+testClient, entry)
	require.NotNil(t, logs.entry("task submitted"))
	assert.Equal(t, got.ID, logs.entry("task submitted")["task_id"])
}

// AC-012-02
func TestAC_012_02_AllOrNothing(t *testing.T) {
	base, pool, _ := migratedAPI(t)
	for _, table := range []string{"tasks", "outbox_events", "audit_log", "idempotency_keys"} {
		execute(t, pool, "alter table "+table+" add constraint broken check (false) not valid")
		status, body := submit(t, base, chaosTask, "key-"+table)
		assert.Equal(t, 500, status, "%s: %s", table, body)
		assert.NotContains(t, body, "broken", table)
		assertStored(t, pool, 0)
		assert.Equal(t, 0, count(t, pool, "idempotency_keys"), table)
		execute(t, pool, "alter table "+table+" drop constraint broken")
	}
	status, body := submit(t, base, chaosTask, "key")
	assert.Equal(t, 202, status, body)
	assertStored(t, pool, 1)
}

// AC-012-03, AC-012-06, AC-012-07, AC-012-08
func TestSubmissionKeys(t *testing.T) {
	base, pool, _ := migratedAPI(t)

	status, _ := submit(t, base, `{"type":"chaos.run","payload":{"panic":1}}`, "key")
	assert.Equal(t, 422, status)
	assertStored(t, pool, 0)
	assert.Equal(t, 0, count(t, pool, "idempotency_keys"))

	status, body := submit(t, base, chaosTask, "key")
	require.Equal(t, 202, status, body)
	first := decode(t, body)

	execute(t, pool, "update tasks set status = 'queued'")
	status, body = submit(t, base, chaosTask, "key")
	assert.Equal(t, 200, status, body)
	assert.Equal(t, accepted{ID: first.ID, Status: "queued"}, decode(t, body))

	status, body = submit(t, base, `{"type":"chaos.run","payload":{"sleep_ms":2}}`, "key")
	assert.Equal(t, 409, status, body)
	assertStored(t, pool, 1)

	execute(t, pool, "update idempotency_keys set expires_at = now() - interval '1 second'")
	status, body = submit(t, base, `{"type":"chaos.run","payload":{"sleep_ms":2}}`, "key")
	require.Equal(t, 202, status, body)
	second := decode(t, body)
	assert.NotEqual(t, first.ID, second.ID)
	assertStored(t, pool, 2)
	var holder string
	require.NoError(t, pool.QueryRow(context.Background(),
		"select task_id::text from idempotency_keys where key = 'key'").Scan(&holder))
	assert.Equal(t, second.ID, holder)
}

// AC-012-09
func TestAC_012_09_Concurrent(t *testing.T) {
	base, pool, _ := migratedAPI(t)
	for round := range 5 {
		key := "key-" + string(rune('a'+round))
		const requests = 12
		statuses := make([]int, requests)
		bodies := make([]string, requests)
		var group sync.WaitGroup
		for i := range requests {
			group.Go(func() { statuses[i], bodies[i] = submit(t, base, chaosTask, key) })
		}
		group.Wait()

		created, ids := 0, map[string]bool{}
		for i := range requests {
			require.Contains(t, []int{200, 202}, statuses[i], bodies[i])
			if statuses[i] == 202 {
				created++
			}
			ids[decode(t, bodies[i]).ID] = true
		}
		assert.Equal(t, 1, created, key)
		assert.Len(t, ids, 1, key)
		assertStored(t, pool, round+1)
	}
}

// A value PostgreSQL cannot store is the client's mistake, not an internal error.
func TestPayloadTheDatabaseRejects(t *testing.T) {
	url := emptyDatabase(t)
	runMigrate(t, url, "up")
	pool, err := pgxpool.New(context.Background(), url)
	require.NoError(t, err)
	defer pool.Close()

	err = taskspg.NewRepository(pool).Insert(context.Background(), tasks.Snapshot{
		ID: uuid.NewV7(), Type: "chaos.run", ClientID: "anonymous", Priority: "default", Status: "pending",
		Payload: []byte(`{"a":"\u0000"}`), Timeout: time.Second, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	})
	assert.Equal(t, kernel.KindInvalidInput, kernel.KindOf(err), "%v", err)
}

// No value that a client can send turns into an internal error.
func TestExtremeValues(t *testing.T) {
	base, _, _ := migratedAPI(t)
	task := func(extra string) string { return `{"type":"chaos.run","payload":{}` + extra + `}` }
	for _, body := range []string{
		task(`,"process_at":"0000-01-01T00:00:00Z"`),
		task(`,"process_at":"0000-01-01T00:00:00+23:59"`),
		task(`,"process_at":"9999-12-31T23:59:59.999999999-23:59"`),
		task(`,"timeout_seconds":1e400`),
		task(`,"max_retries":-1e400`),
		`{"type":"\u0000","payload":{}}`,
		`{"type":"chaos.run","payload":{"sleep_ms":1e400}}`,
		`{"type":"chaos.run","payload":{"\u0000":1}}`,
		`{"type":"chaos.run","payload":{"\ud800":1}}`,
		`{"type":"chaos.run","payload":` + strings.Repeat(`{"a":`, 20000) + `1` + strings.Repeat(`}`, 20001),
	} {
		status, answer := submit(t, base, body, "")
		assert.Less(t, status, 500, "%.200s: %.300s", body, answer)
	}
}
