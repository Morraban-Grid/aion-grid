package domain

import (
	"fmt"
	"strings"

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

// Runtime returns go or python, the runtime whose workers take the queue.
func (q Queue) Runtime() string {
	prefix, _, _ := strings.Cut(q.name, ".")
	for runtime, candidate := range prefixes {
		if candidate == prefix {
			return runtime
		}
	}
	return ""
}

// Priority returns critical, high, default or low.
func (q Queue) Priority() string {
	_, priority, _ := strings.Cut(q.name, ".")
	return priority
}

// ParseQueue returns the queue of a name, which has to be one of the eight queues (ADR-0120).
func ParseQueue(name string) (Queue, error) {
	for _, queue := range AllQueues() {
		if queue.name == name {
			return queue, nil
		}
	}
	return Queue{}, kernel.NewError(kernel.KindNotFound, "The queue does not exist.")
}

// AllQueues returns the eight queues in a fixed order: the Go ones, then the Python ones, each by priority.
func AllQueues() []Queue {
	queues := make([]Queue, 0, 2*len(priorities))
	for _, runtime := range []string{"go", "python"} {
		for _, priority := range priorities {
			queues = append(queues, Queue{name: prefixes[runtime] + "." + priority})
		}
	}
	return queues
}

// Weights tell how often each priority is taken, relative to the others.
type Weights struct{ Critical, High, Default, Low int }

// Of returns the weight of a priority, or 0 when the priority is not known.
func (w Weights) Of(priority string) int {
	switch priority {
	case "critical":
		return w.Critical
	case "high":
		return w.High
	case "default":
		return w.Default
	case "low":
		return w.Low
	}
	return 0
}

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
