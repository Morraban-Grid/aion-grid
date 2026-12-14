//go:build integration

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

const chaosSchedule = `{"name":"nightly","cron_expr":"0 3 * * *","task_type":"chaos.run","payload":{"sleep_ms":1}}`

type scheduleBody struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	CronExpr    string          `json:"cron_expr"`
	Timezone    string          `json:"timezone"`
	TaskType    string          `json:"task_type"`
	Payload     json.RawMessage `json:"payload"`
	Priority    string          `json:"priority"`
	Paused      bool            `json:"paused"`
	LastFiredAt *time.Time      `json:"last_fired_at"`
	NextFireAt  *time.Time      `json:"next_fire_at"`
}

type schedulePage struct {
	Items      []scheduleBody `json:"items"`
	NextCursor *string        `json:"next_cursor"`
}

func scheduleCall(t *testing.T, base, method, path, scopes, body string) (int, string) {
	t.Helper()
	return dlqCall(t, method, base, "/schedules"+path, scopes, body)
}

func createSchedule(t *testing.T, base, body string) scheduleBody {
	t.Helper()
	status, answer := scheduleCall(t, base, http.MethodPost, "", "schedules:write", body)
	require.Equal(t, 201, status, answer)
	var created scheduleBody
	require.NoError(t, json.Unmarshal([]byte(answer), &created))
	return created
}

func (r relayRig) schedule(t *testing.T, id string) (paused bool, last, next *time.Time) {
	t.Helper()
	require.NoError(t, r.pool.QueryRow(context.Background(),
		`select paused, last_fired_at, next_fire_at from cron_schedules where id = $1`, id).Scan(&paused, &last, &next))
	return paused, last, next
}

func (r relayRig) makeDue(t *testing.T, id string, ago time.Duration) {
	t.Helper()
	_, err := r.pool.Exec(context.Background(),
		`update cron_schedules set next_fire_at = now() - make_interval(secs => $2) where id = $1`, id, ago.Seconds())
	require.NoError(t, err)
}

func (r relayRig) cronTasks(t *testing.T, client string) int {
	t.Helper()
	return r.count(t, `select count(*) from tasks where client_id = $1`, client)
}

func (r relayRig) advisoryLocks(t *testing.T) int {
	t.Helper()
	return r.count(t, `select count(*) from pg_locks where locktype = 'advisory'
		and database = (select oid from pg_database where datname = current_database())`)
}

// AC-031-01, AC-031-04
func TestAC_031_01_04_CreateAndRead(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))

	before := time.Now().UTC()
	created := createSchedule(t, api, chaosSchedule)
	assert.Equal(t, "nightly", created.Name)
	assert.Equal(t, "UTC", created.Timezone)
	assert.Equal(t, "default", created.Priority)
	assert.JSONEq(t, `{"sleep_ms":1}`, string(created.Payload))
	assert.False(t, created.Paused)
	assert.Nil(t, created.LastFiredAt)
	require.NotNil(t, created.NextFireAt)
	assert.True(t, created.NextFireAt.After(before))
	assert.Equal(t, 3, created.NextFireAt.Hour())
	assert.Zero(t, created.NextFireAt.Minute())
	assert.Equal(t, 1, rig.audits(t, "create"))
	assert.Equal(t, "test-client", rig.text(t, `select actor from audit_log where action = 'create'`))

	status, body := scheduleCall(t, api, http.MethodGet, "/"+created.ID, "schedules:read", "")
	require.Equal(t, 200, status, body)
	var read scheduleBody
	require.NoError(t, json.Unmarshal([]byte(body), &read))
	assert.Equal(t, created, read)

	for _, id := range []string{kernel.UUIDv7Generator{}.NewID().String(), "not-an-id"} {
		status, body = scheduleCall(t, api, http.MethodGet, "/"+id, "schedules:read", "")
		assert.Equal(t, 404, status, id)
		assert.Contains(t, body, "urn:aion:problem:not_found")
	}

	for _, name := range []string{"b", "a", "c"} {
		createSchedule(t, api, strings.Replace(chaosSchedule, "nightly", name, 1))
	}
	var names []string
	query := "?limit=2"
	for range 5 {
		status, body = scheduleCall(t, api, http.MethodGet, query, "schedules:read", "")
		require.Equal(t, 200, status, body)
		var page schedulePage
		require.NoError(t, json.Unmarshal([]byte(body), &page))
		for _, item := range page.Items {
			names = append(names, item.Name)
		}
		if page.NextCursor == nil {
			break
		}
		query = "?limit=2&cursor=" + *page.NextCursor
	}
	assert.Equal(t, []string{"a", "b", "c", "nightly", "system.retention"}, names)
	for _, query := range []string{"?limit=0", "?limit=201", "?cursor=zzz"} {
		status, _ = scheduleCall(t, api, http.MethodGet, query, "schedules:read", "")
		assert.Equal(t, 422, status, query)
	}
}

// AC-031-02, AC-031-03
func TestAC_031_02_03_InvalidAndDuplicate(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	bad := `{"name":"system.retention","cron_expr":"@every 1h","timezone":"Mars/Base","task_type":"nope","priority":"urgent","payload":{"x":1},"extra":1}`
	status, body := scheduleCall(t, api, http.MethodPost, "", "schedules:write", bad)
	assert.Equal(t, 422, status, body)
	for _, field := range []string{"name", "cron_expr", "timezone", "task_type", "priority", "extra"} {
		assert.Contains(t, body, `"`+field+`"`, field)
	}
	for _, body := range []string{
		`{"cron_expr":"* * * * *","task_type":"chaos.run"}`,
		`{"name":1,"cron_expr":"* * * * *","task_type":"chaos.run"}`,
		`{"name":"x","cron_expr":"* * * * *","task_type":"chaos.run","payload":[]}`,
		`{"name":"x","cron_expr":"* * * * *","task_type":"email.send","payload":{}}`,
		`{"name":"x","cron_expr":"61 * * * *","task_type":"chaos.run"}`,
		`{"name":"` + strings.Repeat("a", 101) + `","cron_expr":"* * * * *","task_type":"chaos.run"}`,
	} {
		status, answer := scheduleCall(t, api, http.MethodPost, "", "schedules:write", body)
		assert.Equal(t, 422, status, body+answer)
	}
	for _, body := range []string{"", "[]", "nope", "null"} {
		status, _ = scheduleCall(t, api, http.MethodPost, "", "schedules:write", body)
		assert.Equal(t, 400, status, body)
	}
	assert.Zero(t, rig.count(t, `select count(*) from cron_schedules where name not like 'system.%'`))
	assert.Zero(t, rig.audits(t, "create"))

	createSchedule(t, api, chaosSchedule)
	status, body = scheduleCall(t, api, http.MethodPost, "", "schedules:write", chaosSchedule)
	assert.Equal(t, 409, status, body)
	assert.Equal(t, 1, rig.count(t, `select count(*) from cron_schedules where name not like 'system.%'`))
}

// AC-031-05, AC-031-06, AC-031-07
func TestAC_031_05_06_07_ChangePauseResumeDelete(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	created := createSchedule(t, api, chaosSchedule)
	other := createSchedule(t, api, strings.Replace(chaosSchedule, "nightly", "other", 1))

	status, body := scheduleCall(t, api, http.MethodPatch, "/"+created.ID, "schedules:write",
		`{"priority":"high","cron_expr":"30 4 * * *","timezone":"Europe/Madrid"}`)
	require.Equal(t, 200, status, body)
	var patched scheduleBody
	require.NoError(t, json.Unmarshal([]byte(body), &patched))
	assert.Equal(t, "high", patched.Priority)
	assert.Equal(t, "nightly", patched.Name)
	assert.Equal(t, "Europe/Madrid", patched.Timezone)
	madrid, err := time.LoadLocation("Europe/Madrid")
	require.NoError(t, err)
	assert.Equal(t, 4, patched.NextFireAt.In(madrid).Hour())
	assert.Equal(t, 30, patched.NextFireAt.In(madrid).Minute())
	assert.Equal(t, 1, rig.audits(t, "update"))

	for _, bad := range []string{`{}`, `{"paused":true}`, `{"next_fire_at":"2030-01-01T00:00:00Z"}`, `{"task_type":"nope"}`, `{"payload":{"a":1},"task_type":"email.send"}`} {
		status, body = scheduleCall(t, api, http.MethodPatch, "/"+created.ID, "schedules:write", bad)
		assert.Equal(t, 422, status, bad+body)
	}
	status, _ = scheduleCall(t, api, http.MethodPatch, "/"+created.ID, "schedules:write", `{"name":"other"}`)
	assert.Equal(t, 409, status)
	status, _ = scheduleCall(t, api, http.MethodPatch, "/"+kernel.UUIDv7Generator{}.NewID().String(), "schedules:write", `{"priority":"low"}`)
	assert.Equal(t, 404, status)
	assert.Equal(t, 1, rig.audits(t, "update"))

	status, body = scheduleCall(t, api, http.MethodPost, "/"+created.ID+"/pause", "schedules:write", "")
	require.Equal(t, 200, status, body)
	var paused scheduleBody
	require.NoError(t, json.Unmarshal([]byte(body), &paused))
	assert.True(t, paused.Paused)
	assert.Nil(t, paused.NextFireAt)
	scheduleCall(t, api, http.MethodPost, "/"+created.ID+"/pause", "schedules:write", "")
	assert.Equal(t, 1, rig.audits(t, "pause"))

	status, body = scheduleCall(t, api, http.MethodPost, "/"+created.ID+"/resume", "schedules:write", "")
	require.Equal(t, 200, status, body)
	var resumed scheduleBody
	require.NoError(t, json.Unmarshal([]byte(body), &resumed))
	assert.False(t, resumed.Paused)
	require.NotNil(t, resumed.NextFireAt)
	assert.True(t, resumed.NextFireAt.After(time.Now()))
	scheduleCall(t, api, http.MethodPost, "/"+created.ID+"/resume", "schedules:write", "")
	assert.Equal(t, 1, rig.audits(t, "resume"))
	for _, action := range []string{"pause", "resume"} {
		status, _ = scheduleCall(t, api, http.MethodPost, "/"+kernel.UUIDv7Generator{}.NewID().String()+"/"+action, "schedules:write", "")
		assert.Equal(t, 404, status, action)
	}

	status, body = scheduleCall(t, api, http.MethodDelete, "/"+other.ID, "schedules:write", "")
	assert.Equal(t, 204, status, body)
	assert.Equal(t, 1, rig.count(t, `select count(*) from cron_schedules where name not like 'system.%'`))
	assert.Equal(t, 1, rig.audits(t, "delete"))
	status, _ = scheduleCall(t, api, http.MethodDelete, "/"+other.ID, "schedules:write", "")
	assert.Equal(t, 404, status)
	assert.Equal(t, 1, rig.audits(t, "delete"))
}

// AC-031-08
func TestAC_031_08_Scopes(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	created := createSchedule(t, api, chaosSchedule)
	id := "/" + created.ID
	type call struct{ method, path, scope, body string }
	for _, c := range []call{
		{http.MethodGet, "", "schedules:read", ""},
		{http.MethodPost, "", "schedules:write", chaosSchedule},
		{http.MethodGet, id, "schedules:read", ""},
		{http.MethodPatch, id, "schedules:write", `{"priority":"low"}`},
		{http.MethodPost, id + "/pause", "schedules:write", ""},
		{http.MethodPost, id + "/resume", "schedules:write", ""},
		{http.MethodDelete, id, "schedules:write", ""},
	} {
		other := "schedules:write"
		if c.scope == other {
			other = "schedules:read"
		}
		for _, scopes := range []string{other, "tasks:write dlq:write", ""} {
			status, body := scheduleCall(t, api, c.method, c.path, scopes, c.body)
			want := 403
			if scopes == "" {
				want = 401
			}
			assert.Equal(t, want, status, "%s %s with %q: %s", c.method, c.path, scopes, body)
		}
	}
	assert.Equal(t, 1, rig.count(t, `select count(*) from cron_schedules where name not like 'system.%'`))
}

// AC-031-09, AC-031-10
func TestAC_031_09_ADueScheduleCreatesATask(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	created := createSchedule(t, api, strings.Replace(chaosSchedule, `"payload"`, `"priority":"high","payload"`, 1))
	rig.makeDue(t, created.ID, 10*time.Second)

	logs, _ := startRole(t, "scheduler", rig.values(nil))
	require.Eventually(t, func() bool { return rig.cronTasks(t, "cron:nightly") == 1 }, 20*time.Second, 50*time.Millisecond, "%s", logs)

	var priority, taskType, status, payload string
	require.NoError(t, rig.pool.QueryRow(context.Background(),
		`select priority, type, status, payload::text from tasks where client_id = 'cron:nightly'`).Scan(&priority, &taskType, &status, &payload))
	assert.Equal(t, "high", priority)
	assert.Equal(t, "chaos.run", taskType)
	assert.JSONEq(t, `{"sleep_ms":1}`, payload)
	assert.Contains(t, []string{"pending", "queued"}, status)
	assert.Equal(t, 1, rig.count(t, `select count(*) from audit_log where action = 'submit' and actor = 'cron:nightly'`))
	assert.Equal(t, 1, rig.count(t, `select count(*) from outbox_events`))

	_, last, next := rig.schedule(t, created.ID)
	require.NotNil(t, last)
	assert.WithinDuration(t, time.Now(), *last, time.Minute)
	require.NotNil(t, next)
	assert.True(t, next.After(time.Now()))
	require.Eventually(t, func() bool { return logs.entry("schedule fired") != nil }, 5*time.Second, 20*time.Millisecond)
	assert.Equal(t, created.ID, logs.entry("schedule fired")["schedule_id"])
	assert.NotEmpty(t, logs.entry("schedule fired")["task_id"])

	time.Sleep(time.Second) // later rounds do not make a second task for the same tick
	assert.Equal(t, 1, rig.cronTasks(t, "cron:nightly"))
}

// AC-031-11
func TestAC_031_11_ALateTickIsSkipped(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	created := createSchedule(t, api, chaosSchedule)
	rig.makeDue(t, created.ID, 2*time.Hour)

	logs, _ := startRole(t, "scheduler", rig.values(nil))
	require.Eventually(t, func() bool { return logs.entry("schedule ticks skipped") != nil }, 20*time.Second, 50*time.Millisecond, "%s", logs)
	assert.Equal(t, created.ID, logs.entry("schedule ticks skipped")["schedule_id"])
	_, last, next := rig.schedule(t, created.ID)
	assert.Nil(t, last)
	assert.True(t, next.After(time.Now()))
	assert.Zero(t, rig.cronTasks(t, "cron:nightly"))
}

// AC-031-12
func TestAC_031_12_OnlyTheLeaderFiresAndAnotherTakesOver(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	values := rig.values(map[string]string{"AION_CRON_POLL": "100ms"})

	firstLogs, stopFirst := startRole(t, "scheduler", values)
	secondLogs, stopSecond := startRole(t, "scheduler", values)
	isLeader := func(logs *syncBuffer) bool {
		entry := logs.entry("cron leader")
		return entry != nil && entry["state"] == "acquired"
	}
	require.Eventually(t, func() bool { return rig.advisoryLocks(t) == 1 }, 20*time.Second, 50*time.Millisecond)
	require.Eventually(t, func() bool { return isLeader(firstLogs) != isLeader(secondLogs) }, 10*time.Second, 50*time.Millisecond,
		"one scheduler is the leader")

	for i := range 3 {
		created := createSchedule(t, api, strings.Replace(chaosSchedule, "nightly", "s"+string(rune('a'+i)), 1))
		rig.makeDue(t, created.ID, 5*time.Second)
	}
	require.Eventually(t, func() bool { return rig.count(t, `select count(*) from tasks where client_id like 'cron:%'`) == 3 },
		20*time.Second, 50*time.Millisecond)
	time.Sleep(time.Second)
	assert.Equal(t, 3, rig.count(t, `select count(*) from tasks where client_id like 'cron:%'`), "two schedulers do not make a tick twice")

	// The leader stops: the other one takes the lock and fires the next due tick.
	stopLeader, stopOther := stopFirst, stopSecond
	if !isLeader(firstLogs) {
		stopLeader, stopOther = stopSecond, stopFirst
	}
	stopLeader()
	require.Eventually(t, func() bool { return rig.advisoryLocks(t) == 1 }, 20*time.Second, 50*time.Millisecond)
	late := createSchedule(t, api, strings.Replace(chaosSchedule, "nightly", "late", 1))
	rig.makeDue(t, late.ID, 2*time.Second)
	require.Eventually(t, func() bool { return rig.cronTasks(t, "cron:late") == 1 }, 20*time.Second, 50*time.Millisecond)

	// The connection of the new leader is killed: the lock is lost and taken again.
	_, err := rig.pool.Exec(context.Background(), `select pg_terminate_backend(pid) from pg_locks
		where locktype = 'advisory' and granted`)
	require.NoError(t, err)
	again := createSchedule(t, api, strings.Replace(chaosSchedule, "nightly", "again", 1))
	rig.makeDue(t, again.ID, 2*time.Second)
	require.Eventually(t, func() bool { return rig.cronTasks(t, "cron:again") == 1 }, 20*time.Second, 50*time.Millisecond)

	stopOther()
	assert.Eventually(t, func() bool { return rig.advisoryLocks(t) == 0 }, 10*time.Second, 50*time.Millisecond, "the lock is free after the exit")
}

// AC-031-13, AC-031-14
func TestAC_031_13_14_FailedAndPausedSchedules(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	broken := createSchedule(t, api, strings.Replace(chaosSchedule, "nightly", "broken", 1))
	good := createSchedule(t, api, strings.Replace(chaosSchedule, "nightly", "good", 1))
	paused := createSchedule(t, api, strings.Replace(chaosSchedule, "nightly", "paused", 1))
	deleted := createSchedule(t, api, strings.Replace(chaosSchedule, "nightly", "deleted", 1))
	_, err := rig.pool.Exec(context.Background(), `update cron_schedules set task_type = 'removed.type' where id = $1`, broken.ID)
	require.NoError(t, err)
	_, err = rig.pool.Exec(context.Background(), `update cron_schedules set paused = true where id = $1`, paused.ID)
	require.NoError(t, err)
	for _, s := range []scheduleBody{broken, good, paused, deleted} {
		rig.makeDue(t, s.ID, 5*time.Second)
	}
	status, _ := scheduleCall(t, api, http.MethodDelete, "/"+deleted.ID, "schedules:write", "")
	require.Equal(t, 204, status)

	logs, _ := startRole(t, "scheduler", rig.values(nil))
	require.Eventually(t, func() bool { return rig.cronTasks(t, "cron:good") == 1 }, 20*time.Second, 50*time.Millisecond, "%s", logs)
	require.Eventually(t, func() bool { return logs.entry("schedule tick failed") != nil }, 5*time.Second, 20*time.Millisecond)
	assert.Equal(t, broken.ID, logs.entry("schedule tick failed")["schedule_id"])
	assert.Zero(t, rig.cronTasks(t, "cron:broken"))
	_, last, next := rig.schedule(t, broken.ID)
	assert.Nil(t, last)
	assert.True(t, next.After(time.Now()), "the broken schedule moves to its next tick")
	assert.Zero(t, rig.cronTasks(t, "cron:paused"))
	assert.Zero(t, rig.cronTasks(t, "cron:deleted"))
}

// AC-031-16
func TestAC_031_16_DatabaseDown(t *testing.T) {
	base, _ := startAPI(t, settings(nil))
	id := kernel.UUIDv7Generator{}.NewID().String()
	for name, c := range map[string][3]string{
		"list":   {http.MethodGet, "", ""},
		"get":    {http.MethodGet, "/" + id, ""},
		"create": {http.MethodPost, "", chaosSchedule},
		"patch":  {http.MethodPatch, "/" + id, `{"priority":"low"}`},
		"pause":  {http.MethodPost, "/" + id + "/pause", ""},
		"delete": {http.MethodDelete, "/" + id, ""},
	} {
		scope := "schedules:write"
		if c[0] == http.MethodGet {
			scope = "schedules:read"
		}
		status, body := scheduleCall(t, base, c[0], c[1], scope, c[2])
		assert.Equal(t, 500, status, name+body)
		assert.Contains(t, body, "urn:aion:problem:internal", name)
		for _, secret := range []string{"s3cr3t", "127.0.0.1", "connect"} {
			assert.NotContains(t, body, secret, name)
		}
	}
}

// AC-031-02: a value that PostgreSQL cannot store is an invalid input, not a server error.
func TestAC_031_02_NULCharactersAre422(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	for _, body := range []string{
		`{"name":"a\u0000b","cron_expr":"* * * * *","task_type":"chaos.run"}`,
		`{"name":"x","cron_expr":"* * * * *","task_type":"email.send","payload":{"to":["a@b.co"],"subject":"s\u0000","text":"t"}}`,
	} {
		status, body := scheduleCall(t, api, http.MethodPost, "", "schedules:write", body)
		assert.Equal(t, 422, status, body)
	}
	assert.Zero(t, rig.count(t, `select count(*) from cron_schedules where name not like 'system.%'`))
}
