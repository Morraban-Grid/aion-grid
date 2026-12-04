package kernel_test

import (
	"context"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel/kerneltest"
)

// AC-006-06
func TestAC_006_06_RealClockAndIDs(t *testing.T) {
	var clock kernel.Clock = kernel.SystemClock{}
	before := time.Now()
	now := clock.Now()
	assert.Equal(t, time.UTC, now.Location())
	assert.WithinDuration(t, before, now, time.Second)

	var ids kernel.IDGenerator = kernel.UUIDv7Generator{}
	previous := ids.NewID()
	for range 1000 {
		next := ids.NewID()
		assert.EqualValues(t, 7, next[6]>>4, "version")
		require.Less(t, previous.String(), next.String())
		previous = next
	}
}

// AC-006-07
func TestAC_006_07_TestDoubles(t *testing.T) {
	start := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	clock := kerneltest.NewClock(start)
	var _ kernel.Clock = clock
	assert.Equal(t, start, clock.Now())
	clock.Advance(time.Minute)
	assert.Equal(t, start.Add(time.Minute), clock.Now())
	clock.Set(start)
	assert.Equal(t, start, clock.Now())

	first, second := uuid.NewV7(), uuid.NewV7()
	ids := kerneltest.NewIDs(first, second)
	var _ kernel.IDGenerator = ids
	assert.Equal(t, first, ids.NewID())
	assert.Equal(t, second, ids.NewID())
	assert.Panics(t, func() { ids.NewID() })

	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			clock.Advance(time.Second)
			clock.Now()
		})
	}
	wg.Wait()
	assert.Equal(t, start.Add(50*time.Second), clock.Now())
}

// AC-006-08
func TestAC_006_08_Errors(t *testing.T) {
	kinds := []kernel.Kind{
		kernel.KindInvalidInput, kernel.KindUnauthenticated, kernel.KindForbidden,
		kernel.KindNotFound, kernel.KindConflict, kernel.KindRateLimited, kernel.KindInternal,
	}
	cause := errors.New("connection refused")
	for _, kind := range kinds {
		err := fmt.Errorf("outer: %w", kernel.WrapError(kind, "safe message", cause))
		var got *kernel.Error
		require.ErrorAs(t, err, &got)
		assert.Equal(t, kind, kernel.KindOf(err))
		assert.Equal(t, "safe message", got.Message)
		assert.ErrorIs(t, err, cause)
		assert.Contains(t, err.Error(), "connection refused")
		assert.NotContains(t, got.Message, "connection refused")
	}

	field := kernel.FieldError{Field: "priority", Message: "unknown"}
	err := fmt.Errorf("outer: %w", kernel.InvalidInput("bad task", field))
	var got *kernel.Error
	require.ErrorAs(t, err, &got)
	assert.Equal(t, kernel.KindInvalidInput, got.Kind)
	assert.Equal(t, []kernel.FieldError{field}, got.Fields)
	assert.Equal(t, "bad task", kernel.NewError(kernel.KindConflict, "bad task").Error())

	assert.Equal(t, kernel.KindInternal, kernel.KindOf(cause))
}

// AC-006-05: the context carries the fields; the logger test checks that they are written.
func TestCorrelationFields(t *testing.T) {
	assert.Empty(t, kernel.CorrelationFields(context.Background()))
	parent := kernel.WithTraceID(context.Background(), "trace-1")
	child := kernel.WithTaskID(parent, "task-1")
	assert.Len(t, kernel.CorrelationFields(parent), 1)
	assert.Len(t, kernel.CorrelationFields(child), 2)
}

// AC-006-09
func TestAC_006_09_KernelImports(t *testing.T) {
	const self = "github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	err := filepath.WalkDir(".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, spec := range file.Imports {
			name, err := strconv.Unquote(spec.Path.Value)
			require.NoError(t, err)
			standard := !strings.Contains(strings.Split(name, "/")[0], ".")
			assert.True(t, standard || strings.HasPrefix(name, self), "%s imports %s", path, name)
		}
		return nil
	})
	require.NoError(t, err)
}
