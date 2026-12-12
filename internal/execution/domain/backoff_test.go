package domain_test

import (
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
)

// AC-025-01
func TestAC_025_01_BackoffDoublesUpToTheCap(t *testing.T) {
	base, limit := 2*time.Second, 10*time.Minute
	ceilings := map[int]time.Duration{
		1: 2 * time.Second, 2: 4 * time.Second, 3: 8 * time.Second, 4: 16 * time.Second,
		8: 256 * time.Second, 9: 512 * time.Second, 10: limit, 11: limit, 20: limit,
	}
	for retry, ceiling := range ceilings {
		assert.Equal(t, time.Duration(0), domain.Backoff(base, limit, retry, 0), "retry %d, fraction 0", retry)
		assert.Equal(t, ceiling/2, domain.Backoff(base, limit, retry, 0.5), "retry %d, fraction 0.5", retry)
		got := domain.Backoff(base, limit, retry, 0.999)
		assert.Less(t, got, ceiling, "retry %d never reaches its ceiling", retry)
		assert.Greater(t, got, ceiling*99/100, "retry %d", retry)
	}
	assert.Equal(t, 500*time.Millisecond, domain.Backoff(time.Second, time.Second, 5, 0.5), "a base at the cap is the cap")
	assert.Equal(t, 500*time.Millisecond, domain.Backoff(time.Hour, time.Second, 1, 0.5), "a base above the cap is cut")
}

// AC-025-01
func TestBackoffClampsTheFraction(t *testing.T) {
	assert.Equal(t, time.Duration(0), domain.Backoff(time.Second, time.Minute, 1, -3))
	assert.Equal(t, time.Duration(0), domain.Backoff(time.Second, time.Minute, 1, math.NaN()))
	for _, fraction := range []float64{1, 7, math.Inf(1)} {
		got := domain.Backoff(time.Second, time.Minute, 1, fraction)
		assert.LessOrEqual(t, got, time.Second, "fraction %v", fraction)
		assert.Greater(t, got, 999*time.Millisecond, "fraction %v", fraction)
	}
}

// AC-025-02
func TestAC_025_02_BackoffDoesNotOverflow(t *testing.T) {
	limit := 10 * time.Minute
	for _, retry := range []int{30, 62, 63, 64, 65, 1000, math.MaxInt32, math.MaxInt} {
		got := domain.Backoff(2*time.Second, limit, retry, 0.999)
		assert.GreaterOrEqual(t, got, time.Duration(0), "retry %d", retry)
		assert.LessOrEqual(t, got, limit, "retry %d", retry)
		assert.Greater(t, got, limit*99/100, "retry %d is at the cap", retry)
	}
	huge := time.Duration(math.MaxInt64)
	assert.LessOrEqual(t, domain.Backoff(huge, huge, 5, 0.999), huge)
	assert.GreaterOrEqual(t, domain.Backoff(huge/2+1, huge, 3, 0.999), time.Duration(0))
}

// AC-025-03
func TestAC_025_03_BackoffWithoutBaseOrCap(t *testing.T) {
	for _, in := range [][3]time.Duration{{0, time.Minute, 1}, {-time.Second, time.Minute, 1}, {time.Second, 0, 1}, {time.Second, -time.Minute, 1}, {0, 0, 1}, {time.Second, time.Minute, 0}, {time.Second, time.Minute, -4}} {
		assert.Equal(t, time.Duration(0), domain.Backoff(in[0], in[1], int(in[2]), 0.9), "%v", in)
	}
}

// AC-025-05
func TestBackoffWaitsAreSpreadInsideTheirCeiling(t *testing.T) {
	seen := map[time.Duration]bool{}
	for i := range 200 {
		got := domain.Backoff(2*time.Second, 10*time.Minute, 3, float64(i)/200)
		assert.Less(t, got, 8*time.Second)
		seen[got] = true
	}
	assert.Len(t, seen, 200, "a different fraction gives a different wait")
}
