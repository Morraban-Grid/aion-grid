package asynqadapter_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	asynqadapter "github.com/Morraban-Grid/aion-grid/internal/execution/adapters/asynq"
)

// AC-017-11
func TestAC_017_11_Envelope(t *testing.T) {
	large := `{"text":"` + strings.Repeat("ñ", 100_000) + `"}`
	for _, payload := range []string{`{"sleep_ms":1}`, `{"text":"héllo 世界 \u0000 \"quoted\""}`, `{}`, `[1, 2 ,3]`, large} {
		data, err := asynqadapter.Encode([]byte(payload), "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01")
		require.NoError(t, err)
		got, trace, err := asynqadapter.Decode(data)
		require.NoError(t, err)
		assert.Equal(t, payload, string(got), "the payload comes back byte for byte")
		assert.Equal(t, "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01", trace)
	}

	data, err := asynqadapter.Encode([]byte(`{}`), "")
	require.NoError(t, err)
	_, trace, err := asynqadapter.Decode(data)
	require.NoError(t, err)
	assert.Empty(t, trace, "a task without trace is allowed")

	for name, bad := range map[string]string{
		"empty":            ``,
		"not json":         `not json`,
		"not an object":    `[1]`,
		"no version":       `{"payload":{}}`,
		"another version":  `{"v":2,"payload":{},"trace":""}`,
		"version zero":     `{"v":0,"payload":{},"trace":""}`,
		"no payload":       `{"v":1,"trace":""}`,
		"null payload":     `{"v":1,"payload":null}`,
		"truncated":        `{"v":1,"payload":{"a":`,
		"trailing garbage": `{"v":1,"payload":{}} x`,
	} {
		_, _, err := asynqadapter.Decode([]byte(bad))
		assert.Error(t, err, name)
	}

	_, err = asynqadapter.Encode(nil, "")
	assert.Error(t, err, "an empty payload is not a task")
	_, err = asynqadapter.Encode([]byte(`not json`), "")
	assert.Error(t, err, "the payload has to be JSON")
}
