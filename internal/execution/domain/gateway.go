package domain

import (
	"bytes"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// Slots tells how many jobs more a connected worker can take.
type Slots struct {
	ID   kernel.ID
	Free int
}

// ChooseWorker returns the worker with the most free slots; the lowest id wins a tie. It says false when
// no worker has a free slot (ADR-0128).
func ChooseWorker(candidates []Slots) (kernel.ID, bool) {
	var best Slots
	found := false
	for _, candidate := range candidates {
		if candidate.Free <= 0 {
			continue
		}
		if !found || candidate.Free > best.Free ||
			(candidate.Free == best.Free && bytes.Compare(candidate.ID[:], best.ID[:]) < 0) {
			best, found = candidate, true
		}
	}
	return best.ID, found
}
