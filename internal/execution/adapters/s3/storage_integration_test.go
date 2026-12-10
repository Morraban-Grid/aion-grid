//go:build integration

package s3adapter_test

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	s3adapter "github.com/Morraban-Grid/aion-grid/internal/execution/adapters/s3"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

const maxFile = 20 << 20 // above the 16 MiB where the client sends in parts

// seaweed starts SeaweedFS as make dev-deps does and returns its address.
func seaweed(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	container, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        "chrislusf/seaweedfs:4.56",
			Cmd:          []string{"mini", "-dir=/data", "-bucket=aion-files", "-admin.ui=false", "-webdav=false"},
			Env:          map[string]string{"AWS_ACCESS_KEY_ID": accessKey, "AWS_SECRET_ACCESS_KEY": secretKey},
			ExposedPorts: []string{"8333/tcp"},
			WaitingFor:   wait.ForListeningPort("8333/tcp").WithStartupTimeout(2 * time.Minute),
		},
		Started: true,
	})
	testcontainers.CleanupContainer(t, container)
	require.NoError(t, err)
	endpoint, err := container.PortEndpoint(ctx, "8333/tcp", "http")
	require.NoError(t, err)
	// The bucket is created after the port opens.
	probe := storageAt(t, endpoint, secretKey, "aion-files", maxFile)
	require.Eventually(t, func() bool {
		_, err := probe.Put(ctx, file(uuid.New(), "ready", "ok"))
		return err == nil
	}, time.Minute, 500*time.Millisecond)
	return endpoint
}

func read(t *testing.T, storage *s3adapter.Storage, reference string) (string, string) {
	t.Helper()
	object, err := storage.Get(context.Background(), reference)
	require.NoError(t, err)
	defer func() { _ = object.Content.Close() }()
	content, err := io.ReadAll(object.Content)
	require.NoError(t, err)
	assert.Equal(t, int64(len(content)), object.Size)
	return string(content), object.ContentType
}

// AC-020-01, AC-020-02, AC-020-04, AC-020-05, AC-020-06
func TestAC_020_01_02_04_05_06_Files(t *testing.T) {
	endpoint := seaweed(t)
	storage := storageAt(t, endpoint, secretKey, "aion-files", maxFile)
	ctx, id := context.Background(), uuid.New()

	report := file(id, "report.pdf", "first")
	report.ContentType = "application/pdf"
	reference, err := storage.Put(ctx, report)
	require.NoError(t, err)
	assert.Equal(t, "s3://aion-files/"+id.String()+"/report.pdf", reference)
	content, contentType := read(t, storage, reference)
	assert.Equal(t, "first", content)
	assert.Equal(t, "application/pdf", contentType)

	again, err := storage.Put(ctx, file(id, "report.pdf", "second"))
	require.NoError(t, err)
	assert.Equal(t, reference, again)
	content, contentType = read(t, storage, reference)
	assert.Equal(t, "second", content)
	assert.Equal(t, "application/pdf", contentType, "without a type SeaweedFS takes it from the extension")

	empty, err := storage.Put(ctx, file(id, "empty", ""))
	require.NoError(t, err)
	content, contentType = read(t, storage, empty)
	assert.Empty(t, content)
	assert.Equal(t, "application/octet-stream", contentType)

	big := bytes.Repeat([]byte("0123456789abcdef"), 18<<16) // 18 MiB, sent in parts
	large := file(id, "large", string(big))
	largeReference, err := storage.Put(ctx, large)
	require.NoError(t, err)
	content, _ = read(t, storage, largeReference)
	assert.True(t, content == string(big), "the same bytes")

	// Too large, shorter or longer than declared: refused, and no file is left.
	missing := "s3://aion-files/" + id.String() + "/"
	for name, declared := range map[string]struct {
		size    int64
		content string
	}{
		"huge": {maxFile + 1, strings.Repeat("x", maxFile+1)}, "short": {10, "abc"}, "long": {3, "abcdef"},
		"long-large": {17 << 20, strings.Repeat("x", 17<<20+1)}, "short-large": {18 << 20, strings.Repeat("x", 17<<20)},
	} {
		bad := file(id, name, declared.content)
		bad.Size = declared.size
		_, err := storage.Put(ctx, bad)
		assertKind(t, kernel.KindInvalidInput, err, name)
		_, err = storage.Get(ctx, missing+name)
		assertKind(t, kernel.KindNotFound, err, name)
	}

	_, err = storage.Get(ctx, missing+"never-stored")
	assertKind(t, kernel.KindNotFound, err)
	assert.NoError(t, storage.Delete(ctx, missing+"never-stored"))

	require.NoError(t, storage.Delete(ctx, reference))
	_, err = storage.Get(ctx, reference)
	assertKind(t, kernel.KindNotFound, err)
	content, _ = read(t, storage, empty)
	assert.Empty(t, content, "the other files stay")

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = storage.Get(cancelled, empty)
	assertKind(t, kernel.KindUnavailable, err)
	assert.ErrorIs(t, err, context.Canceled)
}

// AC-020-08
func TestAC_020_08_Unavailable(t *testing.T) {
	endpoint := seaweed(t)
	ctx, id := context.Background(), uuid.New()
	reference := "s3://aion-files/" + id.String() + "/a"
	for name, storage := range map[string]*s3adapter.Storage{
		"wrong secret": storageAt(t, endpoint, "another-fake-secret", "aion-files", maxFile),
		"closed port":  storageAt(t, "http://127.0.0.1:1", secretKey, "aion-files", maxFile),
		"no bucket":    storageAt(t, endpoint, secretKey, "no-such-bucket", maxFile),
	} {
		reference := reference
		if name == "no bucket" {
			reference = "s3://no-such-bucket/" + id.String() + "/a"
		}
		_, putErr := storage.Put(ctx, file(id, "a", "x"))
		_, putAgain := storage.Put(ctx, file(id, "a", "x"))
		assertKind(t, kernel.KindUnavailable, putAgain, name+": nothing creates the bucket")
		_, getErr := storage.Get(ctx, reference)
		for operation, err := range map[string]error{"put": putErr, "get": getErr, "delete": storage.Delete(ctx, reference)} {
			assertKind(t, kernel.KindUnavailable, err, name+" "+operation)
			var public *kernel.Error
			require.ErrorAs(t, err, &public)
			for _, hidden := range []string{"127.0.0.1", "localhost", "fake-secret", secretKey, accessKey} {
				assert.NotContains(t, public.Message, hidden, name+" "+operation)
			}
			assert.NotContains(t, err.Error(), secretKey)
		}
	}
}
