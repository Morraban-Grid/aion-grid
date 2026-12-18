package config_test

import (
	"log/slog"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/shared/config"
)

func lookup(values map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		value, ok := values[name]
		return value, ok
	}
}

func defaults() config.Config {
	return config.Config{
		QueueWeights:       config.QueueWeights{Critical: 8, High: 4, Default: 2, Low: 1},
		WorkerConcurrency:  10,
		DefaultMaxRetries:  5,
		RetryBase:          2 * time.Second,
		RetryCap:           10 * time.Minute,
		DefaultTimeout:     5 * time.Minute,
		HeartbeatInterval:  10 * time.Second,
		HeartbeatMisses:    3,
		WorkerRetention:    24 * time.Hour,
		ShutdownGrace:      30 * time.Second,
		OutboxPoll:         200 * time.Millisecond,
		OutboxBatch:        100,
		CronPoll:           time.Second,
		EventsQueuePoll:    5 * time.Second,
		SSEHeartbeat:       15 * time.Second,
		SSEMaxClients:      1000,
		GatewayConcurrency: 100,
		IdempotencyTTL:     24 * time.Hour,
		MaxPayload:         256 * 1024,
		MaxResult:          64 * 1024,
		RetentionDays:      30,
		RateLimitClient:    config.RateLimit{RequestsPerSecond: 50, Burst: 100},
		RateLimitUser:      config.RateLimit{RequestsPerSecond: 20, Burst: 40},
		LogLevel:           slog.LevelInfo,
	}
}

// AC-006-01
func TestAC_006_01_Defaults(t *testing.T) {
	got, err := config.Load(lookup(nil))
	require.NoError(t, err)
	assert.Equal(t, defaults(), got)

	// .env.example documents these same defaults, in a format that Load accepts.
	example, err := os.ReadFile("../../../.env.example")
	require.NoError(t, err)
	documented := map[string]string{}
	for _, match := range regexp.MustCompile(`(?m)^# (AION_\w+)= +# default: (.+)$`).FindAllStringSubmatch(string(example), -1) {
		documented[match[1]] = match[2]
	}
	assert.Len(t, documented, 20)
	got, err = config.Load(lookup(documented))
	require.NoError(t, err)
	assert.Equal(t, defaults(), got)
}

// AC-006-02
func TestAC_006_02_Overrides(t *testing.T) {
	got, err := config.Load(lookup(map[string]string{
		"AION_QUEUE_WEIGHTS":       "9,5,3,2",
		"AION_WORKER_CONCURRENCY":  "4",
		"AION_DEFAULT_MAX_RETRIES": "7",
		"AION_RETRY_BASE":          "1s",
		"AION_RETRY_CAP":           "1m",
		"AION_DEFAULT_TIMEOUT":     "90s",
		"AION_HEARTBEAT_INTERVAL":  "5s",
		"AION_HEARTBEAT_MISSES":    "2",
		"AION_CRON_POLL":           "3s",
		"AION_EVENTS_QUEUE_POLL":   "2s",
		"AION_SSE_HEARTBEAT":       "3s",
		"AION_SSE_MAX_CLIENTS":     "7",
		"AION_GATEWAY_CONCURRENCY": "12",
		"AION_WORKER_RETENTION":    "12h",
		"AION_SHUTDOWN_GRACE":      "20s",
		"AION_OUTBOX_POLL":         "50ms",
		"AION_OUTBOX_BATCH":        "10",
		"AION_IDEMPOTENCY_TTL":     "1h",
		"AION_MAX_PAYLOAD":         "1MiB",
		"AION_MAX_RESULT":          "32KiB",
		"AION_RETENTION_DAYS":      "7",
		"AION_RATE_LIMIT_CLIENT":   "5:9",
		"AION_LOG_LEVEL":           "debug",
	}))
	require.NoError(t, err)
	assert.Equal(t, config.Config{
		QueueWeights:      config.QueueWeights{Critical: 9, High: 5, Default: 3, Low: 2},
		WorkerConcurrency: 4, DefaultMaxRetries: 7,
		RetryBase: time.Second, RetryCap: time.Minute, DefaultTimeout: 90 * time.Second,
		HeartbeatInterval: 5 * time.Second, HeartbeatMisses: 2, WorkerRetention: 12 * time.Hour, ShutdownGrace: 20 * time.Second,
		OutboxPoll: 50 * time.Millisecond, OutboxBatch: 10, CronPoll: 3 * time.Second, EventsQueuePoll: 2 * time.Second, SSEHeartbeat: 3 * time.Second, SSEMaxClients: 7, GatewayConcurrency: 12, IdempotencyTTL: time.Hour,
		MaxPayload: 1024 * 1024, MaxResult: 32 * 1024, RetentionDays: 7,
		RateLimitClient: config.RateLimit{RequestsPerSecond: 5, Burst: 9},
		RateLimitUser:   config.RateLimit{RequestsPerSecond: 20, Burst: 40},
		LogLevel:        slog.LevelDebug,
	}, got)

	got, err = config.Load(lookup(map[string]string{"AION_RETRY_BASE": "", "AION_LOG_LEVEL": ""}))
	require.NoError(t, err)
	assert.Equal(t, defaults(), got)
}

// AC-006-03
func TestAC_006_03_InvalidValues(t *testing.T) {
	invalid := map[string][]string{
		"AION_QUEUE_WEIGHTS":      {"8,4,2", "8,4,2,0", "a,b,c,d"},
		"AION_WORKER_CONCURRENCY": {"0", "-1", "ten"},
		"AION_RETRY_BASE":         {"2 s", "0s", "-1s", "5"},
		"AION_WORKER_RETENTION":   {"0s", "-1h", "a day"}, // AC-029-11
		"AION_CRON_POLL":          {"0s", "-1s", "fast"},  // AC-031-15
		"AION_EVENTS_QUEUE_POLL":  {"0s", "-1s", "fast"},  // AC-034-04
		"AION_SSE_HEARTBEAT":      {"0s", "-1s", "fast"},  // AC-034-07
		"AION_SSE_MAX_CLIENTS":    {"0", "-1", "many"},    // AC-034-10
		"AION_HEARTBEAT_INTERVAL": {"0s", "ten"},          // AC-029-11
		"AION_HEARTBEAT_MISSES":   {"0", "-3"},            // AC-029-11
		"AION_MAX_PAYLOAD":        {"256", "0KiB", "1GiB", "-1KiB", "9223372036854775807MiB"},
		"AION_RATE_LIMIT_CLIENT":  {"50", "50:0", "0:100", "a:b"},
		"AION_LOG_LEVEL":          {"verbose"},
	}
	for name, values := range invalid {
		for _, value := range values {
			_, err := config.Load(lookup(map[string]string{name: value}))
			if assert.Error(t, err, "%s=%q", name, value) {
				assert.Contains(t, err.Error(), name)
				assert.Contains(t, err.Error(), "expected")
			}
		}
	}

	_, err := config.Load(lookup(map[string]string{"AION_OUTBOX_BATCH": "x", "AION_OUTBOX_POLL": "y"}))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "AION_OUTBOX_BATCH")
	assert.Contains(t, err.Error(), "AION_OUTBOX_POLL")

	_, err = config.Load(lookup(map[string]string{"AION_RETRY_BASE": "1m", "AION_RETRY_CAP": "1s"}))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "AION_RETRY_CAP")
}

// AC-031-15
func TestAC_031_15_CronPoll(t *testing.T) {
	got, err := config.Load(lookup(nil))
	require.NoError(t, err)
	assert.Equal(t, time.Second, got.CronPoll)
	got, err = config.Load(lookup(map[string]string{"AION_CRON_POLL": "250ms"}))
	require.NoError(t, err)
	assert.Equal(t, 250*time.Millisecond, got.CronPoll)
	for _, value := range []string{"0s", "-1s", "fast", "5"} {
		_, err = config.Load(lookup(map[string]string{"AION_CRON_POLL": value}))
		if assert.Error(t, err, value) {
			assert.Contains(t, err.Error(), "AION_CRON_POLL")
		}
	}
}

// AC-036-01
func TestAC_036_01_GatewayConcurrency(t *testing.T) {
	got, err := config.Load(lookup(nil))
	require.NoError(t, err)
	assert.Equal(t, 100, got.GatewayConcurrency)
	got, err = config.Load(lookup(map[string]string{"AION_GATEWAY_CONCURRENCY": "7"}))
	require.NoError(t, err)
	assert.Equal(t, 7, got.GatewayConcurrency)
	for _, value := range []string{"0", "-1", "many"} {
		_, err = config.Load(lookup(map[string]string{"AION_GATEWAY_CONCURRENCY": value}))
		if assert.Error(t, err, value) {
			assert.Contains(t, err.Error(), "AION_GATEWAY_CONCURRENCY")
		}
	}
}
