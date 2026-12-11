package domain

import "time"

// The timeouts of email.send.
const (
	emailTimeout    = 30 * time.Second
	maxEmailTimeout = 5 * time.Minute
)

// An address is ASCII, without a display name. The backquote is written with its JSON escape.
const emailSchema = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "additionalProperties": false,
  "required": ["to", "subject", "text"],
  "properties": {
    "to": {
      "type": "array", "minItems": 1, "maxItems": 10,
      "items": {"type": "string", "maxLength": 254, "pattern": "^[A-Za-z0-9.!#$%&'*+/=?^_\u0060{|}~-]+@[A-Za-z0-9-]+(\\.[A-Za-z0-9-]+)*$"}
    },
    "subject": {"type": "string", "minLength": 1, "maxLength": 200, "pattern": "^[^\\r\\n]*$"},
    "text": {"type": "string", "minLength": 1},
    "html": {"type": "string", "minLength": 1}
  }
}`

// EmailSend declares the task that sends an email (ADR-0105).
func EmailSend(defaultMaxRetries int) TaskType {
	return TaskType{
		Name:              "email.send",
		Runtime:           RuntimeGo,
		Schema:            []byte(emailSchema),
		DefaultPriority:   PriorityDefault,
		DefaultTimeout:    emailTimeout,
		MaxTimeout:        maxEmailTimeout,
		DefaultMaxRetries: defaultMaxRetries,
	}
}
