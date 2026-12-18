package httpadapter

import (
	"context"
	"log/slog"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Morraban-Grid/aion-grid/internal/platform/app"
	"github.com/Morraban-Grid/aion-grid/internal/platform/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/api"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// Middleware runs before the generated server.
type Middleware = gin.HandlerFunc

// RateLimit takes a token of the client of each request and refuses the request when there is
// none. A request without a client has been refused before and is not counted. It answers before
// the parameters and the body of the request are read.
func RateLimit(limiter *app.Limiter, clientOf func(context.Context) (string, bool), log *slog.Logger) Middleware {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		client, known := clientOf(ctx)
		if !known {
			return
		}
		decision, decided := limiter.Allow(ctx, client)
		if decided {
			setHeaders(c, decision)
		}
		if decision.Allowed {
			return
		}
		retry := max(seconds(decision.RetryAfter), 1)
		c.Header("Retry-After", strconv.Itoa(retry))
		log.InfoContext(ctx, "rate limited", "client_id", client, "retry_after", retry)
		api.WriteError(c, kernel.NewError(kernel.KindRateLimited, "Too many requests. Try again later."))
	}
}

// Either runs person for the requests that personOf knows, and other for the rest.
func Either(personOf func(context.Context) (string, bool), person, other Middleware) Middleware {
	return func(c *gin.Context) {
		if _, known := personOf(c.Request.Context()); known {
			person(c)
			return
		}
		other(c)
	}
}

func setHeaders(c *gin.Context, decision domain.Decision) {
	c.Header("RateLimit-Limit", strconv.Itoa(decision.Limit))
	c.Header("RateLimit-Remaining", strconv.Itoa(decision.Remaining))
	c.Header("RateLimit-Reset", strconv.Itoa(seconds(decision.Reset)))
}

// seconds rounds up to whole seconds.
func seconds(d time.Duration) int { return int((d + time.Second - 1) / time.Second) }
