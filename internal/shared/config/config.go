package config

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"time"
)

// Config holds the settings of §12 and the log level. Value formats are defined in ADR-0077.
type Config struct {
	QueueWeights      QueueWeights
	WorkerConcurrency int
	DefaultMaxRetries int
	RetryBase         time.Duration
	RetryCap          time.Duration
	DefaultTimeout    time.Duration
	HeartbeatInterval time.Duration
	HeartbeatMisses   int
	WorkerRetention   time.Duration
	ShutdownGrace     time.Duration
	OutboxPoll        time.Duration
	CronPoll          time.Duration
	// EventsQueuePoll is how often the scheduler publishes the queues that changed (ADR-0123).
	EventsQueuePoll time.Duration
	// SSEHeartbeat is the silence after which a stream sends a comment, and SSEMaxClients the open streams of an API.
	SSEHeartbeat  time.Duration
	SSEMaxClients int
	// GatewayConcurrency is how many jobs the gateway may hold at once (ADR-0128).
	GatewayConcurrency int
	OutboxBatch        int
	IdempotencyTTL     time.Duration
	MaxPayload         int64 // bytes
	MaxResult          int64 // bytes
	RetentionDays      int
	RateLimitClient    RateLimit
	RateLimitUser      RateLimit
	LogLevel           slog.Level
}

// QueueWeights are the weights of the four priority queues.
type QueueWeights struct {
	Critical, High, Default, Low int
}

// RateLimit is a request rate with a burst allowance.
type RateLimit struct {
	RequestsPerSecond, Burst int
}

// Load reads the configuration. lookup is normally os.LookupEnv. An unset or empty variable takes
// its default. The returned error names every invalid variable.
func Load(lookup func(string) (string, bool)) (Config, error) {
	l := &loader{lookup: lookup}
	cfg := Config{
		QueueWeights:       read(l, "AION_QUEUE_WEIGHTS", "8,4,2,1", parseWeights),
		WorkerConcurrency:  read(l, "AION_WORKER_CONCURRENCY", "10", parseCount),
		DefaultMaxRetries:  read(l, "AION_DEFAULT_MAX_RETRIES", "5", parseCount),
		RetryBase:          read(l, "AION_RETRY_BASE", "2s", parseDuration),
		RetryCap:           read(l, "AION_RETRY_CAP", "10m", parseDuration),
		DefaultTimeout:     read(l, "AION_DEFAULT_TIMEOUT", "5m", parseDuration),
		HeartbeatInterval:  read(l, "AION_HEARTBEAT_INTERVAL", "10s", parseDuration),
		HeartbeatMisses:    read(l, "AION_HEARTBEAT_MISSES", "3", parseCount),
		WorkerRetention:    read(l, "AION_WORKER_RETENTION", "24h", parseDuration),
		ShutdownGrace:      read(l, "AION_SHUTDOWN_GRACE", "30s", parseDuration),
		OutboxPoll:         read(l, "AION_OUTBOX_POLL", "200ms", parseDuration),
		CronPoll:           read(l, "AION_CRON_POLL", "1s", parseDuration),
		EventsQueuePoll:    read(l, "AION_EVENTS_QUEUE_POLL", "5s", parseDuration),
		SSEHeartbeat:       read(l, "AION_SSE_HEARTBEAT", "15s", parseDuration),
		SSEMaxClients:      read(l, "AION_SSE_MAX_CLIENTS", "1000", parseCount),
		GatewayConcurrency: read(l, "AION_GATEWAY_CONCURRENCY", "100", parseCount),
		OutboxBatch:        read(l, "AION_OUTBOX_BATCH", "100", parseCount),
		IdempotencyTTL:     read(l, "AION_IDEMPOTENCY_TTL", "24h", parseDuration),
		MaxPayload:         read(l, "AION_MAX_PAYLOAD", "256KiB", parseSize),
		MaxResult:          read(l, "AION_MAX_RESULT", "64KiB", parseSize),
		RetentionDays:      read(l, "AION_RETENTION_DAYS", "30", parseCount),
		RateLimitClient:    read(l, "AION_RATE_LIMIT_CLIENT", "50:100", parseRateLimit),
		RateLimitUser:      read(l, "AION_RATE_LIMIT_USER", "20:40", parseRateLimit),
		LogLevel:           read(l, "AION_LOG_LEVEL", "info", parseLevel),
	}
	// A zero value means the variable was already reported as invalid.
	if cfg.RetryBase > 0 && cfg.RetryCap > 0 && cfg.RetryCap < cfg.RetryBase {
		l.errs = append(l.errs, errors.New("AION_RETRY_CAP: expected a value not below AION_RETRY_BASE"))
	}
	if err := errors.Join(l.errs...); err != nil {
		return Config{}, fmt.Errorf("invalid configuration:\n%w", err)
	}
	return cfg, nil
}

type loader struct {
	lookup func(string) (string, bool)
	errs   []error
}

// read parses one variable. A parser's error says what was expected; the value is not repeated,
// so that a secret can never be printed.
func read[T any](l *loader, name, fallback string, parse func(string) (T, error)) T {
	value, ok := l.lookup(name)
	if !ok || value == "" {
		value = fallback
	}
	parsed, err := parse(value)
	if err != nil {
		l.errs = append(l.errs, fmt.Errorf("%s: %w", name, err))
		var zero T
		return zero
	}
	return parsed
}

func parseCount(value string) (int, error) {
	n, err := strconv.Atoi(value)
	if err != nil || n <= 0 {
		return 0, errors.New("expected a positive whole number")
	}
	return n, nil
}

func parseDuration(value string) (time.Duration, error) {
	d, err := time.ParseDuration(value)
	if err != nil || d <= 0 {
		return 0, errors.New("expected a positive duration such as 200ms, 10s, 5m or 24h")
	}
	return d, nil
}

func parseSize(value string) (int64, error) {
	for suffix, unit := range map[string]int64{"KiB": 1 << 10, "MiB": 1 << 20} {
		if number, found := strings.CutSuffix(value, suffix); found {
			n, err := strconv.ParseInt(number, 10, 64)
			if err == nil && n > 0 && n <= math.MaxInt64/unit {
				return n * unit, nil
			}
		}
	}
	return 0, errors.New("expected a positive size such as 256KiB or 1MiB")
}

func parseCounts(value, separator string, want int) ([]int, bool) {
	parts := strings.Split(value, separator)
	if len(parts) != want {
		return nil, false
	}
	numbers := make([]int, want)
	for i, part := range parts {
		n, err := parseCount(part)
		if err != nil {
			return nil, false
		}
		numbers[i] = n
	}
	return numbers, true
}

func parseWeights(value string) (QueueWeights, error) {
	n, ok := parseCounts(value, ",", 4)
	if !ok {
		return QueueWeights{}, errors.New("expected four positive weights: critical,high,default,low")
	}
	return QueueWeights{Critical: n[0], High: n[1], Default: n[2], Low: n[3]}, nil
}

func parseRateLimit(value string) (RateLimit, error) {
	n, ok := parseCounts(value, ":", 2)
	if !ok {
		return RateLimit{}, errors.New("expected requests_per_second:burst, such as 50:100")
	}
	return RateLimit{RequestsPerSecond: n[0], Burst: n[1]}, nil
}

func parseLevel(value string) (slog.Level, error) {
	levels := map[string]slog.Level{
		"debug": slog.LevelDebug, "info": slog.LevelInfo, "warn": slog.LevelWarn, "error": slog.LevelError,
	}
	level, ok := levels[value]
	if !ok {
		return 0, errors.New("expected debug, info, warn or error")
	}
	return level, nil
}
