// Package smtpadapter is the Mailer of the execution module over plain SMTP (ADR-0105).
package smtpadapter

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/smtp"
	"net/textproto"
	"strings"
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
)

// permanentCode is the first reply code that retrying cannot change.
const permanentCode = 500

// Mailer sends messages through one server, without login or TLS.
type Mailer struct{ address, from string }

// New returns a mailer for the server at address (host:port) that sends as from.
func New(address, from string) *Mailer { return &Mailer{address: address, from: from} }

// Send opens a connection, sends the message and closes it. The context bounds all of it.
func (m *Mailer) Send(ctx context.Context, message domain.Message) error {
	content, err := m.compose(message)
	if err != nil {
		return fmt.Errorf("write the message: %w", err)
	}
	if err := m.deliver(ctx, message.To, content); err != nil {
		return public(ctx, err)
	}
	return nil
}

func (m *Mailer) deliver(ctx context.Context, to []string, content []byte) error {
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", m.address)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()

	host, _, err := net.SplitHostPort(m.address)
	if err != nil {
		return err
	}
	client, err := smtp.NewClient(conn, host)
	if err != nil {
		return err
	}
	if err := client.Mail(m.from); err != nil {
		return err
	}
	for _, recipient := range to {
		if err := client.Rcpt(recipient); err != nil {
			return err
		}
	}
	data, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := data.Write(content); err != nil {
		return err
	}
	if err := data.Close(); err != nil {
		return err
	}
	_ = client.Quit() // the server already took the message
	return nil
}

// public keeps only what cannot repeat an address: the answer of a server may carry one.
func public(ctx context.Context, err error) error {
	var reply *textproto.Error
	switch {
	case errors.As(err, &reply):
		refused := fmt.Errorf("the mail server refused the message (code %d)", reply.Code)
		if reply.Code >= permanentCode {
			return domain.Permanent(refused)
		}
		return refused
	case ctx.Err() != nil:
		return fmt.Errorf("the mail server did not answer in time: %w", ctx.Err())
	default:
		return errors.New("the mail server could not be reached or closed the connection")
	}
}

// compose writes the message. Bodies are quoted-printable so that any text and long lines arrive
// unchanged.
func (m *Mailer) compose(message domain.Message) ([]byte, error) {
	var out bytes.Buffer
	// A long subject is written as several encoded words, one in each line.
	subject := strings.ReplaceAll(mime.QEncoding.Encode("utf-8", message.Subject), "?= =?", "?=\r\n =?")
	fmt.Fprintf(&out, "From: <%s>\r\nTo: <%s>\r\nSubject: %s\r\nDate: %s\r\nMessage-ID: %s\r\nMIME-Version: 1.0\r\n",
		m.from, strings.Join(message.To, ">,\r\n <"), subject, time.Now().Format(time.RFC1123Z), message.ID)

	if message.HTML == "" {
		out.WriteString("Content-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n")
		err := encode(&out, message.Text)
		return out.Bytes(), err
	}
	parts := multipart.NewWriter(&out)
	fmt.Fprintf(&out, "Content-Type: multipart/alternative; boundary=%q\r\n\r\n", parts.Boundary())
	// The last version is the one that a reader prefers.
	for _, part := range []struct{ kind, body string }{{"text/plain", message.Text}, {"text/html", message.HTML}} {
		writer, err := parts.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {part.kind + "; charset=utf-8"},
			"Content-Transfer-Encoding": {"quoted-printable"},
		})
		if err != nil {
			return nil, err
		}
		if err := encode(writer, part.body); err != nil {
			return nil, err
		}
	}
	err := parts.Close()
	return out.Bytes(), err
}

func encode(to io.Writer, text string) error {
	writer := quotedprintable.NewWriter(to)
	if _, err := io.WriteString(writer, text); err != nil {
		return err
	}
	return writer.Close()
}
