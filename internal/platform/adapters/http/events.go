package httpadapter

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Morraban-Grid/aion-grid/internal/identity"
	"github.com/Morraban-Grid/aion-grid/internal/platform/app"
	"github.com/Morraban-Grid/aion-grid/internal/shared/api"
)

// Streamer serves GET /events as Server-Sent Events (ADR-0124).
type Streamer struct {
	hub       *app.Hub
	heartbeat time.Duration
}

// NewStreamer returns the handler. A silent stream gets a comment every heartbeat.
func NewStreamer(hub *app.Hub, heartbeat time.Duration) *Streamer {
	return &Streamer{hub: hub, heartbeat: heartbeat}
}

// Scopes tells the scope that the stream needs (ADR-0125).
func Scopes() []identity.Requirement {
	return []identity.Requirement{{Method: "GET", Path: "/api/v1/events", Scope: identity.ScopeEventsRead}}
}

// StreamEvents answers GET /events. It takes a slot of the hub (503 when there is none) and returns a response
// that writes the stream.
func (s *Streamer) StreamEvents(ctx context.Context, _ api.StreamEventsRequestObject) (api.StreamEventsResponseObject, error) {
	client, err := s.hub.Join()
	if err != nil {
		return nil, err
	}
	// The strict server hands over the context of gin, which is not the context of the request.
	if c, ok := ctx.(*gin.Context); ok {
		ctx = c.Request.Context()
	}
	return streamResponse{ctx: ctx, client: client, heartbeat: s.heartbeat}, nil
}

// streamResponse is the answer of the stream. It is not generated, because it never ends.
type streamResponse struct {
	ctx       context.Context
	client    *app.Client
	heartbeat time.Duration
}

// VisitStreamEventsResponse writes the stream until the client goes away or the hub ends it.
func (r streamResponse) VisitStreamEventsResponse(w http.ResponseWriter) error {
	defer r.client.Leave()
	header := w.Header()
	header.Set("Content-Type", "text/event-stream")
	header.Set("Cache-Control", "no-cache")
	header.Set("X-Accel-Buffering", "no") // proxies must not hold the events
	w.WriteHeader(http.StatusOK)
	flusher := http.NewResponseController(w)
	if flusher.Flush() != nil {
		return nil
	}
	timer := time.NewTimer(r.heartbeat)
	defer timer.Stop()
	for {
		var frame string
		select {
		case <-r.ctx.Done():
			return nil
		case message, ok := <-r.client.Messages():
			if !ok {
				return nil
			}
			frame = fmt.Sprintf("event: %s\ndata: %s\n\n", message.Type, message.Data)
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(r.heartbeat)
		case <-timer.C:
			frame = ": heartbeat\n\n"
			timer.Reset(r.heartbeat)
		}
		if _, err := fmt.Fprint(w, frame); err != nil || flusher.Flush() != nil {
			return nil
		}
	}
}
