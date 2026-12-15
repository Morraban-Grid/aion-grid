package domain

import (
	"encoding/json"
	"time"
)

// EventType names an event of the real-time stream (ADR-0123).
type EventType string

// The types of event. StreamReset is made by each API instance and never goes through Redis.
const (
	EventTaskStatusChanged EventType = "task.status_changed"
	EventWorkerUpdated     EventType = "worker.updated"
	EventQueueStats        EventType = "queue.stats"
	EventStreamReset       EventType = "stream.reset"
)

// Event is a notification that something changed. It only has identifiers, statuses, numbers and times, never
// a payload, a result, an error text or the name of a client (ADR-0123).
type Event struct {
	Type EventType
	At   time.Time
	Data map[string]any
}

type wire struct {
	Type EventType      `json:"type"`
	At   string         `json:"at"`
	Data map[string]any `json:"data"`
}

// Encode returns the JSON of the event: type, at (RFC 3339, UTC) and data.
func (e Event) Encode() ([]byte, error) {
	data := e.Data
	if data == nil {
		data = map[string]any{}
	}
	return json.Marshal(wire{Type: e.Type, At: e.At.UTC().Format(time.RFC3339Nano), Data: data})
}

// TypeOf reads the type of an encoded event. It is false for a message that is not an event.
func TypeOf(raw []byte) (EventType, bool) {
	var head struct {
		Type EventType `json:"type"`
	}
	if json.Unmarshal(raw, &head) != nil || head.Type == "" {
		return "", false
	}
	return head.Type, true
}

// TaskStatusChanged tells that a task moved from one status to another. from is empty for a new task.
func TaskStatusChanged(at time.Time, taskID, from, to string) Event {
	return Event{Type: EventTaskStatusChanged, At: at, Data: map[string]any{"task_id": taskID, "from": from, "to": to}}
}

// WorkerUpdated tells that a worker has a new status.
func WorkerUpdated(at time.Time, workerID, status string) Event {
	return Event{Type: EventWorkerUpdated, At: at, Data: map[string]any{"worker_id": workerID, "status": status}}
}

// QueueStats tells the new numbers of a queue, with the fields of an item of the queue list.
func QueueStats(at time.Time, fields map[string]any) Event {
	return Event{Type: EventQueueStats, At: at, Data: fields}
}

// StreamReset tells the clients that events may have been lost and that they must read the state again.
func StreamReset(at time.Time) Event { return Event{Type: EventStreamReset, At: at} }
