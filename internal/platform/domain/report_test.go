package domain_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/Morraban-Grid/aion-grid/internal/platform/domain"
)

// AC-007-04, AC-007-05
func TestNewReport(t *testing.T) {
	ready := domain.NewReport(map[string]bool{"postgres": true, "redis": true}, false)
	assert.Equal(t, domain.StatusOK, ready.Status)
	assert.Equal(t, map[string]domain.CheckStatus{"postgres": domain.CheckOK, "redis": domain.CheckOK}, ready.Checks)

	failed := domain.NewReport(map[string]bool{"postgres": true, "redis": false}, false)
	assert.Equal(t, domain.StatusUnavailable, failed.Status)
	assert.Equal(t, domain.CheckUnreachable, failed.Checks["redis"])
	assert.Equal(t, domain.CheckOK, failed.Checks["postgres"])

	assert.Equal(t, domain.StatusUnavailable, domain.NewReport(map[string]bool{"redis": true}, true).Status)
}
