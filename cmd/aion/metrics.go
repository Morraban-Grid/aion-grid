package main

import (
	"context"
	"net/http"

	"github.com/Morraban-Grid/aion-grid/internal/execution"
	executionpg "github.com/Morraban-Grid/aion-grid/internal/execution/adapters/postgres"
	"github.com/Morraban-Grid/aion-grid/internal/platform"
	taskspg "github.com/Morraban-Grid/aion-grid/internal/tasks/adapters/postgres"
)

// measuredHealth is the server of a role without an API: its health and its measures.
func measuredHealth(health http.Handler, metrics *platform.Metrics) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", metrics.Handler())
	mux.Handle("/", health)
	return mux
}

// systemSources reads what the whole system has now (spec 051).
func systemSources(tasks *taskspg.Repository, workers *executionpg.Repository, queues execution.QueueList) platform.MetricSources {
	return platform.MetricSources{
		QueueDepth: func(ctx context.Context) ([]platform.Reading, error) {
			all, err := queues.List(ctx)
			if err != nil {
				return nil, err
			}
			readings := []platform.Reading{}
			for _, queue := range all {
				name := queue.Queue.String()
				for state, jobs := range map[string]int{
					"pending": queue.Depth.Pending, "active": queue.Depth.Active, "scheduled": queue.Depth.Scheduled,
					"retry": queue.Depth.Retry, "archived": queue.Depth.Archived,
				} {
					readings = append(readings, platform.Reading{Labels: []string{name, state}, Value: float64(jobs)})
				}
			}
			return readings, nil
		},
		Workers: func(ctx context.Context) ([]platform.Reading, error) {
			counts, err := workers.CountWorkers(ctx)
			if err != nil {
				return nil, err
			}
			// A combination without workers says zero, so that a panel does not keep the last value.
			readings := []platform.Reading{}
			for _, runtime := range []string{"go", "python"} {
				for _, status := range []string{"active", "draining", "lost", "stopped"} {
					readings = append(readings, platform.Reading{
						Labels: []string{runtime, status}, Value: float64(counts[[2]string{runtime, status}]),
					})
				}
			}
			return readings, nil
		},
		Outbox: tasks.OutboxBacklog,
	}
}
