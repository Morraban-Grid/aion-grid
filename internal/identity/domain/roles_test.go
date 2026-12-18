package domain_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/Morraban-Grid/aion-grid/internal/identity/domain"
)

// AC-041-11
func TestAC_041_11_ScopesOfARole(t *testing.T) {
	read := []string{"tasks:read", "dlq:read", "schedules:read", "queues:read", "workers:read", "events:read"}
	write := []string{"tasks:write", "dlq:write", "schedules:write", "queues:write", "audit:read"}
	assert.ElementsMatch(t, read, domain.ScopesOf(domain.RoleViewer))
	assert.ElementsMatch(t, append(append([]string{}, read...), write...), domain.ScopesOf(domain.RoleAdmin))
	assert.Empty(t, domain.ScopesOf("root"))
}
