// Package kerneltest provides a controllable clock and ID generator for tests. Both are safe for
// concurrent use.
package kerneltest

import (
	"sync"
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// Clock is a kernel.Clock that only moves when the test says so.
type Clock struct {
	mu  sync.Mutex
	now time.Time
}

// NewClock returns a clock stopped at now.
func NewClock(now time.Time) *Clock { return &Clock{now: now.UTC()} }

// Now returns the current time of the clock.
func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// Set moves the clock to now.
func (c *Clock) Set(now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = now.UTC()
}

// Advance moves the clock forward by d.
func (c *Clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// IDs is a kernel.IDGenerator that returns a fixed sequence.
type IDs struct {
	mu   sync.Mutex
	next []kernel.ID
}

// NewIDs returns a generator of the given IDs, in order.
func NewIDs(ids ...kernel.ID) *IDs { return &IDs{next: ids} }

// NewID returns the next ID. It panics when the sequence is exhausted.
func (g *IDs) NewID() kernel.ID {
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.next) == 0 {
		panic("kerneltest: no more IDs")
	}
	id := g.next[0]
	g.next = g.next[1:]
	return id
}
