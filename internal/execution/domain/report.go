package domain

import (
	"errors"
	"strings"
	"unicode/utf8"
)

// The limits of a report (ADR-0106). They are the ones of the schema of report.pdf.
const (
	maxTitle        = 200
	maxSections     = 50
	maxHeading      = 200
	maxParagraphs   = 50
	maxParagraph    = 5000
	maxColumns      = 8
	maxColumnName   = 100
	maxRows         = 500
	maxCell         = 500
	errReportFormat = "the payload of report.pdf is not valid"
)

// Report is the content of a PDF: a title and sections.
type Report struct {
	Title    string    `json:"title"`
	Sections []Section `json:"sections"`
}

// Section has an optional heading, and paragraphs, a table or both.
type Section struct {
	Heading    string   `json:"heading"`
	Paragraphs []string `json:"paragraphs"`
	Table      *Table   `json:"table"`
}

// Table has a header and rows with as many cells as columns.
type Table struct {
	Columns []string   `json:"columns"`
	Rows    [][]string `json:"rows"`
}

// Document is a rendered report.
type Document struct {
	Content []byte
	Pages   int
}

// Check says whether the report is within its limits. The error never repeats the content.
func (r Report) Check() error {
	invalid := errors.New(errReportFormat)
	if !text(r.Title, 1, maxTitle) || strings.ContainsAny(r.Title, "\r\n") ||
		len(r.Sections) < 1 || len(r.Sections) > maxSections {
		return invalid
	}
	for _, section := range r.Sections {
		if !text(section.Heading, 0, maxHeading) || len(section.Paragraphs) > maxParagraphs ||
			(len(section.Paragraphs) == 0 && section.Table == nil) {
			return invalid
		}
		for _, paragraph := range section.Paragraphs {
			if !text(paragraph, 1, maxParagraph) {
				return invalid
			}
		}
		if section.Table != nil && !section.Table.valid() {
			return invalid
		}
	}
	return nil
}

func (t Table) valid() bool {
	if len(t.Columns) < 1 || len(t.Columns) > maxColumns || len(t.Rows) > maxRows {
		return false
	}
	for _, column := range t.Columns {
		if !text(column, 1, maxColumnName) {
			return false
		}
	}
	for _, row := range t.Rows {
		if len(row) != len(t.Columns) {
			return false
		}
		for _, cell := range row {
			if !text(cell, 0, maxCell) {
				return false
			}
		}
	}
	return true
}

// text checks the number of characters, not of bytes, and that it is valid UTF-8.
func text(value string, least, most int) bool {
	count := utf8.RuneCountInString(value)
	return utf8.ValidString(value) && count >= least && count <= most
}
