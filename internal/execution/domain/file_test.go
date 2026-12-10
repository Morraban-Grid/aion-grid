package domain_test

import (
	"strings"
	"testing"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

var (
	goodNames = []string{"a", "report.pdf", "A-1_b.2.csv", "...", ".hidden", strings.Repeat("x", 255)}
	badNames  = []string{"", ".", "..", "a/b", `a\b`, "a b", "ñ.pdf", "a\x00", "a?b", "a%2f", strings.Repeat("x", 256)}
)

// AC-020-03
func TestAC_020_03_Names(t *testing.T) {
	for _, name := range goodNames {
		assert.NoError(t, domain.CheckFileName(name), "%q", name)
	}
	for _, name := range badNames {
		err := domain.CheckFileName(name)
		require.Error(t, err, "%q", name)
		assert.Equal(t, kernel.KindInvalidInput, kernel.KindOf(err), "%q", name)
	}
}

// AC-020-01, AC-020-07
func TestAC_020_07_References(t *testing.T) {
	id := uuid.MustParse("0190f3c4-0000-7000-8000-000000000001")
	reference := domain.Reference{Bucket: "aion-files", TaskID: id, Name: "report.pdf"}
	text := "s3://aion-files/0190f3c4-0000-7000-8000-000000000001/report.pdf"
	assert.Equal(t, text, reference.String())
	parsed, err := domain.ParseReference(text, "aion-files")
	require.NoError(t, err)
	assert.Equal(t, reference, parsed)

	task := id.String()
	for _, bad := range []string{
		"", "report.pdf", "http://aion-files/" + task + "/a", "s3://aion-files", "s3://aion-files/" + task,
		"s3://aion-files/" + task + "/", "s3://other/" + task + "/a", "s3://aion-files/not-an-id/a",
		"s3://aion-files/" + task + "/a/b", "s3://aion-files/" + task + "/..", "s3://aion-files//a",
		"s3://aion-files/" + strings.ToUpper(task) + "/a", "S3://aion-files/" + task + "/a",
	} {
		_, err := domain.ParseReference(bad, "aion-files")
		require.Error(t, err, "%q", bad)
		assert.Equal(t, kernel.KindInvalidInput, kernel.KindOf(err), "%q", bad)
	}
}
