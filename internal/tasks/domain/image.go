package domain

import "time"

// The timeouts of image.resize.
const (
	imageTimeout    = 2 * time.Minute
	maxImageTimeout = 10 * time.Minute
)

// The Python handler checks the same rules again (ADR-0136).
const imageSchema = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "additionalProperties": false,
  "required": ["input"],
  "anyOf": [{"required": ["width"]}, {"required": ["height"]}],
  "if": {"required": ["mode"], "properties": {"mode": {"enum": ["fill", "stretch"]}}},
  "then": {"required": ["width", "height"]},
  "properties": {
    "input": {"type": "string", "maxLength": 1100, "pattern": "^s3://[^/]+/.+$"},
    "width": {"type": "integer", "minimum": 1, "maximum": 10000},
    "height": {"type": "integer", "minimum": 1, "maximum": 10000},
    "mode": {"enum": ["fit", "fill", "stretch"]},
    "format": {"enum": ["jpeg", "png", "webp"]},
    "quality": {"type": "integer", "minimum": 1, "maximum": 100},
    "allow_upscale": {"type": "boolean"}
  }
}`

// ImageResize declares the task that resizes a stored image in a Python worker.
func ImageResize(defaultMaxRetries int) TaskType {
	return TaskType{
		Name:              "image.resize",
		Runtime:           RuntimePython,
		Schema:            []byte(imageSchema),
		DefaultPriority:   PriorityDefault,
		DefaultTimeout:    imageTimeout,
		MaxTimeout:        maxImageTimeout,
		DefaultMaxRetries: defaultMaxRetries,
	}
}
