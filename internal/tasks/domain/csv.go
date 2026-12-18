package domain

import "time"

// The timeouts of csv.process.
const (
	csvTimeout    = 5 * time.Minute
	maxCSVTimeout = 30 * time.Minute
)

// The Python handler checks the same rules again, with the ones a schema cannot say (ADR-0134).
const csvSchema = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "additionalProperties": false,
  "required": ["input", "columns"],
  "properties": {
    "input": {"type": "string", "maxLength": 1100, "pattern": "^s3://[^/]+/.+$"},
    "delimiter": {"type": "string", "minLength": 1, "maxLength": 1, "pattern": "^[^\"\\r\\n]$"},
    "on_invalid": {"enum": ["fail", "skip"]},
    "columns": {
      "type": "array", "minItems": 1, "maxItems": 50,
      "items": {
        "type": "object",
        "additionalProperties": false,
        "required": ["name", "type"],
        "properties": {
          "name": {"type": "string", "minLength": 1, "maxLength": 100},
          "type": {"enum": ["string", "int", "float", "date"]},
          "required": {"type": "boolean"}
        }
      }
    },
    "group_by": {"type": "array", "maxItems": 3, "items": {"type": "string", "minLength": 1, "maxLength": 100}},
    "aggregations": {
      "type": "array", "maxItems": 20,
      "items": {
        "type": "object",
        "additionalProperties": false,
        "required": ["op", "as"],
        "properties": {
          "op": {"enum": ["count", "sum", "min", "max", "avg"]},
          "column": {"type": "string", "minLength": 1, "maxLength": 100},
          "as": {"type": "string", "minLength": 1, "maxLength": 100}
        },
        "if": {"properties": {"op": {"const": "count"}}},
        "then": {"not": {"required": ["column"]}},
        "else": {"required": ["column"]}
      }
    }
  }
}`

// CSVProcess declares the task that validates and aggregates a stored CSV file in a Python worker.
func CSVProcess(defaultMaxRetries int) TaskType {
	return TaskType{
		Name:              "csv.process",
		Runtime:           RuntimePython,
		Schema:            []byte(csvSchema),
		DefaultPriority:   PriorityDefault,
		DefaultTimeout:    csvTimeout,
		MaxTimeout:        maxCSVTimeout,
		DefaultMaxRetries: defaultMaxRetries,
	}
}
