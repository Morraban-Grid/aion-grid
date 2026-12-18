package platform_test

import (
	"context"
	"log/slog"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"

	"github.com/Morraban-Grid/aion-grid/internal/platform"
	"github.com/Morraban-Grid/aion-grid/internal/platform/domain"
)

type buckets map[string]domain.Limit

func (b buckets) Take(_ context.Context, key string, limit domain.Limit) (domain.Decision, error) {
	b[key] = limit
	return domain.Decision{Allowed: true}, nil
}

// AC-041-12
func TestAC_041_12_AUserHasItsOwnRate(t *testing.T) {
	gin.SetMode(gin.TestMode)
	taken := buckets{}
	person := false
	limit := platform.RateLimit(platform.RateLimitSettings{Rate: 50, Burst: 100, UserRate: 20, UserBurst: 40},
		platform.RateLimitDependencies{
			Store: taken, Logger: slog.New(slog.DiscardHandler),
			ClientOf: func(context.Context) (string, bool) { return "who", true },
			UserOf:   func(context.Context) (string, bool) { return "who", person },
		})
	for _, want := range []domain.Limit{{Rate: 50, Burst: 100}, {Rate: 20, Burst: 40}} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("GET", "/", nil)
		limit(c)
		assert.Equal(t, want, taken["aion:ratelimit:who"])
		person = true
	}
}
