package observability

import (
	"context"
	"io"
	"log/slog"
	"slices"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// NewLogger returns a JSON logger with the fields of §14. The correlation fields found in the
// context of a log call are added at the top level.
func NewLogger(w io.Writer, service, role string, level slog.Level) *slog.Logger {
	base := slog.NewJSONHandler(w, &slog.HandlerOptions{Level: level}).
		WithAttrs([]slog.Attr{slog.String("service", service), slog.String("role", role)})
	return slog.New(&correlationHandler{base: base})
}

// correlationHandler remembers the With and WithGroup calls and replays them after adding the
// context fields, so that those fields never end up inside a group.
type correlationHandler struct {
	base  slog.Handler
	steps []func(slog.Handler) slog.Handler
}

func (h *correlationHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.base.Enabled(ctx, level)
}

func (h *correlationHandler) Handle(ctx context.Context, record slog.Record) error {
	handler := h.base
	if fields := kernel.CorrelationFields(ctx); len(fields) > 0 {
		handler = handler.WithAttrs(fields)
	}
	for _, step := range h.steps {
		handler = step(handler)
	}
	return handler.Handle(ctx, record)
}

func (h *correlationHandler) with(step func(slog.Handler) slog.Handler) slog.Handler {
	return &correlationHandler{base: h.base, steps: append(slices.Clip(h.steps), step)}
}

func (h *correlationHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return h.with(func(next slog.Handler) slog.Handler { return next.WithAttrs(attrs) })
}

func (h *correlationHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	return h.with(func(next slog.Handler) slog.Handler { return next.WithGroup(name) })
}
