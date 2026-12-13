package cron_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/scheduling/adapters/cron"
)

func at(t *testing.T, value string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339, value)
	require.NoError(t, err)
	return parsed
}

func TestAC_031_10_TicksFollowTheTimeZone(t *testing.T) {
	calendar := cron.New()
	cases := []struct{ expr, zone, after, want string }{
		{"0 9 * * *", "UTC", "2026-12-13T10:00:00Z", "2026-12-14T09:00:00Z"},
		{"0 9 * * *", "UTC", "2026-07-13T10:00:00Z", "2026-07-14T09:00:00Z"},
		{"0 9 * * *", "Europe/Madrid", "2026-12-13T10:00:00Z", "2026-12-14T08:00:00Z"},
		{"0 9 * * *", "Europe/Madrid", "2026-07-13T10:00:00Z", "2026-07-14T07:00:00Z"},
		{"*/15 * * * *", "UTC", "2026-12-13T10:00:00Z", "2026-12-13T10:15:00Z"},
		{"@hourly", "UTC", "2026-12-13T10:30:00Z", "2026-12-13T11:00:00Z"},
		{"@daily", "UTC", "2026-12-13T10:30:00Z", "2026-12-14T00:00:00Z"},
		{"@weekly", "UTC", "2026-12-13T10:30:00Z", "2026-12-20T00:00:00Z"},
		{"@monthly", "UTC", "2026-12-13T10:30:00Z", "2027-01-01T00:00:00Z"},
	}
	for _, c := range cases {
		next, err := calendar.Next(c.expr, c.zone, at(t, c.after))
		require.NoError(t, err, c.expr)
		assert.Equal(t, at(t, c.want), next, "%s %s after %s", c.expr, c.zone, c.after)
		assert.Equal(t, time.UTC, next.Location())
	}
}

func TestAC_031_02_Validation(t *testing.T) {
	calendar := cron.New()
	assert.Empty(t, calendar.Validate("0 9 * * 1-5", "Europe/Madrid"))
	for _, expr := range []string{"", "* * * *", "* * * * * *", "61 * * * *", "* 24 * * *", "@every 1h", "@yearly", "CRON_TZ=UTC * * * * *", "a b c d e"} {
		fields := calendar.Validate(expr, "UTC")
		require.Len(t, fields, 1, expr)
		assert.Equal(t, "cron_expr", fields[0].Field)
	}
	for _, zone := range []string{"Mars/Base", "Local", "", "UTC "} {
		fields := calendar.Validate("* * * * *", zone)
		require.Len(t, fields, 1, zone)
		assert.Equal(t, "timezone", fields[0].Field)
	}
	assert.Len(t, calendar.Validate("x", "y"), 2)
}
