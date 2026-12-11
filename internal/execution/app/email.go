package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"unicode/utf8"

	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/execution/ports"
)

const (
	maxRecipients    = 10
	maxSubjectLength = 200
)

// Email is the handler of email.send (ADR-0105). Repeating it sends the message again, with the
// same Message-ID.
type Email struct{ Mailer ports.Mailer }

type emailPayload struct {
	To      []string `json:"to"`
	Subject string   `json:"subject"`
	Text    string   `json:"text"`
	HTML    string   `json:"html"`
}

// Handle sends one message.
func (e Email) Handle(ctx context.Context, input domain.Input) (domain.Result, error) {
	payload, err := readEmail(input.Payload)
	if err != nil {
		return domain.Result{}, domain.Permanent(err)
	}
	message := domain.Message{
		ID: "<" + input.TaskID.String() + "@aion>", To: payload.To,
		Subject: payload.Subject, Text: payload.Text, HTML: payload.HTML,
	}
	if err := e.Mailer.Send(ctx, message); err != nil {
		return domain.Result{}, err
	}
	result, err := json.Marshal(map[string]any{"message_id": message.ID, "recipients": len(message.To)})
	if err != nil {
		return domain.Result{}, fmt.Errorf("write the result: %w", err)
	}
	return domain.Result{JSON: result}, nil
}

// readEmail checks the payload again: it never repeats a value of it.
func readEmail(raw []byte) (emailPayload, error) {
	invalid := errors.New("the payload of email.send is not valid")
	var payload emailPayload
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&payload); err != nil {
		return emailPayload{}, invalid
	}
	if len(payload.To) < 1 || len(payload.To) > maxRecipients || payload.Text == "" || payload.Subject == "" ||
		utf8.RuneCountInString(payload.Subject) > maxSubjectLength || strings.ContainsAny(payload.Subject, "\r\n") {
		return emailPayload{}, invalid
	}
	for _, to := range payload.To {
		if address, err := mail.ParseAddress(to); err != nil || address.Address != to {
			return emailPayload{}, invalid
		}
	}
	return payload, nil
}
