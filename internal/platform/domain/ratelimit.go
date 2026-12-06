package domain

import "time"

// Limit is the rate of a token bucket: Rate tokens come back every second, up to Burst.
type Limit struct {
	Rate  int
	Burst int
}

// Decision is the answer of a bucket to one request.
type Decision struct {
	Allowed bool
	// Limit is the burst, the size of the bucket.
	Limit int
	// Remaining is the whole tokens left after this request.
	Remaining int
	// RetryAfter is the time until a token is available; it is zero when the request was allowed.
	RetryAfter time.Duration
	// Reset is the time until the bucket is full again.
	Reset time.Duration
}
