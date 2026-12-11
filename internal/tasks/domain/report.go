package domain

import "time"

// The timeouts of report.pdf.
const (
	reportTimeout    = time.Minute
	maxReportTimeout = 10 * time.Minute
)

// The limits are the ones of execution/domain.Report, which checks them again (ADR-0106).
const reportSchema = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "additionalProperties": false,
  "required": ["title", "sections"],
  "properties": {
    "title": {"type": "string", "minLength": 1, "maxLength": 200, "pattern": "^[^\\r\\n]*$"},
    "sections": {
      "type": "array", "minItems": 1, "maxItems": 50,
      "items": {
        "type": "object",
        "additionalProperties": false,
        "anyOf": [{"required": ["paragraphs"]}, {"required": ["table"]}],
        "properties": {
          "heading": {"type": "string", "minLength": 1, "maxLength": 200},
          "paragraphs": {
            "type": "array", "minItems": 1, "maxItems": 50,
            "items": {"type": "string", "minLength": 1, "maxLength": 5000}
          },
          "table": {
            "type": "object",
            "additionalProperties": false,
            "required": ["columns", "rows"],
            "properties": {
              "columns": {
                "type": "array", "minItems": 1, "maxItems": 8,
                "items": {"type": "string", "minLength": 1, "maxLength": 100}
              },
              "rows": {
                "type": "array", "maxItems": 500,
                "items": {"type": "array", "maxItems": 8, "items": {"type": "string", "maxLength": 500}}
              }
            }
          }
        }
      }
    }
  }
}`

// ReportPDF declares the task that makes a PDF report (ADR-0106).
func ReportPDF(defaultMaxRetries int) TaskType {
	return TaskType{
		Name:              "report.pdf",
		Runtime:           RuntimeGo,
		Schema:            []byte(reportSchema),
		DefaultPriority:   PriorityDefault,
		DefaultTimeout:    reportTimeout,
		MaxTimeout:        maxReportTimeout,
		DefaultMaxRetries: defaultMaxRetries,
	}
}
