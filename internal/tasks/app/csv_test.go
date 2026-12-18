package app_test

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/tasks/adapters/jsonschema"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/app"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/domain"
)

func csvRegistry(t *testing.T) *app.Registry {
	t.Helper()
	registry, err := app.NewRegistry([]domain.TaskType{domain.CSVProcess(4)}, jsonschema.NewCompiler())
	require.NoError(t, err)
	return registry
}

// AC-038-01
func TestAC_038_01_Declaration(t *testing.T) {
	got, known := csvRegistry(t).Lookup("csv.process")
	require.True(t, known)
	assert.Equal(t, domain.RuntimePython, got.Runtime)
	assert.Equal(t, domain.PriorityDefault, got.DefaultPriority)
	assert.Equal(t, 5*time.Minute, got.DefaultTimeout)
	assert.Equal(t, 30*time.Minute, got.MaxTimeout)
	assert.Equal(t, 4, got.DefaultMaxRetries)
	assert.True(t, json.Valid(got.Schema))
}

// AC-038-02
func TestAC_038_02_Payload(t *testing.T) {
	registry := csvRegistry(t)
	check := func(payload map[string]any) error {
		raw, err := json.Marshal(payload)
		require.NoError(t, err)
		_, err = registry.Check(app.Request{Type: "csv.process", Payload: raw})
		return err
	}
	column := func(name, kind string) map[string]any { return map[string]any{"name": name, "type": kind} }
	columns := func(n int) []any {
		all := make([]any, n)
		for i := range all {
			all[i] = column("c"+strconv.Itoa(i), "string")
		}
		return all
	}
	aggregations := func(n int) []any {
		all := make([]any, n)
		for i := range all {
			all[i] = map[string]any{"op": "count", "as": "n" + strconv.Itoa(i)}
		}
		return all
	}
	valid := func() map[string]any {
		return map[string]any{
			"input": "s3://aion-files/in/sales.csv", "delimiter": ";", "on_invalid": "skip",
			"columns":  []any{column("city", "string"), column("amount", "float"), column("day", "date")},
			"group_by": []any{"city"},
			"aggregations": []any{
				map[string]any{"op": "count", "as": "rows"},
				map[string]any{"op": "sum", "column": "amount", "as": "total"},
			},
		}
	}
	require.NoError(t, check(valid()))
	for name, change := range map[string]func(map[string]any){
		"only the required": func(p map[string]any) {
			delete(p, "delimiter")
			delete(p, "on_invalid")
			delete(p, "group_by")
			delete(p, "aggregations")
		},
		"required column": func(p map[string]any) { p["columns"].([]any)[0].(map[string]any)["required"] = true },
		"tab delimiter":   func(p map[string]any) { p["delimiter"] = "\t" },
		"50 columns":      func(p map[string]any) { p["columns"] = columns(50) },
		"20 aggregations": func(p map[string]any) { p["aggregations"] = aggregations(20) },
		"3 group columns": func(p map[string]any) { p["group_by"] = []any{"a", "b", "c"} },
	} {
		payload := valid()
		change(payload)
		assert.NoError(t, check(payload), name)
	}
	aggregation := func(p map[string]any, i int) map[string]any { return p["aggregations"].([]any)[i].(map[string]any) }
	for name, change := range map[string]func(map[string]any){
		"unknown property": func(p map[string]any) { p["extra"] = 1 },
		"no input":         func(p map[string]any) { delete(p, "input") },
		"not a reference":  func(p map[string]any) { p["input"] = "http://host/a.csv" },
		"no key":           func(p map[string]any) { p["input"] = "s3://aion-files" },
		"no columns":       func(p map[string]any) { delete(p, "columns") },
		"empty columns":    func(p map[string]any) { p["columns"] = []any{} },
		"51 columns":       func(p map[string]any) { p["columns"] = columns(51) },
		"empty name":       func(p map[string]any) { p["columns"] = []any{column("", "int")} },
		"unknown type":     func(p map[string]any) { p["columns"] = []any{column("a", "bool")} },
		"two characters":   func(p map[string]any) { p["delimiter"] = ";;" },
		"quote delimiter":  func(p map[string]any) { p["delimiter"] = `"` },
		"line delimiter":   func(p map[string]any) { p["delimiter"] = "\n" },
		"4 group columns":  func(p map[string]any) { p["group_by"] = []any{"a", "b", "c", "d"} },
		"21 aggregations":  func(p map[string]any) { p["aggregations"] = aggregations(21) },
		"unknown op":       func(p map[string]any) { aggregation(p, 0)["op"] = "median" },
		"count of column":  func(p map[string]any) { aggregation(p, 0)["column"] = "amount" },
		"sum of nothing":   func(p map[string]any) { delete(aggregation(p, 1), "column") },
		"no as":            func(p map[string]any) { delete(aggregation(p, 0), "as") },
		"on invalid":       func(p map[string]any) { p["on_invalid"] = "ignore" },
	} {
		payload := valid()
		change(payload)
		assert.Error(t, check(payload), name)
	}
}
