package app_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/tasks/adapters/jsonschema"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/app"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/domain"
)

func reportRegistry(t *testing.T) *app.Registry {
	t.Helper()
	registry, err := app.NewRegistry([]domain.TaskType{domain.ReportPDF(3)}, jsonschema.NewCompiler())
	require.NoError(t, err)
	return registry
}

// AC-023-01
func TestAC_023_01_Declaration(t *testing.T) {
	got, known := reportRegistry(t).Lookup("report.pdf")
	require.True(t, known)
	assert.Equal(t, domain.RuntimeGo, got.Runtime)
	assert.Equal(t, domain.PriorityDefault, got.DefaultPriority)
	assert.Equal(t, time.Minute, got.DefaultTimeout)
	assert.Equal(t, 10*time.Minute, got.MaxTimeout)
	assert.Equal(t, 3, got.DefaultMaxRetries)
	assert.True(t, json.Valid(got.Schema))
}

// AC-023-02
func TestAC_023_02_Payload(t *testing.T) {
	registry := reportRegistry(t)
	check := func(payload map[string]any) error {
		raw, err := json.Marshal(payload)
		require.NoError(t, err)
		_, err = registry.Check(app.Request{Type: "report.pdf", Payload: raw})
		return err
	}
	valid := func() map[string]any {
		return map[string]any{"title": "Report", "sections": []any{
			map[string]any{"heading": "H", "paragraphs": []string{"text"}},
			map[string]any{"table": map[string]any{"columns": []string{"a"}, "rows": [][]string{{"1"}}}},
		}}
	}
	section := func(p map[string]any, i int) map[string]any { return p["sections"].([]any)[i].(map[string]any) }
	table := func(p map[string]any) map[string]any { return section(p, 1)["table"].(map[string]any) }
	require.NoError(t, check(valid()))
	for name, change := range map[string]func(map[string]any){
		"long title": func(p map[string]any) { p["title"] = strings.Repeat("ñ", 200) },
		"unicode": func(p map[string]any) {
			section(p, 0)["paragraphs"] = []string{"Ελληνικά Кириллица áéíóú"}
		},
		"eight columns": func(p map[string]any) { table(p)["columns"] = make([]string, 8); table(p)["rows"] = [][]string{} },
		"no rows":       func(p map[string]any) { table(p)["rows"] = [][]string{} },
		"both":          func(p map[string]any) { section(p, 0)["table"] = table(p) },
		"no heading":    func(p map[string]any) { delete(section(p, 0), "heading") },
	} {
		payload := valid()
		change(payload)
		if name == "eight columns" {
			cols := make([]string, 8)
			for i := range cols {
				cols[i] = "c"
			}
			table(payload)["columns"] = cols
		}
		assert.NoError(t, check(payload), name)
	}

	many := make([]any, 51)
	for i := range many {
		many[i] = map[string]any{"paragraphs": []string{"p"}}
	}
	nine := make([]string, 9)
	rows := make([][]string, 501)
	for i := range nine {
		nine[i] = "c"
	}
	for i := range rows {
		rows[i] = []string{"x"}
	}
	for name, change := range map[string]func(map[string]any){
		"no title":        func(p map[string]any) { delete(p, "title") },
		"empty title":     func(p map[string]any) { p["title"] = "" },
		"line in title":   func(p map[string]any) { p["title"] = "a\nb" },
		"long title":      func(p map[string]any) { p["title"] = strings.Repeat("a", 201) },
		"no sections":     func(p map[string]any) { delete(p, "sections") },
		"zero sections":   func(p map[string]any) { p["sections"] = []any{} },
		"51 sections":     func(p map[string]any) { p["sections"] = many },
		"empty section":   func(p map[string]any) { p["sections"] = []any{map[string]any{"heading": "only"}} },
		"empty object":    func(p map[string]any) { p["sections"] = []any{map[string]any{}} },
		"empty paragraph": func(p map[string]any) { section(p, 0)["paragraphs"] = []string{""} },
		"long paragraph":  func(p map[string]any) { section(p, 0)["paragraphs"] = []string{strings.Repeat("a", 5001)} },
		"long heading":    func(p map[string]any) { section(p, 0)["heading"] = strings.Repeat("a", 201) },
		"51 paragraphs":   func(p map[string]any) { section(p, 0)["paragraphs"] = make([]string, 51) },
		"nine columns":    func(p map[string]any) { table(p)["columns"] = nine },
		"no columns":      func(p map[string]any) { table(p)["columns"] = []string{} },
		"long column":     func(p map[string]any) { table(p)["columns"] = []string{strings.Repeat("a", 101)} },
		"501 rows":        func(p map[string]any) { table(p)["rows"] = rows },
		"long cell":       func(p map[string]any) { table(p)["rows"] = [][]string{{strings.Repeat("a", 501)}} },
		"no rows field":   func(p map[string]any) { delete(table(p), "rows") },
		"unknown field":   func(p map[string]any) { p["color"] = "red" },
		"unknown section": func(p map[string]any) { section(p, 0)["page"] = 1 },
		"unknown table":   func(p map[string]any) { table(p)["style"] = "x" },
	} {
		payload := valid()
		change(payload)
		assert.Error(t, check(payload), name)
	}
}
