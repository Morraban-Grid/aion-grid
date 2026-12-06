package domain_test

import (
	"slices"
	"testing"
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/tasks/domain"
)

// AC-011-05, AC-011-06
func TestTaskTypeResolve(t *testing.T) {
	chaos := domain.ChaosRun(5*time.Minute, 5)
	got, err := chaos.Resolve(domain.Options{})
	want := domain.Resolved{Priority: domain.PriorityDefault, Timeout: 5 * time.Minute, MaxRetries: 5}
	if err != nil || got != want {
		t.Errorf("defaults = %+v, %v", got, err)
	}

	priority, timeout, retries := domain.PriorityHigh, time.Hour, 0
	got, err = chaos.Resolve(domain.Options{Priority: &priority, Timeout: &timeout, MaxRetries: &retries})
	want = domain.Resolved{Priority: domain.PriorityHigh, Timeout: time.Hour}
	if err != nil || got != want {
		t.Errorf("chosen = %+v, %v", got, err)
	}

	priority, timeout, retries = "urgent", 2*time.Hour, 101
	_, err = chaos.Resolve(domain.Options{Priority: &priority, Timeout: &timeout, MaxRetries: &retries})
	if got, want := fieldNames(t, err), []string{"priority", "timeout_seconds", "max_retries"}; !slices.Equal(got, want) {
		t.Errorf("fields = %v, want %v", got, want)
	}
}

// AC-011-08
func TestTaskTypeCheck(t *testing.T) {
	if err := domain.ChaosRun(5*time.Minute, 5).Check(); err != nil {
		t.Errorf("chaos.run: %v", err)
	}
	for name, change := range map[string]func(*domain.TaskType){
		"no name":          func(tt *domain.TaskType) { tt.Name = " " },
		"unknown runtime":  func(tt *domain.TaskType) { tt.Runtime = "ruby" },
		"unknown priority": func(tt *domain.TaskType) { tt.DefaultPriority = "" },
		"default over max": func(tt *domain.TaskType) { tt.DefaultTimeout = 2 * time.Hour },
		"negative retries": func(tt *domain.TaskType) { tt.DefaultMaxRetries = -1 },
	} {
		taskType := domain.ChaosRun(5*time.Minute, 5)
		change(&taskType)
		if taskType.Check() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
