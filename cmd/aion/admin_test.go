package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeConsole answers with the texts it was given.
type fakeConsole struct {
	interactive bool
	secrets     []string
	line        string
	prompts     []string
}

func (f *fakeConsole) Interactive() bool { return f.interactive }

func (f *fakeConsole) Secret(_ context.Context, prompt string) (string, error) {
	f.prompts = append(f.prompts, prompt)
	if len(f.secrets) == 0 {
		return "", errors.New("interrupted")
	}
	next := f.secrets[0]
	f.secrets = f.secrets[1:]
	return next, nil
}

func (f *fakeConsole) Line() (string, error) { return f.line, nil }

func useConsole(t *testing.T, fake console) {
	t.Helper()
	before := passwordConsole
	passwordConsole = fake
	t.Cleanup(func() { passwordConsole = before })
}

// AC-040-03
func TestAC_040_03_ThePasswordIsAskedTwice(t *testing.T) {
	fake := &fakeConsole{interactive: true, secrets: []string{"a long passphrase", "a long passphrase"}}
	password, err := askPassword(t.Context(), fake)
	require.NoError(t, err)
	assert.Equal(t, "a long passphrase", password)
	assert.Len(t, fake.prompts, 2)

	for _, secrets := range [][]string{{"a long passphrase", "another passphrase"}, {"only one"}, {}} {
		_, err := askPassword(t.Context(), &fakeConsole{interactive: true, secrets: secrets})
		require.Error(t, err)
		assert.NotContains(t, err.Error(), "passphrase")
	}
}

// AC-040-04
func TestAC_040_04_OneLineOfTheStandardInput(t *testing.T) {
	for input, want := range map[string]string{
		"secret value\n": "secret value", "secret value\r\nmore\n": "secret value", "no end": "no end",
		"  kept  \n": "  kept  ", "\n": "",
	} {
		got, err := readLine(strings.NewReader(input))
		require.NoError(t, err, input)
		assert.Equal(t, want, got, input)
	}
	_, err := readLine(strings.NewReader(""))
	assert.Error(t, err)
	password, err := askPassword(t.Context(), &fakeConsole{line: "from the pipe"})
	require.NoError(t, err)
	assert.Equal(t, "from the pipe", password)
}

// AC-040-04, AC-040-11
func TestAC_040_04_TheCommandFailsWithoutThePassword(t *testing.T) {
	const secret = "a-very-secret-password"
	useConsole(t, &fakeConsole{line: secret})
	for name, c := range map[string]struct {
		args []string
		env  map[string]string
		code int
		text string
	}{
		"no email":        {[]string{"admin", "create"}, nil, 2, "usage"},
		"empty email":     {[]string{"admin", "create", "--email="}, nil, 2, "usage"},
		"password option": {[]string{"admin", "create", "--email", "a@b.co", "--password", secret}, nil, 2, "usage"},
		"extra argument":  {[]string{"admin", "create", "--email", "a@b.co", secret}, nil, 2, "usage"},
		"other action":    {[]string{"admin", "delete"}, nil, 2, "usage"},
		// AC-063-04: the option does not hide other errors.
		"if missing, database down": {[]string{"admin", "create", "--email", "a@b.co", "--if-missing"},
			map[string]string{"AION_DATABASE_URL": "postgres://u:p@127.0.0.1:1/aion?connect_timeout=1"}, 1, "aion admin"},
		"no database": {[]string{"admin", "create", "--email", "a@b.co"}, nil, 1, "AION_DATABASE_URL"},
		"database down": {[]string{"admin", "create", "--email", "a@b.co"},
			map[string]string{"AION_DATABASE_URL": "postgres://u:p@127.0.0.1:1/aion?connect_timeout=1"}, 1, "aion admin"},
	} {
		var stdout, stderr bytes.Buffer
		code := run(t.Context(), c.args, func(key string) (string, bool) { v, ok := c.env[key]; return v, ok }, &stdout, &stderr)
		assert.Equal(t, c.code, code, "%s: %s", name, stderr.String())
		assert.Contains(t, stderr.String(), c.text, name)
		assert.NotContains(t, stdout.String()+stderr.String(), secret, name)
	}
}
