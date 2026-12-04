// Package httpadapter serves the health endpoints with Gin.
package httpadapter

import (
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/Morraban-Grid/aion-grid/internal/platform/app"
	"github.com/Morraban-Grid/aion-grid/internal/platform/domain"
)

type response struct {
	Status domain.Status                 `json:"status"`
	Checks map[string]domain.CheckStatus `json:"checks,omitempty"`
}

// NewHandler returns the handler of GET /healthz and GET /readyz.
func NewHandler(logger *slog.Logger, readiness *app.Readiness) http.Handler {
	gin.SetMode(gin.ReleaseMode)
	router := gin.New()
	router.Use(gin.CustomRecoveryWithWriter(nil, func(c *gin.Context, recovered any) {
		logger.ErrorContext(c.Request.Context(), "panic in handler", "panic", recovered)
		c.AbortWithStatus(http.StatusInternalServerError)
	}))
	router.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, response{Status: domain.StatusOK})
	})
	router.GET("/readyz", func(c *gin.Context) {
		report := readiness.Check(c.Request.Context())
		code := http.StatusOK
		if report.Status != domain.StatusOK {
			code = http.StatusServiceUnavailable
		}
		c.JSON(code, response{Status: report.Status, Checks: report.Checks})
	})
	return router
}
