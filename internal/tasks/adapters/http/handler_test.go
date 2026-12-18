package httpadapter_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

// AC-011-01
func TestAC_011_01_ListTaskTypes(t *testing.T) {
	router, _ := newAPI(t)

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/task-types", nil))

	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, "application/json", recorder.Header().Get("Content-Type"))
	assert.NotEmpty(t, recorder.Header().Get("X-Request-ID"))
	assert.JSONEq(t, `{
	  "items": [{
	    "name": "chaos.run",
	    "runtime": "go",
	    "default_priority": "default",
	    "default_timeout_seconds": 300,
	    "max_timeout_seconds": 3600,
	    "default_max_retries": 5,
	    "schema": {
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
	    }
	  }, {
	    "name": "csv.process",
	    "runtime": "python",
	    "default_priority": "default",
	    "default_timeout_seconds": 300,
	    "max_timeout_seconds": 1800,
	    "default_max_retries": 5,
	    "schema": {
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
	    }
	  }, {
	    "name": "email.send",
	    "runtime": "go",
	    "default_priority": "default",
	    "default_timeout_seconds": 30,
	    "max_timeout_seconds": 300,
	    "default_max_retries": 5,
	    "schema": {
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
	    }
  }, {
	    "name": "image.resize",
	    "runtime": "python",
	    "default_priority": "default",
	    "default_timeout_seconds": 120,
	    "max_timeout_seconds": 600,
	    "default_max_retries": 5,
	    "schema": {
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
	    }
	  }, {
	    "name": "report.pdf",
	    "runtime": "go",
	    "default_priority": "default",
	    "default_timeout_seconds": 60,
	    "max_timeout_seconds": 600,
	    "default_max_retries": 5,
	    "schema": {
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
	    }
	  }, {
	    "name": "system.retention",
	    "runtime": "go",
	    "default_priority": "low",
	    "default_timeout_seconds": 600,
	    "max_timeout_seconds": 3600,
	    "default_max_retries": 5,
	    "schema": {
	      "$schema": "https://json-schema.org/draft/2020-12/schema",
	      "type": "object",
	      "additionalProperties": false
	    }
	  }],
	  "next_cursor": null
	}`, recorder.Body.String())
}
