package ports

import "time"

// Metrics counts what happens to the tasks (spec 051). Counting never fails.
type Metrics interface {
	Submitted(taskType, priority string)
	// Ended counts an attempt with its outcome and how long it took.
	Ended(taskType, outcome string, took time.Duration)
}
