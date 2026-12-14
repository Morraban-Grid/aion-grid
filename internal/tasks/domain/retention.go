package domain

import "time"

const retentionSchema = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "additionalProperties": false
}`

// RetentionTimeout is how long the retention task may run by default, and MaxRetentionTimeout the longest.
const (
	RetentionTimeout    = 10 * time.Minute
	MaxRetentionTimeout = time.Hour
)

// Retention declares the task that deletes the old data (ADR-0118). A Go worker runs it every day.
func Retention(defaultMaxRetries int) TaskType {
	return TaskType{
		Name:              "system.retention",
		Runtime:           RuntimeGo,
		Schema:            []byte(retentionSchema),
		DefaultPriority:   PriorityLow,
		DefaultTimeout:    RetentionTimeout,
		MaxTimeout:        MaxRetentionTimeout,
		DefaultMaxRetries: defaultMaxRetries,
	}
}
