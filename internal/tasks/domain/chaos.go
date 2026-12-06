package domain

import "time"

// maxChaosTimeout is the longest a chaos.run task may be allowed to take (ADR-0087).
const maxChaosTimeout = time.Hour

const chaosSchema = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "additionalProperties": false,
  "properties": {
    "sleep_ms": {"type": "integer", "minimum": 0, "maximum": 3600000, "default": 0},
    "fail_times": {"type": "integer", "minimum": 0, "maximum": 100, "default": 0},
    "fail_permanently": {"type": "boolean", "default": false},
    "panic": {"type": "boolean", "default": false},
    "ignore_cancellation": {"type": "boolean", "default": false}
  }
}`

// ChaosRun declares the configurable test task. The defaults come from the configuration.
func ChaosRun(defaultTimeout time.Duration, defaultMaxRetries int) TaskType {
	return TaskType{
		Name:              "chaos.run",
		Runtime:           RuntimeGo,
		Schema:            []byte(chaosSchema),
		DefaultPriority:   PriorityDefault,
		DefaultTimeout:    defaultTimeout,
		MaxTimeout:        maxChaosTimeout,
		DefaultMaxRetries: defaultMaxRetries,
	}
}
