package kernel

import (
	"context"
	"log/slog"
)

// The correlation fields of §14 and the request identifier of the API, in the order they are logged.
const (
	fieldRequestID correlationKey = "request_id"
	fieldTraceID   correlationKey = "trace_id"
	fieldSpanID    correlationKey = "span_id"
	fieldTaskID    correlationKey = "task_id"
	fieldWorkerID  correlationKey = "worker_id"
)

type correlationKey string

// WithRequestID returns a context that carries the request identifier.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, fieldRequestID, id)
}

// RequestID returns the request identifier of the context, or "" if it has none.
func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(fieldRequestID).(string)
	return id
}

// WithTraceID returns a context that carries the trace ID.
func WithTraceID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, fieldTraceID, id)
}

// WithSpanID returns a context that carries the span ID.
func WithSpanID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, fieldSpanID, id)
}

// WithTaskID returns a context that carries the task ID.
func WithTaskID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, fieldTaskID, id)
}

// WithWorkerID returns a context that carries the worker ID.
func WithWorkerID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, fieldWorkerID, id)
}

// CorrelationFields returns the correlation fields present in the context.
func CorrelationFields(ctx context.Context) []slog.Attr {
	var attrs []slog.Attr
	for _, key := range []correlationKey{fieldRequestID, fieldTraceID, fieldSpanID, fieldTaskID, fieldWorkerID} {
		if value, ok := ctx.Value(key).(string); ok && value != "" {
			attrs = append(attrs, slog.String(string(key), value))
		}
	}
	return attrs
}
