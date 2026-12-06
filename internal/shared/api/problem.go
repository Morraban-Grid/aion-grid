package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// problemType is one row of the table of ADR-0082.
type problemType struct {
	status int
	name   string
	title  string
}

var (
	badRequest       = problemType{http.StatusBadRequest, "bad_request", "Bad request"}
	notFound         = problemType{http.StatusNotFound, "not_found", "Not found"}
	methodNotAllowed = problemType{http.StatusMethodNotAllowed, "method_not_allowed", "Method not allowed"}
	internal         = problemType{http.StatusInternalServerError, "internal", "Internal error"}
)

var byKind = map[kernel.Kind]problemType{
	kernel.KindUnauthenticated: {http.StatusUnauthorized, "unauthenticated", "Unauthenticated"},
	kernel.KindForbidden:       {http.StatusForbidden, "forbidden", "Forbidden"},
	kernel.KindNotFound:        notFound,
	kernel.KindConflict:        {http.StatusConflict, "conflict", "Conflict"},
	kernel.KindInvalidInput:    {http.StatusUnprocessableEntity, "invalid_input", "Invalid input"},
	kernel.KindRateLimited:     {http.StatusTooManyRequests, "rate_limited", "Too many requests"},
	kernel.KindUnavailable:     {http.StatusServiceUnavailable, "unavailable", "Service unavailable"},
	kernel.KindContentTooLarge: {http.StatusRequestEntityTooLarge, "content_too_large", "Content too large"},
}

const internalDetail = "An unexpected error happened."

// WriteError answers with the problem of err. The cause of an internal error is only logged.
func WriteError(c *gin.Context, err error) {
	var target *kernel.Error
	if errors.As(err, &target) {
		if kind, known := byKind[target.Kind]; known {
			write(c, kind, target.Message, target.Fields)
			return
		}
	}
	logger(c).ErrorContext(c.Request.Context(), "request failed", "error", err.Error())
	write(c, internal, internalDetail, nil)
}

// WriteBadRequest answers that the request cannot be read. detail is shown to the client.
func WriteBadRequest(c *gin.Context, detail string) {
	write(c, badRequest, detail, nil)
}

func write(c *gin.Context, kind problemType, detail string, fields []kernel.FieldError) {
	instance := c.Request.URL.Path // without the query, which may carry secrets
	problem := Problem{
		Type:     "urn:aion:problem:" + kind.name,
		Title:    kind.title,
		Status:   kind.status,
		Detail:   &detail,
		Instance: &instance,
	}
	if len(fields) > 0 {
		list := make([]FieldError, len(fields))
		for i, field := range fields {
			list[i] = FieldError{Field: field.Field, Message: field.Message}
		}
		problem.Errors = &list
	}
	body, err := json.Marshal(problem)
	if err != nil { // cannot happen: the problem only holds strings and numbers
		logger(c).ErrorContext(c.Request.Context(), "encode problem", "error", err.Error())
		c.AbortWithStatus(http.StatusInternalServerError)
		return
	}
	c.Abort()
	c.Data(kind.status, "application/problem+json", body)
}

const loggerKey = "aion.logger"

// logger returns the logger the router put in the request.
func logger(c *gin.Context) *slog.Logger {
	if value, ok := c.Get(loggerKey); ok {
		if result, ok := value.(*slog.Logger); ok {
			return result
		}
	}
	return slog.Default()
}
