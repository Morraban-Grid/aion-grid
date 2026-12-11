package smtpadapter_test

import (
	"bufio"
	"context"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	smtpadapter "github.com/Morraban-Grid/aion-grid/internal/execution/adapters/smtp"
	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
)

// server is a small SMTP server that answers a command with what the test says.
type server struct {
	address string
	mu      sync.Mutex
	heard   []string
}

// serve answers "250 ok" except to the commands that start with a key of replies. An empty reply
// means no answer.
func serve(t *testing.T, replies map[string]string) *server {
	t.Helper()
	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	s := &server{address: listener.Addr().String()}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go s.talk(conn, replies)
		}
	}()
	return s
}

func (s *server) talk(conn net.Conn, replies map[string]string) {
	defer func() { _ = conn.Close() }()
	say := func(command, fallback string) bool {
		for prefix, reply := range replies {
			if strings.HasPrefix(command, prefix) {
				if reply == "" {
					return false
				}
				fallback = reply
			}
		}
		_, err := conn.Write([]byte(fallback + "\r\n"))
		return err == nil
	}
	lines := bufio.NewScanner(conn)
	if !say("CONNECT", "220 hello") {
		lines.Scan()
		return
	}
	data := false
	for lines.Scan() {
		line := lines.Text()
		s.mu.Lock()
		s.heard = append(s.heard, line)
		s.mu.Unlock()
		switch {
		case data && line == ".":
			data = false
			say("BODY", "250 ok")
		case data:
		case strings.HasPrefix(line, "DATA"):
			data = say(line, "354 go")
		case strings.HasPrefix(line, "QUIT"):
			say(line, "221 bye")
			return
		default:
			if !say(line, "250 ok") {
				lines.Scan()
				return
			}
		}
	}
}

func (s *server) saw(prefix string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, line := range s.heard {
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}
	return false
}

var message = domain.Message{ID: "<1@aion>", To: []string{"first@example.com", "second@example.com"},
	Subject: "secret subject", Text: "secret body"}

func send(t *testing.T, address string, timeout time.Duration) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return smtpadapter.New(address, "aion@aion.localhost").Send(ctx, message)
}

func hidesTheMessage(t *testing.T, err error) {
	t.Helper()
	for _, hidden := range []string{"first@", "second@", "secret"} {
		assert.NotContains(t, err.Error(), hidden)
	}
}

// AC-022-03
func TestSendsToEveryRecipient(t *testing.T) {
	s := serve(t, nil)
	require.NoError(t, send(t, s.address, 5*time.Second))
	for _, want := range []string{"MAIL FROM:<aion@aion.localhost>", "RCPT TO:<first@example.com>",
		"RCPT TO:<second@example.com>", "Message-ID: <1@aion>", "QUIT"} {
		assert.True(t, s.saw(want), want)
	}
}

// AC-022-06, AC-022-10
func TestAC_022_06_RetryableFailures(t *testing.T) {
	for name, replies := range map[string]map[string]string{
		"busy at connect": {"CONNECT": "421 busy"},
		"busy recipient":  {"RCPT TO:<second": "450 second@example.com is busy, secret"},
		"busy after body": {"BODY": "451 try later"},
		"silent":          {"MAIL": ""},
		"no greeting":     {"CONNECT": ""},
	} {
		s := serve(t, replies)
		began := time.Now()
		err := send(t, s.address, 500*time.Millisecond)
		require.Error(t, err, name)
		assert.False(t, domain.IsPermanent(err), name)
		assert.Less(t, time.Since(began), 3*time.Second, name)
		hidesTheMessage(t, err)
	}
	err := send(t, "127.0.0.1:1", time.Second)
	require.Error(t, err)
	assert.False(t, domain.IsPermanent(err))
}

// AC-022-07, AC-022-10
func TestAC_022_07_PermanentFailures(t *testing.T) {
	for name, replies := range map[string]map[string]string{
		"sender":    {"MAIL": "553 no"},
		"recipient": {"RCPT TO:<second": "550 second@example.com unknown, secret"},
		"data":      {"DATA": "554 no"},
		"message":   {"BODY": "552 too big"},
	} {
		s := serve(t, replies)
		err := send(t, s.address, 2*time.Second)
		require.Error(t, err, name)
		assert.True(t, domain.IsPermanent(err), name)
		hidesTheMessage(t, err)
		if name == "recipient" {
			assert.False(t, s.saw("DATA"), "no message is sent")
			assert.Contains(t, err.Error(), "550")
		}
	}
}
