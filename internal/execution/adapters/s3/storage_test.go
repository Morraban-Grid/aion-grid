package s3adapter_test

import (
	"context"
	"strings"
	"testing"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	s3adapter "github.com/Morraban-Grid/aion-grid/internal/execution/adapters/s3"
	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

const accessKey, secretKey = "test-access", "not-a-real-secret"

func storageAt(t *testing.T, endpoint, secret, bucket string, maxFile int64) *s3adapter.Storage {
	t.Helper()
	storage, err := s3adapter.New(s3adapter.Options{
		Endpoint: endpoint, AccessKey: accessKey, SecretKey: secret, Bucket: bucket, MaxFile: maxFile,
	})
	require.NoError(t, err)
	return storage
}

func file(taskID kernel.ID, name, content string) domain.File {
	return domain.File{TaskID: taskID, Name: name, Size: int64(len(content)), Content: strings.NewReader(content)}
}

func assertKind(t *testing.T, kind kernel.Kind, err error, what ...any) {
	t.Helper()
	require.Error(t, err, what...)
	assert.Equal(t, kind, kernel.KindOf(err), what...)
}

// AC-020-03, AC-020-04, AC-020-07: nothing answers at this address, so a refusal that is not
// "unavailable" was made without calling the storage.
func TestAC_020_07_RefusedWithoutCallingTheStorage(t *testing.T) {
	storage := storageAt(t, "http://127.0.0.1:1", secretKey, "aion-files", 10)
	ctx, id := context.Background(), uuid.New()

	for _, bad := range []domain.File{
		file(id, "a/b", "x"), file(id, "..", "x"), file(id, "big", strings.Repeat("x", 11)),
		{TaskID: id, Name: "negative", Size: -1, Content: strings.NewReader("")},
		{TaskID: id, Name: "no-content", Size: 1},
		{TaskID: id, Name: "longer", Size: 0, Content: strings.NewReader("x")},
	} {
		_, err := storage.Put(ctx, bad)
		assertKind(t, kernel.KindInvalidInput, err, bad.Name)
	}
	for _, reference := range []string{"nothing", "s3://other/" + id.String() + "/a", "s3://aion-files/" + id.String() + "/.."} {
		_, err := storage.Get(ctx, reference)
		assertKind(t, kernel.KindInvalidInput, err, reference)
		assertKind(t, kernel.KindInvalidInput, storage.Delete(ctx, reference), reference)
	}
}
