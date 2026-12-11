package main

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The names of the settings of the storage, as constants so that they are not taken for secrets.
const (
	endpointName = "AION_S3_ENDPOINT"
	accessName   = "AION_S3_ACCESS_KEY"
	secretName   = "AION_S3_SECRET_KEY"
)

var storageSettings = []string{endpointName, accessName, secretName, "AION_S3_BUCKET", "AION_MAX_FILE"}

// AC-023-09
func TestAC_023_09_WorkerNeedsTheStorage(t *testing.T) {
	missing := settings(nil)
	for _, name := range storageSettings {
		delete(missing, name)
	}
	stderr := &syncBuffer{}
	code := run(context.Background(), []string{"worker"}, lookup(missing), &syncBuffer{}, stderr)
	assert.Equal(t, 1, code)
	for _, name := range []string{endpointName, accessName, secretName} {
		assert.Contains(t, stderr.String(), name)
	}

	for name, wrong := range map[string]string{"AION_S3_ENDPOINT": "not a url", "AION_MAX_FILE": "lots", "AION_S3_BUCKET": ""} {
		stderr := &syncBuffer{}
		code := run(context.Background(), []string{"worker"}, lookup(settings(map[string]string{name: wrong})), &syncBuffer{}, stderr)
		assert.Equal(t, 1, code, name)
		assert.Contains(t, stderr.String(), name)
	}
}

// AC-023-09
func TestAC_023_09_OtherRolesDoNotNeedTheStorage(t *testing.T) {
	missing := settings(nil)
	for _, name := range storageSettings {
		delete(missing, name)
	}
	for _, role := range roles {
		if role == "worker" {
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		var stdout, stderr syncBuffer
		code := make(chan int, 1)
		go func() { code <- run(ctx, []string{role}, lookup(missing), &stdout, &stderr) }()
		address(t, &stdout)
		cancel()
		require.Equal(t, 0, <-code, role+": "+stderr.String())
	}
}
