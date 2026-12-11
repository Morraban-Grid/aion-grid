package config_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/shared/config"
)

// AC-022-09
func TestAC_022_09_Mail(t *testing.T) {
	mail, err := config.LoadMail(lookup(nil))
	require.NoError(t, err)
	assert.Equal(t, config.Mail{Addr: "127.0.0.1:1025", From: "aion@aion.localhost"}, mail)

	mail, err = config.LoadMail(lookup(map[string]string{"AION_SMTP_ADDR": "mail:25", "AION_SMTP_FROM": "no-reply@example.com"}))
	require.NoError(t, err)
	assert.Equal(t, config.Mail{Addr: "mail:25", From: "no-reply@example.com"}, mail)

	for _, bad := range []map[string]string{
		{"AION_SMTP_ADDR": "mail"}, {"AION_SMTP_ADDR": ":25"}, {"AION_SMTP_ADDR": "mail:0"}, {"AION_SMTP_ADDR": "mail:99999"},
		{"AION_SMTP_ADDR": "smtp://mail:25"},
		{"AION_SMTP_FROM": "nobody"}, {"AION_SMTP_FROM": "Aion <a@b.c>"}, {"AION_SMTP_FROM": "a@b.c\r\nBcc: d@e.f"},
	} {
		_, err := config.LoadMail(lookup(bad))
		require.Error(t, err, "%v", bad)
		for name := range bad {
			assert.Contains(t, err.Error(), name)
		}
	}
}
