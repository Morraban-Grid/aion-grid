//go:build integration

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

type dlqSeed struct {
	Type, Payload, LastError string
	MaxRetries, Attempts     int
	CreatedAt                time.Time
}

// dlqTask stores a task that ended in the given status, without outbox event.
func (r relayRig) dlqTask(t *testing.T, status string, mutate func(*dlqSeed)) kernel.ID {
	t.Helper()
	seed := dlqSeed{Type: "chaos.run", Payload: `{}`, LastError: "boom", MaxRetries: 1, Attempts: 2, CreatedAt: time.Now().UTC().Add(-time.Hour)}
	if mutate != nil {
		mutate(&seed)
	}
	id := kernel.UUIDv7Generator{}.NewID()
	_, err := r.pool.Exec(context.Background(), `insert into tasks (id, type, priority, status, payload, timeout_seconds,
		max_retries, attempt_count, last_error, client_id, created_at, updated_at, finished_at)
		values ($1, $2, 'default', $3, $4::jsonb, 30, $5, $6, $7, 'client-a', $8, $8, $8)`,
		id, seed.Type, status, seed.Payload, seed.MaxRetries, seed.Attempts, seed.LastError, seed.CreatedAt)
	require.NoError(t, err)
	for attempt := 1; attempt <= seed.Attempts; attempt++ {
		_, err = r.pool.Exec(context.Background(), `insert into executions (id, task_id, attempt_number, worker_id, started_at,
			finished_at, outcome, error) values ($1, $2, $3, $4, $5, $5, 'retryable_error', 'boom')`,
			kernel.UUIDv7Generator{}.NewID(), id, attempt, kernel.UUIDv7Generator{}.NewID(), seed.CreatedAt)
		require.NoError(t, err)
	}
	return id
}

type dlqAnswer struct {
	Done    []string `json:"done"`
	Skipped []struct {
		ID     string `json:"id"`
		Reason string `json:"reason"`
	} `json:"skipped"`
	Remaining int `json:"remaining"`
}

func retryCall(t testing.TB, base, action, body string) (int, dlqAnswer, string) {
	t.Helper()
	status, text := dlqCall(t, http.MethodPost, base, "/dlq/"+action, "dlq:write", body)
	var answer dlqAnswer
	if status == 200 {
		require.NoError(t, json.Unmarshal([]byte(text), &answer), text)
	}
	return status, answer, text
}

func idsBody(ids ...kernel.ID) string {
	list := make([]string, len(ids))
	for i, id := range ids {
		list[i] = `"` + id.String() + `"`
	}
	return `{"ids":[` + strings.Join(list, ",") + `]}`
}

func (r relayRig) audits(t *testing.T, action string) int {
	t.Helper()
	return r.count(t, `select count(*) from audit_log where action = $1 and actor = $2`, action, testClient)
}

// AC-027-01, AC-027-02
func TestAC_027_01_02_ListTheDLQ(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	base := time.Now().UTC().Add(-3 * time.Hour)
	oldest := rig.dlqTask(t, "dead", func(s *dlqSeed) { s.CreatedAt = base })
	mail := rig.dlqTask(t, "failed", func(s *dlqSeed) { s.CreatedAt = base.Add(time.Minute); s.Type = "email.send" })
	newest := rig.dlqTask(t, "dead", func(s *dlqSeed) { s.CreatedAt = base.Add(2 * time.Minute) })
	rig.dlqTask(t, "succeeded", nil)
	rig.dlqTask(t, "retrying", nil)
	rig.dlqTask(t, "cancelled", nil)

	read := func(query string) listed {
		status, body := dlqCall(t, http.MethodGet, api, "/dlq"+query, "dlq:read", "")
		require.Equal(t, 200, status, body)
		assert.NotContains(t, body, `"payload"`)
		var page listed
		require.NoError(t, json.Unmarshal([]byte(body), &page))
		return page
	}
	identifiers := func(page listed) []string {
		var out []string
		for _, item := range page.Items {
			out = append(out, item.ID)
		}
		return out
	}
	page := read("")
	assert.Equal(t, []string{newest.String(), mail.String(), oldest.String()}, identifiers(page), "only failed and dead, newest first")
	assert.Nil(t, page.NextCursor)
	_, body := dlqCall(t, http.MethodGet, api, "/dlq", "dlq:read", "")
	assert.Contains(t, body, `"last_error":"boom"`)

	var followed []string
	query := "?limit=1"
	for range 5 {
		page = read(query)
		followed = append(followed, identifiers(page)...)
		if page.NextCursor == nil {
			break
		}
		query = "?limit=1&cursor=" + *page.NextCursor
	}
	assert.Equal(t, []string{newest.String(), mail.String(), oldest.String()}, followed)

	assert.Equal(t, []string{newest.String(), oldest.String()}, identifiers(read("?status=dead")))
	assert.Equal(t, []string{mail.String()}, identifiers(read("?status=failed")))
	assert.Equal(t, []string{mail.String()}, identifiers(read("?type=email.send")))
	from, to := base.Add(30*time.Second).Format(time.RFC3339), base.Add(2*time.Minute).Format(time.RFC3339)
	assert.Equal(t, []string{mail.String()}, identifiers(read("?created_from="+from+"&created_to="+to)))
	assert.Empty(t, read("?type=nothing").Items)

	for _, query := range []string{"?status=succeeded", "?status=bogus", "?created_from=yesterday", "?limit=0", "?limit=201", "?cursor=zzz"} {
		status, body := dlqCall(t, http.MethodGet, api, "/dlq"+query, "dlq:read", "")
		assert.Equal(t, 422, status, query)
		assert.Contains(t, body, "urn:aion:problem:invalid_input", query)
	}
}

// AC-027-03, AC-027-04, AC-027-10
func TestAC_027_03_04_RetryRunsTheTaskAgain(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	startRole(t, "scheduler", rig.values(nil))
	quickWorker(t, rig, nil)

	succeeds := rig.dlqTask(t, "dead", nil)
	alwaysFails := rig.dlqTask(t, "failed", func(s *dlqSeed) { s.Payload = `{"fail_times":100}`; s.MaxRetries = 1 })

	status, answer, body := retryCall(t, api, "retry", idsBody(succeeds, alwaysFails))
	require.Equal(t, 200, status, body)
	assert.ElementsMatch(t, []string{succeeds.String(), alwaysFails.String()}, answer.Done)
	assert.Empty(t, answer.Skipped)

	rig.waitFor(t, succeeds, "succeeded")
	assert.Equal(t, "1:retryable_error 2:retryable_error 3:succeeded", rig.executions(t, succeeds), "the old attempts stay")
	assert.Equal(t, 1, rig.attemptCount(t, succeeds), "it counts from its first attempt again")

	rig.waitFor(t, alwaysFails, "dead")
	assert.Equal(t, "1:retryable_error 2:retryable_error 3:retryable_error 4:retryable_error", rig.executions(t, alwaysFails),
		"it had all its retries again")
	assert.Equal(t, 2, rig.attemptCount(t, alwaysFails))
	rig.gone(t, "go.default", succeeds)

	assert.Equal(t, 2, rig.audits(t, "dlq_retry"))
	assert.Equal(t, 2, rig.count(t, `select count(*) from outbox_events where published_at is not null`))
	assert.Equal(t, 1, rig.count(t, `select count(*) from audit_log where entity_id = $1 and action = 'dlq_retry'
		and from_state = 'dead' and to_state = 'queued'`, succeeds.String()))
}

// AC-027-05, AC-027-10
func TestAC_027_05_DiscardCancelsTheTask(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	dead := rig.dlqTask(t, "dead", nil)
	failed := rig.dlqTask(t, "failed", nil)
	untouched := rig.dlqTask(t, "succeeded", nil)

	status, answer, body := retryCall(t, api, "discard", idsBody(dead, failed, untouched))
	require.Equal(t, 200, status, body)
	assert.ElementsMatch(t, []string{dead.String(), failed.String()}, answer.Done)
	require.Len(t, answer.Skipped, 1)
	assert.Equal(t, "not_in_dlq", answer.Skipped[0].Reason)

	assert.Equal(t, "cancelled", rig.status(t, dead))
	assert.Equal(t, "cancelled", rig.status(t, failed))
	assert.Equal(t, "succeeded", rig.status(t, untouched))
	assert.Zero(t, rig.count(t, `select count(*) from outbox_events`), "nothing is published")
	assert.Equal(t, 2, rig.audits(t, "dlq_discard"))
	assert.NotEmpty(t, rig.text(t, `select finished_at::text from tasks where id = $1`, dead))

	status, _ = dlqCall(t, http.MethodPost, api, "/tasks/"+dead.String()+"/cancel", "tasks:write", "")
	assert.NotEqual(t, 200, status, "a discarded task is not in the DLQ any more")
	status, body = dlqCall(t, http.MethodGet, api, "/dlq", "dlq:read", "")
	require.Equal(t, 200, status)
	assert.NotContains(t, body, dead.String())
}

// AC-027-06
func TestAC_027_06_AFilterChangesAtMost500Tasks(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	_, err := rig.pool.Exec(context.Background(), `insert into tasks (id, type, priority, status, payload, timeout_seconds,
		max_retries, attempt_count, last_error, client_id, created_at, updated_at, finished_at)
		select uuidv7(), 'chaos.run', 'default', 'dead', '{}', 30, 1, 2, 'boom', 'client-a',
		       now() - interval '2 hours' + n * interval '1 second', now(), now()
		from generate_series(1, 520) n`)
	require.NoError(t, err)
	other := rig.dlqTask(t, "dead", func(s *dlqSeed) { s.Type = "email.send" })

	status, first, body := retryCall(t, api, "discard", `{"filter":{"type":"chaos.run"}}`)
	require.Equal(t, 200, status, body)
	assert.Len(t, first.Done, 500)
	assert.Equal(t, 20, first.Remaining)
	assert.Equal(t, 500, rig.count(t, `select count(*) from tasks where status = 'cancelled'`))
	assert.Zero(t, rig.count(t, `select count(*) from tasks where status = 'cancelled' and created_at > now() - interval '2 hours'
		+ 500 * interval '1 second' + interval '1 second'`), "the oldest first")

	status, second, body := retryCall(t, api, "discard", `{"filter":{"type":"chaos.run"}}`)
	require.Equal(t, 200, status, body)
	assert.Len(t, second.Done, 20)
	assert.Zero(t, second.Remaining)
	assert.Equal(t, "dead", rig.status(t, other), "another type")

	status, rest, body := retryCall(t, api, "discard", `{"filter":{}}`)
	require.Equal(t, 200, status, body)
	assert.Equal(t, []string{other.String()}, rest.Done, "an empty filter is the whole DLQ")
}

// AC-027-07
func TestAC_027_07_WhatIsNotInTheDLQIsSkipped(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	dead := rig.dlqTask(t, "dead", nil)
	running := rig.dlqTask(t, "running", nil)
	missing := uuid.New().String()
	body := `{"ids":["` + dead.String() + `","` + running.String() + `","` + missing + `","nope","` + dead.String() + `"]}`

	status, answer, text := retryCall(t, api, "retry", body)
	require.Equal(t, 200, status, text)
	assert.Equal(t, []string{dead.String()}, answer.Done)
	reasons := map[string]string{}
	for _, skipped := range answer.Skipped {
		reasons[skipped.ID] = skipped.Reason
	}
	assert.Equal(t, map[string]string{running.String(): "not_in_dlq", missing: "not_found", "nope": "not_found"}, reasons)

	status, again, text := retryCall(t, api, "retry", body)
	require.Equal(t, 200, status, text)
	assert.Empty(t, again.Done)
	assert.Len(t, again.Skipped, 4)
	assert.Equal(t, 1, rig.audits(t, "dlq_retry"))
}

// AC-027-08
func TestAC_027_08_InvalidSelectionsAnswer422(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	dead := rig.dlqTask(t, "dead", nil)
	many := make([]string, 501)
	for i := range many {
		many[i] = `"` + uuid.New().String() + `"`
	}
	for name, body := range map[string]string{
		"both":         `{"ids":["` + dead.String() + `"],"filter":{}}`,
		"neither":      `{}`,
		"no ids":       `{"ids":[]}`,
		"null id":      `{"ids":[null]}`,
		"empty id":     `{"ids":["` + dead.String() + `",""]}`,
		"too many ids": `{"ids":[` + strings.Join(many, ",") + `]}`,
		"wrong status": `{"filter":{"status":"succeeded"}}`,
		"wrong time":   `{"filter":{"created_from":"yesterday"}}`,
	} {
		for _, action := range []string{"retry", "discard"} {
			status, _, text := retryCall(t, api, action, body)
			assert.Equal(t, 422, status, name+" "+action+" "+text)
			assert.Contains(t, text, "urn:aion:problem:invalid_input", name+" "+action)
		}
	}
	for _, action := range []string{"retry", "discard"} {
		status, _, text := retryCall(t, api, action, `[`)
		assert.Equal(t, 400, status, "a body that is not JSON is unreadable, as in the rest of the API: "+text)
		assert.Contains(t, text, "urn:aion:problem:bad_request")
	}
	assert.Equal(t, "dead", rig.status(t, dead))
	assert.Zero(t, rig.count(t, `select count(*) from audit_log`))
}

// AC-027-09
func TestAC_027_09_TwoAdminsAtOnceChangeEachTaskOnce(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	var all []kernel.ID
	for range 40 {
		all = append(all, rig.dlqTask(t, "dead", func(s *dlqSeed) { s.Attempts = 0 }))
	}
	body := idsBody(all...)

	answers := make([]dlqAnswer, 2)
	var wait sync.WaitGroup
	for i := range answers {
		wait.Add(1)
		go func() {
			defer wait.Done()
			status, answer, text := retryCall(t, api, "retry", body)
			assert.Equal(t, 200, status, text)
			answers[i] = answer
		}()
	}
	wait.Wait()

	changed := map[string]int{}
	for _, answer := range answers {
		for _, id := range answer.Done {
			changed[id]++
		}
		for _, skipped := range answer.Skipped {
			assert.Equal(t, "not_in_dlq", skipped.Reason)
		}
	}
	assert.Len(t, changed, 40)
	for id, times := range changed {
		assert.Equal(t, 1, times, id)
	}
	assert.Equal(t, 40, rig.audits(t, "dlq_retry"))
	assert.Equal(t, 40, rig.count(t, `select count(*) from outbox_events`), "one event per task")
}
