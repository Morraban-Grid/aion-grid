package app

import (
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/tasks/ports"
)

// unmeasured is used when nothing was given to count with.
type unmeasured struct{}

func (unmeasured) Submitted(string, string)            {}
func (unmeasured) Ended(string, string, time.Duration) {}

func measured(metrics ports.Metrics) ports.Metrics {
	if metrics == nil {
		return unmeasured{}
	}
	return metrics
}
