package database_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/Morraban-Grid/aion-grid/internal/shared/database"
)

// AC-034-02
func TestAC_034_02_AfterCommitOutsideATransactionRunsAtOnce(t *testing.T) {
	ran := 0
	database.AfterCommit(context.Background(), func() { ran++ })
	assert.Equal(t, 1, ran)
}
