package main

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// AC-008-07
func TestAC_008_07_Failures(t *testing.T) {
	cases := map[string]struct {
		args  []string
		url   string
		code  int
		names string
	}{
		"no action":      {[]string{"migrate"}, "postgres://u:s3cr3t@127.0.0.1:1/aion", 2, "up|down|status"},
		"unknown action": {[]string{"migrate", "reset"}, "postgres://u:s3cr3t@127.0.0.1:1/aion", 2, "up|down|status"},
		"extra argument": {[]string{"migrate", "up", "now"}, "postgres://u:s3cr3t@127.0.0.1:1/aion", 2, "up|down|status"},
		"no database":    {[]string{"migrate", "up"}, "", 1, "AION_DATABASE_URL"},
		"bad database":   {[]string{"migrate", "up"}, "postgres://u:s3cr3t@[bad", 1, "AION_DATABASE_URL"},
		"unreachable": {
			[]string{"migrate", "status"}, "postgres://u:s3cr3t@127.0.0.1:1/aion?sslmode=disable",
			1, "cannot connect",
		},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			code := run(ctx, test.args, lookup(map[string]string{"AION_DATABASE_URL": test.url}), &stdout, &stderr)
			assert.Equal(t, test.code, code)
			assert.Contains(t, stderr.String(), test.names)
			assert.NotContains(t, stdout.String()+stderr.String(), "s3cr3t")
		})
	}
}
