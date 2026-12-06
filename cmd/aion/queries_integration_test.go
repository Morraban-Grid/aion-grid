//go:build integration

package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var base0 = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

type seeded struct {
	id        string
	kind      string
	status    string
	priority  string
	createdAt time.Time
}

// seed stores a task directly, with the values a test needs.
func seed(t *testing.T, pool *pgxpool.Pool, task seeded) {
	t.Helper()
	_, err := pool.Exec(context.Background(), `insert into tasks (id, type, priority, status, payload,
		timeout_seconds, max_retries, attempt_count, client_id, created_at, updated_at)
		values ($1, $2, $3, $4, '{"secret":"payload"}', 60, 1, 0, 'anonymous', $5, $5)`,
		task.id, task.kind, task.priority, task.status, task.createdAt)
	require.NoError(t, err)
}

func fetch(t *testing.T, base, path string) (int, string) {
	t.Helper()
	client := http.Client{Timeout: 30 * time.Second}
	response, err := client.Get(base + path)
	require.NoError(t, err)
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	return response.StatusCode, string(body)
}

type listed struct {
	Items []struct {
		ID string `json:"id"`
	} `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

func list(t *testing.T, base, query string) listed {
	t.Helper()
	status, body := fetch(t, base, "/api/v1/tasks?"+query)
	require.Equal(t, 200, status, body)
	assert.NotContains(t, body, "payload")
	var result listed
	require.NoError(t, json.Unmarshal([]byte(body), &result), body)
	return result
}

func ids(page listed) []string {
	result := []string{}
	for _, item := range page.Items {
		result = append(result, item.ID)
	}
	return result
}

// AC-013-01
func TestAC_013_01_GetTask(t *testing.T) {
	base, _, _ := migratedAPI(t)
	status, body := submit(t, base, `{"type":"chaos.run","payload":{"sleep_ms":5},"priority":"high","timeout_seconds":90}`, "key")
	require.Equal(t, 202, status, body)
	id := decode(t, body).ID

	status, body = fetch(t, base, "/api/v1/tasks/"+id)
	require.Equal(t, 200, status, body)
	var task map[string]any
	require.NoError(t, json.Unmarshal([]byte(body), &task))
	assert.Equal(t, id, task["id"])
	assert.Equal(t, "pending", task["status"])
	assert.Equal(t, "high", task["priority"])
	assert.Equal(t, map[string]any{"sleep_ms": float64(5)}, task["payload"])
	assert.EqualValues(t, 90, task["timeout_seconds"])
	assert.EqualValues(t, 5, task["max_retries"])
	assert.Equal(t, "anonymous", task["client_id"])
	assert.Nil(t, task["result"])
	assert.Nil(t, task["finished_at"])
	assert.NotContains(t, body, "key")
	_, err := time.Parse(time.RFC3339Nano, task["created_at"].(string))
	assert.NoError(t, err)
}

// AC-013-03, AC-013-07
func TestAC_013_03_ListNewestFirst(t *testing.T) {
	base, pool, _ := migratedAPI(t)
	empty := list(t, base, "")
	assert.Equal(t, []string{}, ids(empty))
	assert.Nil(t, empty.NextCursor)
	status, body := fetch(t, base, "/api/v1/tasks")
	assert.Equal(t, 200, status)
	assert.JSONEq(t, `{"items":[],"next_cursor":null}`, body)

	var want []string
	for i := range 55 {
		task := seeded{uuid.NewV7().String(), "chaos.run", "queued", "default", base0.Add(time.Duration(i) * time.Minute)}
		seed(t, pool, task)
		want = append([]string{task.id}, want...)
	}
	page := list(t, base, "")
	assert.Equal(t, want[:50], ids(page))
	assert.NotNil(t, page.NextCursor)
}

// AC-013-04
func TestAC_013_04_Pages(t *testing.T) {
	base, pool, _ := migratedAPI(t)
	// 10 tasks share each of three creation times, so that the id has to break the ties.
	var all []seeded
	for i := range 30 {
		task := seeded{uuid.NewV7().String(), "chaos.run", "queued", "default", base0.Add(time.Duration(i/10) * time.Hour)}
		seed(t, pool, task)
		all = append(all, task)
	}
	slices.SortFunc(all, func(a, b seeded) int {
		if c := b.createdAt.Compare(a.createdAt); c != 0 {
			return c
		}
		return -compareStrings(a.id, b.id)
	})
	var want []string
	for _, task := range all {
		want = append(want, task.id)
	}

	for _, size := range []string{"1", "7", "10", "29", "30", "200"} {
		var got []string
		query := "limit=" + size
		for pages := 0; ; pages++ {
			require.Less(t, pages, 40)
			page := list(t, base, query)
			got = append(got, ids(page)...)
			if page.NextCursor == nil {
				break
			}
			query = "limit=" + size + "&cursor=" + url.QueryEscape(*page.NextCursor)
		}
		assert.Equal(t, want, got, "limit %s", size)
	}
}

func compareStrings(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// AC-013-05
func TestAC_013_05_Filters(t *testing.T) {
	base, pool, _ := migratedAPI(t)
	define := []seeded{
		{uuid.NewV7().String(), "chaos.run", "queued", "high", base0},
		{uuid.NewV7().String(), "chaos.run", "failed", "high", base0.Add(time.Hour)},
		{uuid.NewV7().String(), "other.type", "queued", "low", base0.Add(2 * time.Hour)},
		{uuid.NewV7().String(), "other.type", "failed", "low", base0.Add(3 * time.Hour)},
	}
	for _, task := range define {
		seed(t, pool, task)
	}
	id := func(indexes ...int) []string {
		result := []string{}
		for _, i := range indexes { // newest first
			result = append(result, define[i].id)
		}
		return result
	}
	from, to := base0.Add(time.Hour).Format(time.RFC3339), base0.Add(3*time.Hour).Format(time.RFC3339)
	for query, want := range map[string][]string{
		"":                     id(3, 2, 1, 0),
		"status=queued":        id(2, 0),
		"status=failed":        id(3, 1),
		"type=chaos.run":       id(1, 0),
		"type=nothing":         id(),
		"priority=low":         id(3, 2),
		"created_from=" + from: id(3, 2, 1),
		"created_to=" + to:     id(2, 1, 0),
		"created_from=" + to + "&created_to=" + to:                                                            id(),
		"created_from=" + from + "&created_to=" + to:                                                          id(2, 1),
		"status=queued&type=other.type":                                                                       id(2),
		"status=failed&priority=high&created_from=" + from:                                                    id(1),
		"status=queued&priority=high&type=chaos.run&limit=1":                                                  id(0),
		"status=failed&type=chaos.run&priority=low":                                                           id(),
		"created_from=" + url.QueryEscape(base0.Add(time.Hour).Format("2006-01-02T15:04:05.999999999+00:00")): id(3, 2, 1),
		"unknown=ignored": id(3, 2, 1, 0),
	} {
		assert.Equal(t, want, ids(list(t, base, query)), query)
	}
	status, body := fetch(t, base, "/api/v1/tasks?status=done&created_from=x")
	assert.Equal(t, 422, status, body)
}

// No query turns into an internal error, whatever the text of the filters.
func TestExtremeQueries(t *testing.T) {
	base, _, _ := migratedAPI(t)
	for _, query := range []string{
		"type=%00", "type=%C3%98%00%0Dr", "type=%FF", "type=%ED%A0%80", "status=%00", "priority=%00",
		"created_from=%00", "created_to=0000-01-01T00:00:00Z", "created_from=9999-12-31T23:59:59.999999999-23:59",
		"created_from=1761-08-20T23:15:10Z&limit=2", "limit=%00", "limit=99999999999999999999", "cursor=%00",
		"cursor=" + url.QueryEscape("MDAwMC0wMS0wMVQwMDowMDowMFp8MDAwMDAwMDAtMDAwMC0wMDAwLTAwMDAtMDAwMDAwMDAwMDAw"),
	} {
		status, body := fetch(t, base, "/api/v1/tasks?"+query)
		assert.Less(t, status, 500, "%s: %s", query, body)
	}
	for _, path := range []string{"/%00", "/%FF", "/0000", "/" + uuid.NewV7().String() + "%00"} {
		status, body := fetch(t, base, "/api/v1/tasks"+path)
		assert.Less(t, status, 500, "%s: %s", path, body)
		status, body = fetch(t, base, "/api/v1/tasks"+path+"/executions")
		assert.Less(t, status, 500, "%s: %s", path, body)
	}
}

// AC-013-08
func TestAC_013_08_Executions(t *testing.T) {
	base, pool, _ := migratedAPI(t)
	task := seeded{uuid.NewV7().String(), "chaos.run", "retrying", "default", base0}
	seed(t, pool, task)
	status, body := fetch(t, base, "/api/v1/tasks/"+task.id+"/executions")
	assert.Equal(t, 200, status)
	assert.JSONEq(t, `{"items":[],"next_cursor":null}`, body)

	worker := uuid.NewV7()
	for _, attempt := range []int{3, 1, 2} { // stored out of order
		finished := "null"
		outcome := "null"
		if attempt < 3 {
			finished, outcome = "'2026-12-01 00:00:09+00'", "'retryable_error'"
		}
		_, err := pool.Exec(context.Background(), `insert into executions (id, task_id, attempt_number, worker_id,
			started_at, finished_at, outcome, error) values ($1, $2, $3, $4, '2026-12-01 00:00:01+00', `+finished+`,
			`+outcome+`, case when $3 < 3 then 'boom' end)`, uuid.NewV7(), task.id, attempt, worker)
		require.NoError(t, err)
	}
	other := seeded{uuid.NewV7().String(), "chaos.run", "queued", "default", base0}
	seed(t, pool, other)
	_, err := pool.Exec(context.Background(), `insert into executions (id, task_id, attempt_number, worker_id, started_at)
		values ($1, $2, 1, $3, now())`, uuid.NewV7(), other.id, worker)
	require.NoError(t, err)

	status, body = fetch(t, base, "/api/v1/tasks/"+task.id+"/executions")
	require.Equal(t, 200, status, body)
	var result struct {
		Items []struct {
			AttemptNumber int     `json:"attempt_number"`
			WorkerID      string  `json:"worker_id"`
			StartedAt     string  `json:"started_at"`
			FinishedAt    *string `json:"finished_at"`
			Outcome       *string `json:"outcome"`
			Error         *string `json:"error"`
		} `json:"items"`
		NextCursor *string `json:"next_cursor"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &result))
	require.Len(t, result.Items, 3)
	assert.Nil(t, result.NextCursor)
	for i, item := range result.Items {
		assert.Equal(t, i+1, item.AttemptNumber)
		assert.Equal(t, worker.String(), item.WorkerID)
		assert.Equal(t, "2026-12-01T00:00:01Z", item.StartedAt)
	}
	assert.Equal(t, "boom", *result.Items[0].Error)
	assert.Equal(t, "retryable_error", *result.Items[1].Outcome)
	assert.Equal(t, "2026-12-01T00:00:09Z", *result.Items[1].FinishedAt)
	assert.Nil(t, result.Items[2].FinishedAt)
	assert.Nil(t, result.Items[2].Outcome)
	assert.Nil(t, result.Items[2].Error)

	status, _ = fetch(t, base, "/api/v1/tasks/"+uuid.NewV7().String()+"/executions")
	assert.Equal(t, 404, status)
}
