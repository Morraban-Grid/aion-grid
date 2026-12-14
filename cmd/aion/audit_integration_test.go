//go:build integration

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

type auditBody struct {
	ID        string  `json:"id"`
	Entity    string  `json:"entity"`
	EntityID  string  `json:"entity_id"`
	Action    string  `json:"action"`
	FromState *string `json:"from_state"`
	ToState   *string `json:"to_state"`
	Actor     string  `json:"actor"`
	Reason    *string `json:"reason"`
	At        string  `json:"at"`
}

type auditPage struct {
	Items      []auditBody `json:"items"`
	NextCursor *string     `json:"next_cursor"`
}

func (r relayRig) auditEntry(t *testing.T, entity, action, actor string, at time.Time) string {
	t.Helper()
	id := kernel.UUIDv7Generator{}.NewID()
	_, err := r.pool.Exec(context.Background(), `insert into audit_log (id, entity, entity_id, action, from_state, to_state, actor, reason, at)
		values ($1, $2, $3, $4, null, 'x', $5, null, $6)`, id, entity, "e-"+entity, action, actor, at)
	require.NoError(t, err)
	return id.String()
}

func auditList(t *testing.T, base, query string) (int, string) {
	t.Helper()
	return dlqCall(t, http.MethodGet, base, "/audit"+query, "audit:read", "")
}

func auditIDs(t *testing.T, base, query string) []string {
	t.Helper()
	status, body := auditList(t, base, query)
	require.Equal(t, 200, status, body)
	var page auditPage
	require.NoError(t, json.Unmarshal([]byte(body), &page))
	var ids []string
	for _, item := range page.Items {
		ids = append(ids, item.ID)
	}
	return ids
}

// AC-032-01, AC-032-02, AC-032-03
func TestAC_032_01_02_03_ListFilterAndPage(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	base := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	oldest := rig.auditEntry(t, "task", "submit", "a", base)
	sameA := rig.auditEntry(t, "schedule", "create", "b", base.Add(time.Minute))
	sameB := rig.auditEntry(t, "schedule", "pause", "b", base.Add(time.Minute))
	newest := rig.auditEntry(t, "task", "cancel", "a", base.Add(2*time.Minute))

	status, body := auditList(t, api, "")
	require.Equal(t, 200, status, body)
	var page auditPage
	require.NoError(t, json.Unmarshal([]byte(body), &page))
	require.Len(t, page.Items, 4)
	assert.Equal(t, newest, page.Items[0].ID, "newest first")
	assert.Equal(t, oldest, page.Items[3].ID)
	assert.Nil(t, page.Items[0].FromState)
	assert.Equal(t, "x", *page.Items[0].ToState)
	assert.Nil(t, page.Items[0].Reason)
	assert.Nil(t, page.NextCursor)
	assert.NotContains(t, body, `"payload"`)

	// The ones with the same time keep their order from page to page.
	var followed []string
	query := "?limit=1"
	for range 6 {
		status, body = auditList(t, api, query)
		require.Equal(t, 200, status, body)
		var p auditPage
		require.NoError(t, json.Unmarshal([]byte(body), &p))
		for _, item := range p.Items {
			followed = append(followed, item.ID)
		}
		if p.NextCursor == nil {
			break
		}
		query = "?limit=1&cursor=" + url.QueryEscape(*p.NextCursor)
	}
	assert.Equal(t, auditIDs(t, api, ""), followed)
	assert.ElementsMatch(t, []string{oldest, sameA, sameB, newest}, followed)

	assert.ElementsMatch(t, []string{oldest, newest}, auditIDs(t, api, "?entity=task"))
	assert.ElementsMatch(t, []string{sameA, sameB}, auditIDs(t, api, "?actor=b"))
	assert.Equal(t, []string{sameB}, auditIDs(t, api, "?entity=schedule&action=pause"))
	assert.Equal(t, []string{oldest}, auditIDs(t, api, "?entity_id=e-task&actor=a&to="+url.QueryEscape(base.Format(time.RFC3339))))
	assert.ElementsMatch(t, []string{sameA, sameB},
		auditIDs(t, api, "?from="+url.QueryEscape(base.Add(time.Minute).Format(time.RFC3339))+"&to="+url.QueryEscape(base.Add(time.Minute).Format(time.RFC3339))))
	assert.Empty(t, auditIDs(t, api, "?actor=nobody"))

	for _, query := range []string{"?limit=0", "?limit=201", "?cursor=zzz", "?cursor=", "?from=yesterday", "?to=1", "?entity=",
		"?from=" + url.QueryEscape(base.Add(time.Hour).Format(time.RFC3339)) + "&to=" + url.QueryEscape(base.Format(time.RFC3339))} {
		status, body = auditList(t, api, query)
		assert.Equal(t, 422, status, query+body)
		assert.Contains(t, body, "urn:aion:problem:invalid_input", query)
	}
}

// AC-032-04
func TestAC_032_04_Scope(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	for _, scopes := range []string{"tasks:read tasks:write dlq:read dlq:write schedules:read schedules:write"} {
		status, _ := dlqCall(t, http.MethodGet, api, "/audit", scopes, "")
		assert.Equal(t, 403, status)
	}
	status, _ := dlqCall(t, http.MethodGet, api, "/audit", "", "")
	assert.Equal(t, 401, status)
}

// AC-032-05
func TestAC_032_05_DatabaseDown(t *testing.T) {
	base, _ := startAPI(t, settings(nil))
	status, body := auditList(t, base, "")
	assert.Equal(t, 500, status)
	assert.Contains(t, body, "urn:aion:problem:internal")
	for _, secret := range []string{"s3cr3t", "127.0.0.1", "connect"} {
		assert.NotContains(t, body, secret)
	}
}

// AC-032-06, AC-032-07
func TestAC_032_06_07_TheTypeAndTheBuiltInSchedule(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	status, body := dlqCall(t, http.MethodGet, api, "/task-types", "tasks:read", "")
	require.Equal(t, 200, status, body)
	assert.Contains(t, body, `"name":"system.retention"`)

	var expr, zone, taskType, payload, priority string
	var paused bool
	var next time.Time
	require.NoError(t, rig.pool.QueryRow(context.Background(), `select cron_expr, timezone, task_type, payload::text, priority, paused, next_fire_at
		from cron_schedules where id = '019b0000-0000-7000-8000-000000000001' and name = 'system.retention'`).
		Scan(&expr, &zone, &taskType, &payload, &priority, &paused, &next))
	assert.Equal(t, "0 3 * * *", expr)
	assert.Equal(t, "UTC", zone)
	assert.Equal(t, "system.retention", taskType)
	assert.JSONEq(t, `{}`, payload)
	assert.Equal(t, "low", priority)
	assert.False(t, paused)
	assert.Equal(t, 3, next.UTC().Hour())
	assert.Zero(t, next.UTC().Minute())
	assert.True(t, next.After(time.Now()))
	assert.True(t, next.Before(time.Now().Add(25*time.Hour)))
}

// AC-032-08
func TestAC_032_08_TheBuiltInScheduleIsProtected(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	const id = "/019b0000-0000-7000-8000-000000000001"

	status, body := scheduleCall(t, api, http.MethodGet, id, "schedules:read", "")
	require.Equal(t, 200, status, body)
	for _, bad := range []string{`{"name":"mine"}`, `{"task_type":"chaos.run"}`, `{"payload":{"sleep_ms":1}}`, `{"priority":"high"}`} {
		status, body = scheduleCall(t, api, http.MethodPatch, id, "schedules:write", bad)
		assert.Equal(t, 409, status, bad+body)
	}
	status, body = scheduleCall(t, api, http.MethodDelete, id, "schedules:write", "")
	assert.Equal(t, 409, status, body)
	status, body = scheduleCall(t, api, http.MethodPost, "", "schedules:write",
		`{"name":"system.mine","cron_expr":"* * * * *","task_type":"chaos.run"}`)
	assert.Equal(t, 422, status, body)

	status, body = scheduleCall(t, api, http.MethodPatch, id, "schedules:write", `{"cron_expr":"30 4 * * *","name":"system.retention"}`)
	assert.Equal(t, 200, status, body)
	status, _ = scheduleCall(t, api, http.MethodPost, id+"/pause", "schedules:write", "")
	assert.Equal(t, 200, status)
	status, _ = scheduleCall(t, api, http.MethodPost, id+"/resume", "schedules:write", "")
	assert.Equal(t, 200, status)
	assert.Equal(t, 1, rig.count(t, `select count(*) from cron_schedules where name = 'system.retention' and cron_expr = '30 4 * * *'`))
}

// retained are the rows that the retention test stores: what is old and what is new.
func (r relayRig) retentionTask(t *testing.T, status string, age time.Duration) kernel.ID {
	t.Helper()
	id := kernel.UUIDv7Generator{}.NewID()
	at := time.Now().UTC().Add(-age)
	_, err := r.pool.Exec(context.Background(), `insert into tasks (id, type, priority, status, payload, timeout_seconds, max_retries, attempt_count,
		client_id, created_at, updated_at) values ($1, 'chaos.run', 'default', $2, '{}'::jsonb, 30, 1, 1, 'client-r', $3, $3)`, id, status, at)
	require.NoError(t, err)
	_, err = r.pool.Exec(context.Background(), `insert into executions (id, task_id, attempt_number, worker_id, started_at) values ($1, $2, 1, $3, $4)`,
		kernel.UUIDv7Generator{}.NewID(), id, kernel.UUIDv7Generator{}.NewID(), at)
	require.NoError(t, err)
	_, err = r.pool.Exec(context.Background(), `insert into outbox_events (id, task_id, kind, created_at, published_at) values ($1, $2, 'enqueue', $3, $3)`,
		kernel.UUIDv7Generator{}.NewID(), id, at)
	require.NoError(t, err)
	_, err = r.pool.Exec(context.Background(), `insert into idempotency_keys (client_id, key, body_hash, task_id, expires_at) values ('client-r', $1, 'h', $2, $3)`,
		uuid.New().String(), id, at.Add(24*time.Hour))
	require.NoError(t, err)
	return id
}

func (r relayRig) exists(t *testing.T, id kernel.ID) bool {
	t.Helper()
	return r.count(t, `select count(*) from tasks where id = $1`, id) == 1
}

// AC-032-09, AC-032-10, AC-032-11, AC-032-12, AC-032-14, AC-032-15
func TestAC_032_09_to_15_TheScheduleRunsTheRetention(t *testing.T) {
	rig := newRelayRig(t)
	const day = 24 * time.Hour
	var oldEnded, newEnded, oldActive []kernel.ID
	for _, status := range []string{"succeeded", "failed", "dead", "cancelled"} {
		oldEnded = append(oldEnded, rig.retentionTask(t, status, 40*day))
		newEnded = append(newEnded, rig.retentionTask(t, status, 20*day))
	}
	for _, status := range []string{"pending", "scheduled", "queued", "running", "retrying"} {
		oldActive = append(oldActive, rig.retentionTask(t, status, 40*day))
	}
	oldAudit := rig.auditEntry(t, "task", "old", "a", time.Now().UTC().Add(-40*day))
	newAudit := rig.auditEntry(t, "task", "new", "a", time.Now().UTC().Add(-20*day))
	// More than one batch of old audit entries.
	for range 1200 {
		_, err := rig.pool.Exec(context.Background(), `insert into audit_log (id, entity, entity_id, action, actor, at)
			values ($1, 'task', 'bulk', 'old', 'a', now() - interval '41 days')`, kernel.UUIDv7Generator{}.NewID())
		require.NoError(t, err)
	}
	// An event published long ago of a task that stays, and one that is not published yet.
	keeper := newEnded[0]
	_, err := rig.pool.Exec(context.Background(), `insert into outbox_events (id, task_id, kind, created_at, published_at) values ($1, $2, 'cancel', now() - interval '45 days', now() - interval '45 days')`,
		kernel.UUIDv7Generator{}.NewID(), keeper)
	require.NoError(t, err)
	_, err = rig.pool.Exec(context.Background(), `insert into outbox_events (id, task_id, kind, created_at) values ($1, $2, 'cancel', now() - interval '45 days')`,
		kernel.UUIDv7Generator{}.NewID(), oldActive[0])
	require.NoError(t, err)
	_, err = rig.pool.Exec(context.Background(), `insert into idempotency_keys (client_id, key, body_hash, task_id, expires_at) values ('client-r', 'expired', 'h', $1, now() - interval '1 hour')`, keeper)
	require.NoError(t, err)

	// The schedule of the retention is due, and the scheduler and a worker do the rest.
	_, err = rig.pool.Exec(context.Background(), `update cron_schedules set next_fire_at = now() - interval '5 seconds' where name = 'system.retention'`)
	require.NoError(t, err)
	startRole(t, "scheduler", rig.values(nil))
	startWorker(t, rig)

	require.Eventually(t, func() bool {
		return rig.count(t, `select count(*) from tasks where type = 'system.retention' and status = 'succeeded'`) == 1
	}, 60*time.Second, 100*time.Millisecond, "the task of the schedule ran")
	assert.Equal(t, 1, rig.count(t, `select count(*) from tasks where type = 'system.retention' and client_id = 'cron:system.retention'`), "AC-032-15")

	for _, id := range oldEnded {
		assert.False(t, rig.exists(t, id), "an old task that ended is deleted")
		assert.Zero(t, rig.count(t, `select count(*) from executions where task_id = $1`, id))
		assert.Zero(t, rig.count(t, `select count(*) from outbox_events where task_id = $1`, id))
		assert.Zero(t, rig.count(t, `select count(*) from idempotency_keys where task_id = $1`, id))
	}
	for _, id := range append(append([]kernel.ID{}, newEnded...), oldActive...) {
		assert.True(t, rig.exists(t, id), "a new task, or one that has not ended, stays")
		assert.Equal(t, 1, rig.count(t, `select count(*) from executions where task_id = $1`, id))
	}
	assert.Zero(t, rig.count(t, `select count(*) from audit_log where at < now() - interval '30 days'`))
	assert.Zero(t, rig.count(t, `select count(*) from audit_log where id = $1`, oldAudit))
	assert.Equal(t, 1, rig.count(t, `select count(*) from audit_log where id = $1`, newAudit))
	assert.Zero(t, rig.count(t, `select count(*) from outbox_events where published_at < now() - interval '30 days'`))
	assert.Equal(t, 1, rig.count(t, `select count(*) from outbox_events where task_id = $1`, oldActive[0]), "the event that was not published stays")
	assert.Zero(t, rig.count(t, `select count(*) from idempotency_keys where key = 'expired'`))

	result := rig.text(t, `select result::text from tasks where type = 'system.retention'`)
	var counts map[string]int
	require.NoError(t, json.Unmarshal([]byte(result), &counts))
	assert.Equal(t, 4, counts["tasks"])
	assert.GreaterOrEqual(t, counts["audit_entries"], 1201)
	assert.GreaterOrEqual(t, counts["outbox_events"], 1)
	assert.GreaterOrEqual(t, counts["idempotency_keys"], 1)
}
