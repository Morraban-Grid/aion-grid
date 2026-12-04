package kernel

import (
	"context"
	"log/slog"
)

// The correlation fields of §14, in the order they are logged.
const (
	fieldTraceID  correlationKey = "trace_id"
	fieldSpanID   correlationKey = "span_id"
	fieldTaskID   correlationKey = "task_id"
	fieldWorkerID correlationKey = "worker_id"
)

type correlationKey string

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
	for _, key := range []correlationKey{fieldTraceID, fieldSpanID, fieldTaskID, fieldWorkerID} {
		if value, ok := ctx.Value(key).(string); ok && value != "" {
			attrs = append(attrs, slog.String(string(key), value))
		}
	}
	return attrs
}
