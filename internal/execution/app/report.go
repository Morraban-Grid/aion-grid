package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/execution/ports"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

const (
	reportFile        = "report.pdf"
	reportContentType = "application/pdf"
)

// ReportPDF is the handler of report.pdf (ADR-0106). The file has the same name in each attempt,
// so repeating it leaves one file.
type ReportPDF struct {
	Renderer ports.ReportRenderer
	Storage  ports.ObjectStorage
}

// Handle makes the PDF and stores it.
func (h ReportPDF) Handle(ctx context.Context, input domain.Input) (domain.Result, error) {
	var report domain.Report
	decoder := json.NewDecoder(bytes.NewReader(input.Payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&report); err != nil {
		return domain.Result{}, domain.Permanent(errors.New("the payload of report.pdf is not valid"))
	}
	if err := report.Check(); err != nil {
		return domain.Result{}, domain.Permanent(err)
	}

	document, err := h.Renderer.Render(ctx, report)
	if err != nil {
		return domain.Result{}, err
	}
	reference, err := h.Storage.Put(ctx, domain.File{
		TaskID: input.TaskID, Name: reportFile, ContentType: reportContentType,
		Size: int64(len(document.Content)), Content: bytes.NewReader(document.Content),
	})
	if err != nil {
		if kernel.KindOf(err) == kernel.KindInvalidInput {
			return domain.Result{}, domain.Permanent(err)
		}
		return domain.Result{}, err
	}
	result, err := json.Marshal(map[string]any{"file": reference, "pages": document.Pages, "size": len(document.Content)})
	if err != nil {
		return domain.Result{}, fmt.Errorf("write the result: %w", err)
	}
	return domain.Result{JSON: result, Refs: []string{reference}}, nil
}
