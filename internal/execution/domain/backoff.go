package domain

import (
	"math"
	"time"
)

// Backoff returns how long to wait before retry number retry (the first retry is 1): a random part of
// min(ceiling, base × 2^(retry-1)) chosen by fraction, which is "full jitter" (FR-020). fraction is
// clamped to [0, 1). A base, a ceiling or a retry that is not positive gives no wait.
func Backoff(base, ceiling time.Duration, retry int, fraction float64) time.Duration {
	if base <= 0 || ceiling <= 0 || retry <= 0 {
		return 0
	}
	limit := min(base, ceiling)
	for step := 1; step < retry && limit < ceiling; step++ {
		if limit > ceiling/2 {
			limit = ceiling
			break
		}
		limit *= 2
	}
	if math.IsNaN(fraction) || fraction <= 0 {
		return 0
	}
	fraction = min(fraction, math.Nextafter(1, 0))
	return time.Duration(fraction * float64(limit))
}
