package app_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/adapters/jsonschema"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/app"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/domain"
)

func registry(t *testing.T) *app.Registry {
	t.Helper()
	result, err := app.NewRegistry(
		[]domain.TaskType{domain.ChaosRun(5*time.Minute, 5)}, jsonschema.NewCompiler())
	require.NoError(t, err)
	return result
}

func chaos(payload string) app.Request {
	return app.Request{Type: "chaos.run", Payload: []byte(payload)}
}

// fields returns the wrong fields of an invalid input error.
func fields(t *testing.T, err error) []string {
	t.Helper()
	var target *kernel.Error
	require.True(t, errors.As(err, &target), "error = %v", err)
	require.Equal(t, kernel.KindInvalidInput, target.Kind)
	var names []string
	for _, field := range target.Fields {
		assert.NotEmpty(t, field.Message, field.Field)
		assert.NotContains(t, field.Message, "s3cr3t", field.Field)
		names = append(names, field.Field)
	}
	return names
}

// AC-011-02
func TestAC_011_02_UnknownType(t *testing.T) {
	for _, name := range []string{"", "email.send", "Chaos.run", "s3cr3t"} {
		_, err := registry(t).Check(app.Request{Type: name, Payload: []byte(`{}`)})
		assert.Equal(t, []string{"type"}, fields(t, err), name)
		if name != "" {
			assert.NotContains(t, err.Error(), name)
		}
	}
}

// AC-011-03
func TestAC_011_03_ValidPayload(t *testing.T) {
	for _, payload := range []string{
		`{}`,
		`{"sleep_ms":0,"fail_times":0}`,
		`{"sleep_ms":3600000,"fail_times":100,"fail_permanently":true,"panic":true,"ignore_cancellation":true}`,
	} {
		_, err := registry(t).Check(chaos(payload))
		assert.NoError(t, err, payload)
	}
}

// AC-011-04
func TestAC_011_04_InvalidPayload(t *testing.T) {
	for payload, want := range map[string][]string{
		``:                      {"payload"},
		`{`:                     {"payload"},
		`{} {}`:                 {"payload"},
		`[]`:                    {"payload"},
		`"s3cr3t"`:              {"payload"},
		`null`:                  {"payload"},
		`{"s3cr3t_field":1}`:    {"payload.s3cr3t_field"},
		`{"sleep_ms":"s3cr3t"}`: {"payload.sleep_ms"},
		`{"sleep_ms":1.5}`:      {"payload.sleep_ms"},
		`{"sleep_ms":-1}`:       {"payload.sleep_ms"},
		`{"sleep_ms":3600001}`:  {"payload.sleep_ms"},
		`{"fail_times":101}`:    {"payload.fail_times"},
		`{"panic":"s3cr3t"}`:    {"payload.panic"},
		`{"sleep_ms":-1,"panic":1,"other":true,"more":true}`: {
			"payload.more", "payload.other", "payload.panic", "payload.sleep_ms",
		},
	} {
		_, err := registry(t).Check(chaos(payload))
		got := fields(t, err)
		// The message may name an unknown field, but never repeats a value.
		slices.Sort(got)
		assert.Equal(t, want, got, payload)
	}
}

// AC-011-04, AC-011-06: every wrong field is reported at once.
func TestAC_011_04_PayloadAndOptionsTogether(t *testing.T) {
	retries := -1
	request := chaos(`{"panic":1}`)
	request.MaxRetries = &retries
	_, err := registry(t).Check(request)
	assert.Equal(t, []string{"max_retries", "payload.panic"}, fields(t, err))
}

// AC-011-05
func TestAC_011_05_Defaults(t *testing.T) {
	got, err := registry(t).Check(chaos(`{}`))
	require.NoError(t, err)
	assert.Equal(t, domain.Resolved{
		Priority: domain.PriorityDefault, Timeout: 5 * time.Minute, MaxRetries: 5,
	}, got)
}

// AC-011-06
func TestAC_011_06_ClientOptions(t *testing.T) {
	options := func(priority domain.Priority, timeout time.Duration, retries int) app.Request {
		request := chaos(`{}`)
		request.Priority, request.Timeout, request.MaxRetries = &priority, &timeout, &retries
		return request
	}
	for _, want := range []domain.Resolved{
		{Priority: domain.PriorityCritical, Timeout: time.Second, MaxRetries: 0},
		{Priority: domain.PriorityLow, Timeout: time.Hour, MaxRetries: 100},
	} {
		got, err := registry(t).Check(options(want.Priority, want.Timeout, want.MaxRetries))
		require.NoError(t, err)
		assert.Equal(t, want, got)
	}

	for name, tt := range map[string]struct {
		request app.Request
		field   string
	}{
		"unknown priority": {options("s3cr3t", time.Second, 0), "priority"},
		"zero timeout":     {options(domain.PriorityLow, 0, 0), "timeout_seconds"},
		"over the maximum": {options(domain.PriorityLow, time.Hour+time.Second, 0), "timeout_seconds"},
		"fraction":         {options(domain.PriorityLow, 1500*time.Millisecond, 0), "timeout_seconds"},
		"negative retries": {options(domain.PriorityLow, time.Second, -1), "max_retries"},
		"too many retries": {options(domain.PriorityLow, time.Second, 101), "max_retries"},
	} {
		_, err := registry(t).Check(tt.request)
		assert.Equal(t, []string{tt.field}, fields(t, err), name)
		assert.False(t, strings.Contains(err.Error(), "s3cr3t"), name)
	}
}

// AC-011-08
func TestAC_011_08_BrokenDeclaration(t *testing.T) {
	broken := func(change func(*domain.TaskType)) []domain.TaskType {
		taskType := domain.ChaosRun(5*time.Minute, 5)
		change(&taskType)
		return []domain.TaskType{taskType}
	}
	twice := domain.ChaosRun(5*time.Minute, 5)
	for name, types := range map[string][]domain.TaskType{
		"repeated name":    {twice, twice},
		"no name":          broken(func(tt *domain.TaskType) { tt.Name = "" }),
		"unknown runtime":  broken(func(tt *domain.TaskType) { tt.Runtime = "ruby" }),
		"unknown priority": broken(func(tt *domain.TaskType) { tt.DefaultPriority = "urgent" }),
		"no timeout":       broken(func(tt *domain.TaskType) { tt.DefaultTimeout = 0 }),
		"default over max": broken(func(tt *domain.TaskType) { tt.MaxTimeout = time.Minute }),
		"fraction":         broken(func(tt *domain.TaskType) { tt.MaxTimeout = time.Hour + time.Millisecond }),
		"retries":          broken(func(tt *domain.TaskType) { tt.DefaultMaxRetries = 101 }),
		"not json":         broken(func(tt *domain.TaskType) { tt.Schema = []byte(`{`) }),
		"invalid schema":   broken(func(tt *domain.TaskType) { tt.Schema = []byte(`{"type":"nothing"}`) }),
		"file reference":   broken(func(tt *domain.TaskType) { tt.Schema = []byte(`{"$ref":"file:///etc/hostname"}`) }),
		"web reference":    broken(func(tt *domain.TaskType) { tt.Schema = []byte(`{"$ref":"https://example.com/s.json"}`) }),
	} {
		_, err := app.NewRegistry(types, jsonschema.NewCompiler())
		assert.Error(t, err, name)
	}
}

func TestListIsSortedAndCopied(t *testing.T) {
	second := domain.ChaosRun(time.Minute, 1)
	second.Name = "aaa.first"
	result, err := app.NewRegistry(
		[]domain.TaskType{domain.ChaosRun(time.Minute, 1), second}, jsonschema.NewCompiler())
	require.NoError(t, err)
	list := result.List()
	require.Len(t, list, 2)
	assert.Equal(t, "aaa.first", list[0].Name)
	list[0].Schema[0] = 'x'
	assert.Equal(t, byte('{'), result.List()[0].Schema[0])
}
