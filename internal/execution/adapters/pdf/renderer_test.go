package pdf_test

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	lpdf "github.com/ledongthuc/pdf"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/execution/adapters/pdf"
	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
)

// pages reads the text of every page of a document back.
func pages(t *testing.T, document domain.Document) []string {
	t.Helper()
	require.True(t, bytes.HasPrefix(document.Content, []byte("%PDF-")))
	reader, err := lpdf.NewReader(bytes.NewReader(document.Content), int64(len(document.Content)))
	require.NoError(t, err)
	require.Equal(t, document.Pages, reader.NumPage())
	texts := make([]string, 0, reader.NumPage())
	for number := 1; number <= reader.NumPage(); number++ {
		text, err := reader.Page(number).GetPlainText(nil)
		require.NoError(t, err)
		texts = append(texts, text)
	}
	return texts
}

func render(t *testing.T, report domain.Report) domain.Document {
	t.Helper()
	document, err := pdf.New().Render(context.Background(), report)
	require.NoError(t, err)
	return document
}

// squash removes the white space, which depends on how the reader joins the lines.
func squash(text string) string { return strings.Join(strings.Fields(text), "") }

// AC-023-03
func TestRenderSmallReport(t *testing.T) {
	document := render(t, domain.Report{Title: "Monthly report", Sections: []domain.Section{
		{Heading: "Summary", Paragraphs: []string{"First paragraph.", "Second paragraph."}},
		{Heading: "Numbers", Table: &domain.Table{Columns: []string{"Name", "Total"}, Rows: [][]string{{"alpha", "10"}, {"beta", "20"}}}},
	}})
	assert.Equal(t, 1, document.Pages)
	text := squash(pages(t, document)[0])
	for _, want := range []string{"Monthlyreport", "Summary", "Firstparagraph.", "Secondparagraph.", "Numbers", "Name", "Total", "alpha", "20"} {
		assert.Contains(t, text, want)
	}
}

// AC-023-04
func TestRenderSeveralPages(t *testing.T) {
	rows := make([][]string, 300)
	for i := range rows {
		rows[i] = []string{fmt.Sprintf("row%03d", i), "value"}
	}
	paragraphs := make([]string, 40)
	for i := range paragraphs {
		paragraphs[i] = strings.Repeat("Long paragraph of words. ", 40)
	}
	document := render(t, domain.Report{Title: "Long", Sections: []domain.Section{
		{Paragraphs: paragraphs},
		{Table: &domain.Table{Columns: []string{"HEADERCOLUMN", "Other"}, Rows: rows}},
	}})
	texts := pages(t, document)
	require.Greater(t, len(texts), 3)
	total := len(texts)
	for i, text := range texts {
		assert.Contains(t, squash(text), fmt.Sprintf("%d/%d", i+1, total), "page %d", i+1)
	}
	// The header row opens every page that carries rows of the table.
	carrying := 0
	for _, text := range texts {
		if strings.Contains(text, "row") {
			carrying++
			assert.Contains(t, text, "HEADERCOLUMN")
		}
	}
	assert.Greater(t, carrying, 1)
	joined := squash(strings.Join(texts, ""))
	assert.Contains(t, joined, "row000")
	assert.Contains(t, joined, "row299")
}

// AC-023-04
func TestRenderWrapsLongWords(t *testing.T) {
	word := strings.Repeat("W", 600)
	document := render(t, domain.Report{Title: "Wrap", Sections: []domain.Section{
		{Paragraphs: []string{word}},
		{Table: &domain.Table{Columns: []string{"a", "b"}, Rows: [][]string{{word, strings.Repeat("Z", 400)}}}},
	}})
	joined := squash(strings.Join(pages(t, document), ""))
	// Every letter is there, once: 600 + 600 and the one of the title.
	assert.Equal(t, 1201, strings.Count(joined, "W"))
	assert.Equal(t, 400, strings.Count(joined, "Z"))
}

// AC-023-05
func TestRenderUnicode(t *testing.T) {
	document := render(t, domain.Report{Title: "Informe ñandú", Sections: []domain.Section{
		{Heading: "Ελληνικά", Paragraphs: []string{"Canción, acción, über — Кириллица"}},
		{Table: &domain.Table{Columns: []string{"Ω"}, Rows: [][]string{{"Привет"}}}},
	}})
	text := squash(pages(t, document)[0])
	for _, want := range []string{"Informeñandú", "Ελληνικά", "Canción,acción,über", "Кириллица", "Ω", "Привет"} {
		assert.Contains(t, text, want)
	}
}

// AC-023-05: what the font lacks is skipped, not an error.
func TestRenderSkipsMissingGlyphs(t *testing.T) {
	document := render(t, domain.Report{Title: "Emoji 😀 and 漢字", Sections: []domain.Section{{Paragraphs: []string{"ok 😀"}}}})
	assert.Contains(t, squash(pages(t, document)[0]), "Emoji")
}

// AC-023-03: the empty cells and tables without rows are fine.
func TestRenderEmptyParts(t *testing.T) {
	document := render(t, domain.Report{Title: "Empty", Sections: []domain.Section{
		{Table: &domain.Table{Columns: []string{"a", "b"}, Rows: [][]string{{"", ""}}}},
		{Table: &domain.Table{Columns: []string{"only"}, Rows: nil}},
	}})
	assert.Equal(t, 1, document.Pages)
}

func TestRenderStopsWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := pdf.New().Render(ctx, domain.Report{Title: "T", Sections: []domain.Section{{Paragraphs: []string{"p"}}}})
	require.ErrorIs(t, err, context.Canceled)
}

// The largest report that fits in a payload of 256 KiB is made well inside the timeout.
func TestRenderLargestReport(t *testing.T) {
	rows := make([][]string, 500)
	for i := range rows {
		rows[i] = []string{"cell 1 " + fmt.Sprint(i), "cell 2", "cell 3", "cell 4", "cell 5", "cell 6", "cell 7", "cell 8"}
	}
	document := render(t, domain.Report{Title: "Big", Sections: []domain.Section{
		{Table: &domain.Table{Columns: []string{"1", "2", "3", "4", "5", "6", "7", "8"}, Rows: rows}},
		{Paragraphs: []string{strings.Repeat("x y ", 1000)}},
	}})
	assert.Greater(t, document.Pages, 5)
}
