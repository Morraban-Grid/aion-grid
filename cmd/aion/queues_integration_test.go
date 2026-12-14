//go:build integration

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

type queueBody struct {
	Name     string `json:"name"`
	Runtime  string `json:"runtime"`
	Priority string `json:"priority"`
	Weight   int    `json:"weight"`
	Paused   bool   `json:"paused"`
	Depth    struct {
		Pending, Active, Scheduled, Retry, Archived int
	} `json:"depth"`
	ProcessedToday int     `json:"processed_today"`
	FailedToday    int     `json:"failed_today"`
	Latency        float64 `json:"latency_seconds"`
}

type queueList struct {
	Items []queueBody `json:"items"`
}

type workerBody struct {
	ID              string   `json:"id"`
	Runtime         string   `json:"runtime"`
	Host            string   `json:"host"`
	Queues          []string `json:"queues"`
	Concurrency     int      `json:"concurrency"`
	Status          string   `json:"status"`
	LastHeartbeatAt string   `json:"last_heartbeat_at"`
	RunningCount    int      `json:"running_count"`
	StartedAt       string   `json:"started_at"`
}

type workerPage struct {
	Items      []workerBody `json:"items"`
	NextCursor *string      `json:"next_cursor"`
}

func queueCall(t *testing.T, base, method, path, scopes string) (int, string) {
	t.Helper()
	return dlqCall(t, method, base, "/queues"+path, scopes, "")
}

func listQueues(t *testing.T, base string) map[string]queueBody {
	t.Helper()
	status, body := queueCall(t, base, http.MethodGet, "", "queues:read")
	require.Equal(t, 200, status, body)
	var list queueList
	require.NoError(t, json.Unmarshal([]byte(body), &list))
	byName := map[string]queueBody{}
	for _, queue := range list.Items {
		byName[queue.Name] = queue
	}
	return byName
}

func changeQueue(t *testing.T, base, name, action string) queueBody {
	t.Helper()
	status, body := queueCall(t, base, http.MethodPost, "/"+name+"/"+action, "queues:write")
	require.Equal(t, 200, status, body)
	var queue queueBody
	require.NoError(t, json.Unmarshal([]byte(body), &queue))
	return queue
}

// AC-033-01, AC-033-02
func TestAC_033_01_02_ListTheQueues(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))

	status, body := queueCall(t, api, http.MethodGet, "", "queues:read")
	require.Equal(t, 200, status, body)
	var list queueList
	require.NoError(t, json.Unmarshal([]byte(body), &list))
	var names []string
	for _, queue := range list.Items {
		names = append(names, queue.Name)
		assert.False(t, queue.Paused)
		assert.Zero(t, queue.Depth.Pending)
	}
	assert.Equal(t, []string{
		"go.critical", "go.high", "go.default", "go.low", "py.critical", "py.high", "py.default", "py.low",
	}, names)
	assert.Equal(t, queueBody{}.Depth, list.Items[0].Depth)
	assert.Equal(t, "go", list.Items[0].Runtime)
	assert.Equal(t, "python", list.Items[4].Runtime)
	assert.Equal(t, "critical", list.Items[0].Priority)
	assert.Equal(t, []int{8, 4, 2, 1, 8, 4, 2, 1}, []int{
		list.Items[0].Weight, list.Items[1].Weight, list.Items[2].Weight, list.Items[3].Weight,
		list.Items[4].Weight, list.Items[5].Weight, list.Items[6].Weight, list.Items[7].Weight,
	})

	// Tasks published to the broker are counted in their own queue.
	rig.queued(t, "default", nil)
	rig.queued(t, "default", nil)
	rig.queued(t, "high", func(s *relaySeed) { s.Type = "chaos.run" })
	soon := time.Now().Add(time.Hour)
	rig.queued(t, "low", func(s *relaySeed) { s.ProcessAt = &soon })
	queues := listQueues(t, api)
	assert.Equal(t, 2, queues["go.default"].Depth.Pending)
	assert.Equal(t, 1, queues["go.high"].Depth.Pending)
	assert.Zero(t, queues["py.default"].Depth.Pending)
	assert.Zero(t, queues["go.critical"].Depth.Pending)
	assert.Greater(t, queues["go.default"].Latency, -1.0)
}

// AC-033-03, AC-033-04, AC-033-05, AC-033-08
func TestAC_033_03_04_05_08_PauseHoldsTheTasksAndResumeReleasesThem(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	stop := startWorker(t, rig)

	paused := changeQueue(t, api, "go.default", "pause")
	assert.True(t, paused.Paused)
	assert.Equal(t, "go.default", paused.Name)
	assert.True(t, listQueues(t, api)["go.default"].Paused)
	assert.False(t, listQueues(t, api)["go.high"].Paused)

	held := rig.queued(t, "default", nil)
	free := rig.queued(t, "high", nil)
	rig.waitFor(t, free, "succeeded")
	time.Sleep(time.Second)
	assert.Equal(t, "queued", rig.status(t, held), "a paused queue runs nothing")
	assert.Equal(t, 1, listQueues(t, api)["go.default"].Depth.Pending)

	// The pause survives the restart of the worker.
	require.Equal(t, 0, stop())
	startWorker(t, rig)
	time.Sleep(time.Second)
	assert.Equal(t, "queued", rig.status(t, held))
	assert.True(t, listQueues(t, api)["go.default"].Paused)

	resumed := changeQueue(t, api, "go.default", "resume")
	assert.False(t, resumed.Paused)
	rig.waitFor(t, held, "succeeded")
	assert.Zero(t, listQueues(t, api)["go.default"].Depth.Pending)

	status, body := auditList(t, api, "?entity=queue")
	require.Equal(t, 200, status, body)
	var page auditPage
	require.NoError(t, json.Unmarshal([]byte(body), &page))
	require.Len(t, page.Items, 2)
	assert.Equal(t, "resume", page.Items[0].Action)
	assert.Equal(t, "pause", page.Items[1].Action)
	for _, entry := range page.Items {
		assert.Equal(t, "queue", entry.Entity)
		assert.Equal(t, "go.default", entry.EntityID)
		assert.Equal(t, testClient, entry.Actor)
	}
	assert.Equal(t, "active", *page.Items[1].FromState)
	assert.Equal(t, "paused", *page.Items[1].ToState)
	assert.Equal(t, "paused", *page.Items[0].FromState)
	assert.Equal(t, "active", *page.Items[0].ToState)
}

// AC-033-06, AC-033-08
func TestAC_033_06_08_RepeatingChangesNothing(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	assert.False(t, changeQueue(t, api, "py.low", "resume").Paused)
	assert.True(t, changeQueue(t, api, "py.low", "pause").Paused)
	assert.True(t, changeQueue(t, api, "py.low", "pause").Paused)
	assert.Equal(t, 3, rig.count(t, `select count(*) from audit_log where entity = 'queue' and entity_id = 'py.low'`))
	assert.Equal(t, 1, rig.count(t, `select count(*) from audit_log where entity = 'queue' and from_state = 'paused' and to_state = 'paused'`))
	assert.Equal(t, 1, rig.count(t, `select count(*) from audit_log where entity = 'queue' and from_state = 'active' and to_state = 'active'`))
}

// AC-033-07: an unknown name is 404 and nothing is written.
func TestAC_033_07_UnknownQueue(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	for _, name := range []string{"go.urgent", "go", "GO.default", "x%00y", "..%2Fgo.default", "%C3%A9", "go.default%20", "python.default"} {
		for _, action := range []string{"pause", "resume"} {
			status, body := queueCall(t, api, http.MethodPost, "/"+name+"/"+action, "queues:write")
			assert.Equal(t, 404, status, name+" "+action+" "+body)
			assert.Contains(t, body, "urn:aion:problem:not_found", name)
		}
	}
	assert.Zero(t, rig.count(t, `select count(*) from audit_log where entity = 'queue'`))
}

// AC-033-09, AC-033-10
func TestAC_033_09_10_ListWorkers(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	base := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	insert := func(runtime, status string, started time.Time) string {
		id := kernel.UUIDv7Generator{}.NewID()
		_, err := rig.pool.Exec(context.Background(), `insert into workers (id, runtime, hostname, queues, concurrency, status,
			last_heartbeat_at, running_count, started_at) values ($1, $2, 'host-1', '{go.default,go.high}', 4, $3, $4, 2, $5)`,
			id, runtime, status, started.Add(time.Minute), started)
		require.NoError(t, err)
		return id.String()
	}
	oldest := insert("go", "stopped", base)
	sameA := insert("go", "active", base.Add(time.Minute))
	sameB := insert("python", "lost", base.Add(time.Minute))
	newest := insert("python", "active", base.Add(2*time.Minute))

	get := func(query string) (int, workerPage, string) {
		status, body := dlqCall(t, http.MethodGet, api, "/workers"+query, "workers:read", "")
		var page workerPage
		if status == 200 {
			require.NoError(t, json.Unmarshal([]byte(body), &page))
		}
		return status, page, body
	}
	ids := func(query string) []string {
		status, page, body := get(query)
		require.Equal(t, 200, status, body)
		var out []string
		for _, item := range page.Items {
			out = append(out, item.ID)
		}
		return out
	}

	status, page, body := get("")
	require.Equal(t, 200, status, body)
	require.Len(t, page.Items, 4)
	assert.Equal(t, newest, page.Items[0].ID, "newest first")
	assert.Equal(t, oldest, page.Items[3].ID)
	assert.ElementsMatch(t, []string{sameA, sameB}, []string{page.Items[1].ID, page.Items[2].ID})
	first := page.Items[0]
	assert.Equal(t, "python", first.Runtime)
	assert.Equal(t, "host-1", first.Host)
	assert.Equal(t, []string{"go.default", "go.high"}, first.Queues)
	assert.Equal(t, 4, first.Concurrency)
	assert.Equal(t, "active", first.Status)
	assert.Equal(t, 2, first.RunningCount)
	assert.Equal(t, base.Add(2*time.Minute).Format(time.RFC3339), first.StartedAt)
	assert.Equal(t, base.Add(3*time.Minute).Format(time.RFC3339), first.LastHeartbeatAt)
	assert.Nil(t, page.NextCursor)

	assert.ElementsMatch(t, []string{sameA, newest}, ids("?status=active"))
	assert.ElementsMatch(t, []string{sameB, newest}, ids("?runtime=python"))
	assert.Equal(t, []string{newest}, ids("?runtime=python&status=active"))
	assert.Empty(t, ids("?runtime=go&status=lost"))

	// Pages, with two workers that started at the same time.
	var seen []string
	cursor := ""
	for range 5 {
		query := "?limit=1"
		if cursor != "" {
			query += "&cursor=" + cursor
		}
		status, page, body := get(query)
		require.Equal(t, 200, status, body)
		require.LessOrEqual(t, len(page.Items), 1)
		for _, item := range page.Items {
			seen = append(seen, item.ID)
		}
		if page.NextCursor == nil {
			break
		}
		cursor = *page.NextCursor
	}
	assert.ElementsMatch(t, []string{oldest, sameA, sameB, newest}, seen)
	assert.Len(t, seen, 4, "no worker twice")

	for _, query := range []string{"?status=sleeping", "?runtime=rust", "?status=", "?limit=0", "?limit=201", "?limit=-1", "?cursor=nope", "?cursor="} {
		status, body := dlqCall(t, http.MethodGet, api, "/workers"+query, "workers:read", "")
		assert.Equal(t, 422, status, query+body)
	}
}

// AC-033-09: the workers that really run are in the list.
func TestAC_033_09_ARunningWorkerIsListed(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	startWorker(t, rig)
	status, body := dlqCall(t, http.MethodGet, api, "/workers?status=active", "workers:read", "")
	require.Equal(t, 200, status, body)
	var page workerPage
	require.NoError(t, json.Unmarshal([]byte(body), &page))
	require.Len(t, page.Items, 1)
	assert.Equal(t, "go", page.Items[0].Runtime)
	assert.Equal(t, 3, page.Items[0].Concurrency)
	assert.NotContains(t, body, "token")
}

// AC-033-11
func TestAC_033_11_Scopes(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	for name, call := range map[string]struct{ method, path, scope string }{
		"list queues": {http.MethodGet, "/queues", "queues:read"},
		"pause":       {http.MethodPost, "/queues/go.default/pause", "queues:write"},
		"resume":      {http.MethodPost, "/queues/go.default/resume", "queues:write"},
		"workers":     {http.MethodGet, "/workers", "workers:read"},
	} {
		status, body := dlqCall(t, call.method, api, call.path, "", "")
		assert.Equal(t, 401, status, name+body)
		for _, wrong := range []string{"tasks:read tasks:write", "schedules:read schedules:write audit:read dlq:read dlq:write"} {
			status, body = dlqCall(t, call.method, api, call.path, wrong, "")
			assert.Equal(t, 403, status, name+" with "+wrong+body)
			assert.Contains(t, body, "urn:aion:problem:forbidden", name)
		}
		status, body = dlqCall(t, call.method, api, call.path, call.scope, "")
		assert.Equal(t, 200, status, name+body)
	}
	status, _ := dlqCall(t, http.MethodGet, api, "/queues", "queues:write", "")
	assert.Equal(t, 403, status, "write does not read")
	status, _ = dlqCall(t, http.MethodPost, api, "/queues/go.low/pause", "queues:read", "")
	assert.Equal(t, 403, status, "read does not write")
	assert.Zero(t, rig.count(t, `select count(*) from audit_log where entity = 'queue' and actor = ''`))
}

// AC-033-12: Redis and the database down.
func TestAC_033_12_RedisAndDatabaseDown(t *testing.T) {
	base, _ := startAPI(t, settings(nil))
	for name, call := range map[string]struct{ method, path, scope string }{
		"list":   {http.MethodGet, "/queues", "queues:read"},
		"pause":  {http.MethodPost, "/queues/go.default/pause", "queues:write"},
		"resume": {http.MethodPost, "/queues/go.default/resume", "queues:write"},
	} {
		status, body := dlqCall(t, call.method, base, call.path, call.scope, "")
		assert.Equal(t, 503, status, name+body)
		assert.Contains(t, body, "urn:aion:problem:unavailable", name)
		for _, secret := range []string{"s3cr3t", "127.0.0.1", "connect", "dial"} {
			assert.NotContains(t, body, secret, name)
		}
	}
	status, body := dlqCall(t, http.MethodGet, base, "/workers", "workers:read", "")
	assert.Equal(t, 500, status, body)
	assert.Contains(t, body, "urn:aion:problem:internal")
	for _, secret := range []string{"s3cr3t", "127.0.0.1", "connect"} {
		assert.NotContains(t, body, secret)
	}
}

// AC-033-13: the entry is written by a later call when the first could not write it.
func TestAC_033_13_AuditFailureKeepsThePause(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	_, err := rig.pool.Exec(context.Background(), `create function fail_queue_audit() returns trigger language plpgsql as
		$$ begin raise exception 'audit is down'; end $$;
		create trigger fail_queue_audit before insert on audit_log for each row
		when (new.entity = 'queue') execute function fail_queue_audit()`)
	require.NoError(t, err)

	status, body := queueCall(t, api, http.MethodPost, "/go.low/pause", "queues:write")
	assert.Equal(t, 500, status, body)
	assert.Contains(t, body, "urn:aion:problem:internal")
	assert.True(t, listQueues(t, api)["go.low"].Paused, "the queue keeps the new state")
	assert.Zero(t, rig.count(t, `select count(*) from audit_log where entity = 'queue'`))

	_, err = rig.pool.Exec(context.Background(), `drop trigger fail_queue_audit on audit_log`)
	require.NoError(t, err)
	assert.True(t, changeQueue(t, api, "go.low", "pause").Paused)
	assert.Equal(t, 1, rig.count(t, `select count(*) from audit_log where entity = 'queue' and entity_id = 'go.low' and action = 'pause'`))
}
