package api

import (
	"log/slog"
	"regexp"

	"github.com/gin-gonic/gin"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

const requestIDHeader = "X-Request-ID"

var validRequestID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)

// NewRouter returns the router of the REST API: every response has a request identifier, and
// unknown paths, wrong methods and panics are answered as problems.
func NewRouter(log *slog.Logger, ids kernel.IDGenerator) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	router := gin.New()
	router.HandleMethodNotAllowed = true
	// A redirect would answer without the identifier and without the problem form.
	router.RedirectTrailingSlash = false

	router.Use(
		func(c *gin.Context) {
			id := c.GetHeader(requestIDHeader)
			if !validRequestID.MatchString(id) {
				id = ids.NewID().String()
			}
			c.Header(requestIDHeader, id)
			c.Set(loggerKey, log)
			c.Request = c.Request.WithContext(kernel.WithRequestID(c.Request.Context(), id))
		},
		gin.CustomRecoveryWithWriter(nil, func(c *gin.Context, recovered any) {
			log.ErrorContext(c.Request.Context(), "panic in handler", "panic", recovered)
			if c.Writer.Written() {
				c.Abort()
				return
			}
			write(c, internal, internalDetail, nil)
		}),
	)
	router.NoRoute(func(c *gin.Context) { write(c, notFound, "The path does not exist.", nil) })
	router.NoMethod(func(c *gin.Context) {
		write(c, methodNotAllowed, "The path does not accept this method.", nil)
	})
	return router
}
