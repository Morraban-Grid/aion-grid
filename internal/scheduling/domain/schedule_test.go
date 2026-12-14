package domain_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/Morraban-Grid/aion-grid/internal/scheduling/domain"
)

var now = time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)

func TestAC_031_02_Names(t *testing.T) {
	assert.Nil(t, domain.CheckName("nightly"))
	assert.Nil(t, domain.CheckName(strings.Repeat("é", 100)))
	for _, name := range []string{"", "   ", strings.Repeat("a", 101), "system.retention", "a\x00b", "a\nb"} {
		assert.NotNil(t, domain.CheckName(name), name)
	}
	assert.Nil(t, domain.CheckPriority("low"))
	assert.NotNil(t, domain.CheckPriority("urgent"))
}

func TestAC_031_06_PauseAndResume(t *testing.T) {
	next := now.Add(time.Hour)
	s := domain.Schedule{NextFireAt: &next}
	assert.True(t, s.Pause())
	assert.True(t, s.Paused)
	assert.Nil(t, s.NextFireAt)
	assert.False(t, s.Pause())
	assert.True(t, s.Resume(next))
	assert.Equal(t, &next, s.NextFireAt)
	assert.False(t, s.Resume(next))
}

func TestAC_031_09_DueAndOnTime(t *testing.T) {
	tick := now.Add(-30 * time.Second)
	s := domain.Schedule{NextFireAt: &tick}
	assert.True(t, s.Due(now))
	assert.True(t, s.OnTime(now))
	s.Paused = true
	assert.False(t, s.Due(now)) // AC-031-14
	s.Paused = false
	late := now.Add(-2 * time.Minute)
	s.NextFireAt = &late
	assert.True(t, s.Due(now))
	assert.False(t, s.OnTime(now)) // AC-031-11
	future := now.Add(time.Second)
	s.NextFireAt = &future
	assert.False(t, s.Due(now))
}

func TestAC_031_09_FiredAndSkipped(t *testing.T) {
	tick, next := now.Add(-time.Second), now.Add(time.Minute)
	s := domain.Schedule{NextFireAt: &tick}
	s.Fired(next)
	assert.Equal(t, tick, *s.LastFiredAt)
	assert.Equal(t, next, *s.NextFireAt)
	later := next.Add(time.Minute)
	s.Skipped(later)
	assert.Equal(t, tick, *s.LastFiredAt)
	assert.Equal(t, later, *s.NextFireAt)
}
