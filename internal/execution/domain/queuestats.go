package domain

import "time"

// Depth is how many tasks a queue holds in each state of the broker.
type Depth struct{ Pending, Active, Scheduled, Retry, Archived int }

// QueueState is what the broker knows about a queue. The zero value is a queue that nobody used.
type QueueState struct {
	Paused bool
	Depth  Depth
	// ProcessedToday and FailedToday are the counters of the day in UTC (ADR-0121).
	ProcessedToday, FailedToday int
	// Latency is the age of the oldest pending task.
	Latency time.Duration
}

// QueueStats is the state of a queue with what identifies it.
type QueueStats struct {
	Queue  Queue
	Weight int
	QueueState
}

// WorkerFilter chooses workers. A nil field is not applied.
type WorkerFilter struct{ Status, Runtime *string }
