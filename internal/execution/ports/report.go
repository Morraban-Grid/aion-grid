package ports

import (
	"context"

	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
)

// ReportRenderer makes the PDF of a report. It never touches the storage, and no error repeats
// the content of the report.
type ReportRenderer interface {
	Render(ctx context.Context, report domain.Report) (domain.Document, error)
}
