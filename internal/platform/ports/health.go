package ports

import "context"

// HealthChecker tells whether one dependency is reachable.
type HealthChecker interface {
	Name() string
	Check(ctx context.Context) error
}
