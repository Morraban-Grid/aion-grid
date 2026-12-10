package ports

import (
	"context"

	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
)

// ObjectStorage keeps the files of the tasks (ADR-0103). A missing file is a not found error and
// a storage that does not answer is an unavailable one.
type ObjectStorage interface {
	// Put stores a file, replacing one with the same name, and returns its reference.
	Put(ctx context.Context, file domain.File) (reference string, err error)
	// Get returns a stored file. The caller closes its content.
	Get(ctx context.Context, reference string) (domain.Object, error)
	// Delete removes a file. A file that is not there is not an error.
	Delete(ctx context.Context, reference string) error
}
