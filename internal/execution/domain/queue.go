package domain

import (
	"fmt"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// prefixes maps the runtime of a task type to the prefix of its queues (ARCHITECTURE 7.6).
var prefixes = map[string]string{"go": "go", "python": "py"}

var priorities = []string{"critical", "high", "default", "low"}

// Queue is one of the broker queues, such as go.default or py.critical. The zero value is not a
// queue.
type Queue struct{ name string }

// NewQueue names the queue of a runtime (go or python) and a priority (critical, high, default
// or low).
func NewQueue(runtime, priority string) (Queue, error) {
	prefix, known := prefixes[runtime]
	if !known {
		return Queue{}, kernel.InvalidInput("the runtime of the queue is not known",
			kernel.FieldError{Field: "runtime", Message: fmt.Sprintf("%q is not go or python", runtime)})
	}
	for _, name := range priorities {
		if priority == name {
			return Queue{name: prefix + "." + priority}, nil
		}
	}
	return Queue{}, kernel.InvalidInput("the priority of the queue is not known",
		kernel.FieldError{Field: "priority", Message: fmt.Sprintf("%q is not critical, high, default or low", priority)})
}

// String returns the name of the queue.
func (q Queue) String() string { return q.name }

// Weights tell how often each priority is taken, relative to the others.
type Weights struct{ Critical, High, Default, Low int }

// Queues returns the four queues of a runtime with their weights.
func Queues(runtime string, weights Weights) (map[string]int, error) {
	byPriority := map[string]int{
		"critical": weights.Critical, "high": weights.High, "default": weights.Default, "low": weights.Low,
	}
	queues := make(map[string]int, len(byPriority))
	for priority, weight := range byPriority {
		queue, err := NewQueue(runtime, priority)
		if err != nil {
			return nil, err
		}
		if weight < 1 {
			return nil, kernel.InvalidInput("a weight of a queue has to be at least 1",
				kernel.FieldError{Field: priority, Message: fmt.Sprintf("%d is below 1", weight)})
		}
		queues[queue.String()] = weight
	}
	return queues, nil
}
