package domain_test

import (
	"errors"
	"fmt"
	"testing"
	"uuid"

	"github.com/stretchr/testify/assert"

	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

func id(n int) kernel.ID {
	parsed, err := uuid.Parse(fmt.Sprintf("00000000-0000-7000-8000-%012d", n))
	if err != nil {
		panic(err)
	}
	return parsed
}

// AC-036-06
func TestAC_036_06_TheWorkerWithMostFreeSlotsIsChosen(t *testing.T) {
	low, mid, high := id(1), id(2), id(3)
	chosen, ok := domain.ChooseWorker([]domain.Slots{{ID: mid, Free: 1}, {ID: high, Free: 4}, {ID: low, Free: 2}})
	assert.True(t, ok)
	assert.Equal(t, high, chosen)

	chosen, ok = domain.ChooseWorker([]domain.Slots{{ID: high, Free: 2}, {ID: low, Free: 2}, {ID: mid, Free: 2}})
	assert.True(t, ok)
	assert.Equal(t, low, chosen, "the lowest id wins a tie")
}

// AC-036-06
func TestAC_036_06_NoWorkerWithAFreeSlotIsNoChoice(t *testing.T) {
	_, ok := domain.ChooseWorker(nil)
	assert.False(t, ok)
	_, ok = domain.ChooseWorker([]domain.Slots{{ID: id(1), Free: 0}, {ID: id(2), Free: -1}})
	assert.False(t, ok)
}

// AC-036-10, AC-036-11
func TestTheErrorsOfTheGatewayAreUnavailable(t *testing.T) {
	assert.Equal(t, kernel.KindUnavailable, kernel.KindOf(domain.ErrNoWorker))
	assert.Equal(t, kernel.KindUnavailable, kernel.KindOf(domain.ErrWorkerLost))
	assert.True(t, errors.Is(domain.ErrWorkerLost, domain.ErrWorkerLost))
	assert.NotErrorIs(t, domain.ErrNoWorker, domain.ErrWorkerLost)
}
