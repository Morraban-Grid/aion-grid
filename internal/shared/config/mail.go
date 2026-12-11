package config

import (
	"errors"
	"fmt"
	"net"
	"net/mail"
	"strconv"
	"strings"
)

// Mail is the mail server and who the messages come from.
type Mail struct {
	Addr string // host:port
	From string
}

// LoadMail reads the settings of the mail server. The error names every wrong variable.
func LoadMail(lookup func(string) (string, bool)) (Mail, error) {
	l := &loader{lookup: lookup}
	settings := Mail{
		Addr: read(l, "AION_SMTP_ADDR", "127.0.0.1:1025", parseHostPort),
		From: read(l, "AION_SMTP_FROM", "aion@aion.localhost", parseAddress),
	}
	if err := errors.Join(l.errs...); err != nil {
		return Mail{}, fmt.Errorf("invalid configuration:\n%w", err)
	}
	return settings, nil
}

func parseHostPort(value string) (string, error) {
	host, port, err := net.SplitHostPort(value)
	number, portErr := strconv.Atoi(port)
	if err != nil || portErr != nil || host == "" || strings.Contains(host, "/") || number < 1 || number > 65535 {
		return "", errors.New("expected host:port")
	}
	return value, nil
}

func parseAddress(value string) (string, error) {
	address, err := mail.ParseAddress(value)
	if err != nil || address.Address != value {
		return "", errors.New("expected an email address without a name")
	}
	return value, nil
}
