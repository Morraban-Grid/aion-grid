package app_test

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/execution/app"
	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
)

type mailer struct {
	sent []domain.Message
	err  error
}

func (m *mailer) Send(_ context.Context, message domain.Message) error {
	if m.err == nil {
		m.sent = append(m.sent, message)
	}
	return m.err
}

// AC-022-03, AC-022-04, AC-022-08
func TestEmailSendsOneMessage(t *testing.T) {
	m := &mailer{}
	id := uuid.New()
	input := domain.Input{TaskID: id, Type: "email.send", Attempt: 1,
		Payload: []byte(`{"to":["a@example.com","b@example.com"],"subject":"S","text":"T","html":"<b>H</b>"}`)}
	for attempt := 1; attempt <= 2; attempt++ {
		input.Attempt = attempt
		result, err := app.Email{Mailer: m}.Handle(context.Background(), input)
		require.NoError(t, err)
		assert.JSONEq(t, `{"message_id":"<`+id.String()+`@aion>","recipients":2}`, string(result.JSON))
	}
	want := domain.Message{ID: "<" + id.String() + "@aion>", To: []string{"a@example.com", "b@example.com"},
		Subject: "S", Text: "T", HTML: "<b>H</b>"}
	assert.Equal(t, []domain.Message{want, want}, m.sent)
}

// AC-022-06, AC-022-07, AC-022-10
func TestEmailFailures(t *testing.T) {
	good := []byte(`{"to":["a@example.com"],"subject":"S","text":"T"}`)
	temporary := errors.New("later")
	for name, cause := range map[string]error{"temporary": temporary, "permanent": domain.Permanent(errors.New("never"))} {
		_, err := app.Email{Mailer: &mailer{err: cause}}.Handle(context.Background(), domain.Input{TaskID: uuid.New(), Payload: good})
		require.ErrorIs(t, err, cause, name)
		assert.Equal(t, domain.IsPermanent(cause), domain.IsPermanent(err), name)
	}
	for _, bad := range []string{`[`, `{}`, `{"to":["secret@example.com"],"subject":"S","text":"T","x":1}`,
		`{"to":[],"subject":"S","text":"T"}`, `{"to":["a@b.c\r\nBcc: secret@d.e"],"subject":"S","text":"T"}`,
		`{"to":["a@b.c"],"subject":"secret\nx","text":"T"}`} {
		m := &mailer{}
		_, err := app.Email{Mailer: m}.Handle(context.Background(), domain.Input{TaskID: uuid.New(), Payload: []byte(bad)})
		assert.True(t, domain.IsPermanent(err), bad)
		assert.NotContains(t, err.Error(), "secret", bad)
		assert.Empty(t, m.sent, bad)
	}
}
