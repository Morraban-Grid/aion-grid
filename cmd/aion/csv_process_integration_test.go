//go:build integration

package main

import (
	"context"
	"io"
	"strings"
	"testing"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/execution"
	s3adapter "github.com/Morraban-Grid/aion-grid/internal/execution/adapters/s3"
)

// AC-038-01, AC-038-13, AC-038-14
func TestAC_038_13_ACSVIsProcessedFromTheAPIToTheStorage(t *testing.T) {
	endpoint := seaweed(t)
	rig := newRelayRig(t)
	values := rig.values(storageSettingsFor(endpoint, nil))
	api, apiLogs := startAPI(t, values)
	startRole(t, "scheduler", values)
	_, _, addr := startGateway(t, rig, map[string]string{"AION_HEARTBEAT_INTERVAL": "1s", "AION_HEARTBEAT_MISSES": "5"})
	id := uuid.New()
	python := startPython(t, addr, id, "AION_HANDLER_MODULES=aion_worker.handlers", endpointName+"="+endpoint,
		accessName+"="+reportAccessKey, secretName+"="+reportSecretKey)
	rig.waitWorker(t, id, "active")

	storage, err := s3adapter.New(s3adapter.Options{Endpoint: endpoint, AccessKey: reportAccessKey,
		SecretKey: reportSecretKey, Bucket: reportBucket, MaxFile: 1 << 20})
	require.NoError(t, err)
	upload := func(content string) string {
		reference, err := storage.Put(context.Background(), execution.File{
			TaskID: uuid.New(), Name: "private-name.csv", Size: int64(len(content)), Content: strings.NewReader(content),
		})
		require.NoError(t, err)
		return reference
	}
	run := func(input, key, status string) uuid.UUID {
		code, body := submit(t, api, `{"type":"csv.process","payload":{"input":"`+input+`",
			"columns":[{"name":"city","type":"string","required":true},{"name":"amount","type":"int"}],
			"group_by":["city"],"aggregations":[{"op":"count","as":"rows"},{"op":"sum","column":"amount","as":"total"}]}}`, key)
		require.Equal(t, 202, code, body)
		task, err := uuid.Parse(decode(t, body).ID)
		require.NoError(t, err)
		rig.waitFor(t, task, status)
		return task
	}

	_, body := fetch(t, api, "/api/v1/task-types")
	assert.Contains(t, body, `"csv.process"`)

	good := run(upload("city,amount\nsecretville,2\nother,5\nsecretville,4\n"), "good", "succeeded")
	reference := "s3://" + reportBucket + "/" + good.String() + "/result.csv"
	assert.JSONEq(t, `{"file":"`+reference+`","rows_read":3,"rows_valid":3,"rows_invalid":0,"invalid_lines":[],"output_rows":2}`,
		rig.result(t, good))
	object, err := storage.Get(context.Background(), reference)
	require.NoError(t, err)
	defer func() { _ = object.Content.Close() }()
	content, err := io.ReadAll(object.Content)
	require.NoError(t, err)
	assert.Equal(t, "city,rows,total\r\nother,1,5\r\nsecretville,2,6\r\n", string(content))
	assert.Equal(t, "text/csv", object.ContentType)

	bad := run(upload("city,amount\nsecretville,notanumber\n"), "bad", "failed")
	assert.Equal(t, "1:permanent_error", rig.executions(t, bad))
	assert.Equal(t, "line 2, column amount: the value is not a valid int", rig.lastError(t, bad))

	missing := run("s3://"+reportBucket+"/nothing/private-name.csv", "missing", "failed")
	assert.Equal(t, "1:permanent_error", rig.executions(t, missing))
	assert.Equal(t, "input: the object does not exist", rig.lastError(t, missing))

	assert.Equal(t, 0, python.stop(t), python.logs.String())
	assert.Contains(t, python.logs.String(), "csv processed")
	for _, hidden := range []string{"secretville", "notanumber", "private-name", reportSecretKey} {
		assert.NotContains(t, python.logs.String(), hidden)
		assert.NotContains(t, apiLogs.String(), hidden)
	}
}
