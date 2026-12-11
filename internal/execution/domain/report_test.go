package domain_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
)

func validReport() domain.Report {
	return domain.Report{Title: "Title", Sections: []domain.Section{
		{Heading: "H", Paragraphs: []string{"P"}},
		{Table: &domain.Table{Columns: []string{"a", "b"}, Rows: [][]string{{"1", "2"}, {"3", "4"}}}},
	}}
}

// AC-023-02, AC-023-06
func TestReportCheck(t *testing.T) {
	require.NoError(t, validReport().Check())

	sections := make([]domain.Section, 51)
	for i := range sections {
		sections[i] = domain.Section{Paragraphs: []string{"p"}}
	}
	rows := make([][]string, 501)
	for i := range rows {
		rows[i] = []string{"x"}
	}
	for name, change := range map[string]func(*domain.Report){
		"no title":        func(r *domain.Report) { r.Title = "" },
		"line in title":   func(r *domain.Report) { r.Title = "a\nb" },
		"long title":      func(r *domain.Report) { r.Title = strings.Repeat("a", 201) },
		"no sections":     func(r *domain.Report) { r.Sections = nil },
		"many sections":   func(r *domain.Report) { r.Sections = sections },
		"empty section":   func(r *domain.Report) { r.Sections[0] = domain.Section{Heading: "only"} },
		"long heading":    func(r *domain.Report) { r.Sections[0].Heading = strings.Repeat("a", 201) },
		"empty paragraph": func(r *domain.Report) { r.Sections[0].Paragraphs = []string{""} },
		"long paragraph":  func(r *domain.Report) { r.Sections[0].Paragraphs = []string{strings.Repeat("a", 5001)} },
		"many paragraphs": func(r *domain.Report) { r.Sections[0].Paragraphs = make([]string, 51) },
		"no columns":      func(r *domain.Report) { r.Sections[1].Table.Columns = nil },
		"nine columns":    func(r *domain.Report) { r.Sections[1].Table.Columns = make([]string, 9) },
		"long column":     func(r *domain.Report) { r.Sections[1].Table.Columns[0] = strings.Repeat("a", 101) },
		"many rows":       func(r *domain.Report) { r.Sections[1].Table = &domain.Table{Columns: []string{"a"}, Rows: rows} },
		"long cell":       func(r *domain.Report) { r.Sections[1].Table.Rows[0][0] = strings.Repeat("a", 501) },
		"short row":       func(r *domain.Report) { r.Sections[1].Table.Rows[1] = []string{"only"} },
		"long row":        func(r *domain.Report) { r.Sections[1].Table.Rows[0] = []string{"1", "2", "3"} },
	} {
		report := validReport()
		change(&report)
		err := report.Check()
		require.Error(t, err, name)
		assert.NotContains(t, err.Error(), "only", name)
	}

	edge := validReport()
	edge.Title = strings.Repeat("ñ", 200)
	edge.Sections[0].Paragraphs = []string{strings.Repeat("ñ", 5000)}
	assert.NoError(t, edge.Check())
}
