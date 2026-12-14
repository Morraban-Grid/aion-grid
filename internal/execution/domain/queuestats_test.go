package domain_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// AC-033-01: the eight queues come in a fixed order, with their runtime, priority and weight.
func TestAC_033_01_AllQueuesInOrder(t *testing.T) {
	queues := domain.AllQueues()
	var names []string
	for _, queue := range queues {
		names = append(names, queue.String())
	}
	assert.Equal(t, []string{
		"go.critical", "go.high", "go.default", "go.low", "py.critical", "py.high", "py.default", "py.low",
	}, names)
	assert.Equal(t, "go", queues[0].Runtime())
	assert.Equal(t, "python", queues[4].Runtime())
	assert.Equal(t, "critical", queues[0].Priority())
	assert.Equal(t, "low", queues[7].Priority())

	weights := domain.Weights{Critical: 8, High: 4, Default: 2, Low: 1}
	assert.Equal(t, 8, weights.Of("critical"))
	assert.Equal(t, 4, weights.Of("high"))
	assert.Equal(t, 2, weights.Of("default"))
	assert.Equal(t, 1, weights.Of("low"))
}

// AC-033-07: only the eight queues have a name; anything else is not found, whatever it holds.
func TestAC_033_07_ParseQueue(t *testing.T) {
	for _, name := range []string{"go.critical", "go.low", "py.default", "py.high"} {
		queue, err := domain.ParseQueue(name)
		require.NoError(t, err, name)
		assert.Equal(t, name, queue.String())
	}
	for _, name := range []string{"", "go", "go.", "go.urgent", "GO.default", "go.default ", "rust.default", "go.default\x00",
		"../etc", "go.default/../x", "python.default", "go.default;drop", "é"} {
		_, err := domain.ParseQueue(name)
		require.Error(t, err, name)
		assert.Equal(t, kernel.KindNotFound, kernel.KindOf(err), name)
	}
}
