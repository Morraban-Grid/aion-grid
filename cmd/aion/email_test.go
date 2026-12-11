package main

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

// AC-022-09
func TestAC_022_09_WorkerRefusesWrongMailSettings(t *testing.T) {
	for _, name := range []string{"AION_SMTP_ADDR", "AION_SMTP_FROM"} {
		stderr := &syncBuffer{}
		code := run(context.Background(), []string{"worker"}, lookup(settings(map[string]string{name: "wrong"})), &syncBuffer{}, stderr)
		assert.Equal(t, 1, code, name)
		assert.Contains(t, stderr.String(), name)
	}
}
