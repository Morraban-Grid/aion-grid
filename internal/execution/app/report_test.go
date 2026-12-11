package app_test

import (
	"context"
	"errors"
	"io"
	"testing"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/execution/app"
	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

type renderer struct {
	got domain.Report
	err error
}

func (r *renderer) Render(_ context.Context, report domain.Report) (domain.Document, error) {
	r.got = report
	return domain.Document{Content: []byte("%PDF-fake"), Pages: 3}, r.err
}

type storage struct {
	files map[string][]byte
	types map[string]string
	err   error
}

func (s *storage) Put(_ context.Context, file domain.File) (string, error) {
	if s.err != nil {
		return "", s.err
	}
	content, err := io.ReadAll(file.Content)
	if err != nil {
		return "", err
	}
	if int64(len(content)) != file.Size {
		return "", errors.New("size does not match")
	}
	reference := "s3://bucket/" + file.TaskID.String() + "/" + file.Name
	if s.files == nil {
		s.files, s.types = map[string][]byte{}, map[string]string{}
	}
	s.files[reference], s.types[reference] = content, file.ContentType
	return reference, nil
}

func (s *storage) Get(context.Context, string) (domain.Object, error) { return domain.Object{}, nil }
func (s *storage) Delete(context.Context, string) error               { return nil }

const reportPayload = `{"title":"T","sections":[{"heading":"H","paragraphs":["P"]},{"table":{"columns":["a"],"rows":[["1"]]}}]}`

// AC-023-03, AC-023-08
func TestReportStoresThePDF(t *testing.T) {
	r, s := &renderer{}, &storage{}
	id := uuid.New()
	input := domain.Input{TaskID: id, Type: "report.pdf", Payload: []byte(reportPayload)}
	for attempt := 1; attempt <= 2; attempt++ {
		input.Attempt = attempt
		result, err := app.ReportPDF{Renderer: r, Storage: s}.Handle(context.Background(), input)
		require.NoError(t, err)
		reference := "s3://bucket/" + id.String() + "/report.pdf"
		assert.JSONEq(t, `{"file":"`+reference+`","pages":3,"size":9}`, string(result.JSON))
		assert.Equal(t, []string{reference}, result.Refs)
		assert.Equal(t, "application/pdf", s.types[reference])
	}
	assert.Len(t, s.files, 1)
	assert.Equal(t, "T", r.got.Title)
	require.Len(t, r.got.Sections, 2)
	assert.Equal(t, []string{"a"}, r.got.Sections[1].Table.Columns)
}

// AC-023-02, AC-023-06
func TestReportBadPayloadIsPermanent(t *testing.T) {
	for _, bad := range []string{`[`, `{}`, `{"title":"secret","sections":[{"paragraphs":["p"]}],"x":1}`,
		`{"title":"secret","sections":[{"table":{"columns":["a","b"],"rows":[["only one"]]}}]}`} {
		r, s := &renderer{}, &storage{}
		_, err := app.ReportPDF{Renderer: r, Storage: s}.Handle(context.Background(),
			domain.Input{TaskID: uuid.New(), Payload: []byte(bad)})
		assert.True(t, domain.IsPermanent(err), bad)
		assert.NotContains(t, err.Error(), "secret")
		assert.NotContains(t, err.Error(), "only one")
		assert.Empty(t, s.files, bad)
	}
}

// AC-023-07
func TestReportStorageFailures(t *testing.T) {
	handle := func(s *storage, r *renderer) error {
		_, err := app.ReportPDF{Renderer: r, Storage: s}.Handle(context.Background(),
			domain.Input{TaskID: uuid.New(), Payload: []byte(reportPayload)})
		return err
	}
	down := kernel.NewError(kernel.KindUnavailable, "the storage does not answer")
	err := handle(&storage{err: down}, &renderer{})
	require.ErrorIs(t, err, down)
	assert.False(t, domain.IsPermanent(err))

	large := kernel.InvalidInput("the file is too large")
	err = handle(&storage{err: large}, &renderer{})
	require.ErrorIs(t, err, large)
	assert.True(t, domain.IsPermanent(err))

	broken := errors.New("cannot draw")
	err = handle(&storage{}, &renderer{err: broken})
	require.ErrorIs(t, err, broken)
	assert.False(t, domain.IsPermanent(err))
}
