package app_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/tasks/adapters/jsonschema"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/app"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/domain"
)

func emailRegistry(t *testing.T) *app.Registry {
	t.Helper()
	registry, err := app.NewRegistry([]domain.TaskType{domain.EmailSend(3)}, jsonschema.NewCompiler())
	require.NoError(t, err)
	return registry
}

// AC-022-01
func TestAC_022_01_Declaration(t *testing.T) {
	got, known := emailRegistry(t).Lookup("email.send")
	require.True(t, known)
	assert.Equal(t, domain.RuntimeGo, got.Runtime)
	assert.Equal(t, domain.PriorityDefault, got.DefaultPriority)
	assert.Equal(t, 30*time.Second, got.DefaultTimeout)
	assert.Equal(t, 5*time.Minute, got.MaxTimeout)
	assert.Equal(t, 3, got.DefaultMaxRetries)
	assert.True(t, json.Valid(got.Schema))
}

// AC-022-02
func TestAC_022_02_Payload(t *testing.T) {
	registry := emailRegistry(t)
	check := func(payload map[string]any) error {
		raw, err := json.Marshal(payload)
		require.NoError(t, err)
		_, err = registry.Check(app.Request{Type: "email.send", Payload: raw})
		return err
	}
	valid := func() map[string]any {
		return map[string]any{"to": []string{"a@example.com"}, "subject": "Hello", "text": "Body"}
	}
	require.NoError(t, check(valid()))
	for _, good := range []func(map[string]any){
		func(p map[string]any) { p["html"] = "<p>Body</p>" },
		func(p map[string]any) {
			p["to"] = []string{"first.last+tag@sub.example.com", "o'neil@example.com", "x@localhost"}
		},
		func(p map[string]any) { p["subject"] = strings.Repeat("ñ", 200) },
	} {
		payload := valid()
		good(payload)
		assert.NoError(t, check(payload), "%v", payload)
	}

	ten := make([]string, 11)
	for i := range ten {
		ten[i] = "a@example.com"
	}
	for name, change := range map[string]func(map[string]any){
		"no to":              func(p map[string]any) { delete(p, "to") },
		"no subject":         func(p map[string]any) { delete(p, "subject") },
		"no text":            func(p map[string]any) { delete(p, "text") },
		"empty text":         func(p map[string]any) { p["text"] = "" },
		"empty html":         func(p map[string]any) { p["html"] = "" },
		"no recipient":       func(p map[string]any) { p["to"] = []string{} },
		"eleven":             func(p map[string]any) { p["to"] = ten },
		"not an address":     func(p map[string]any) { p["to"] = []string{"nobody"} },
		"two ats":            func(p map[string]any) { p["to"] = []string{"a@b@c"} },
		"with a name":        func(p map[string]any) { p["to"] = []string{"A <a@example.com>"} },
		"line in address":    func(p map[string]any) { p["to"] = []string{"a@example.com\r\nBcc: b@example.com"} },
		"newline at the end": func(p map[string]any) { p["to"] = []string{"a@example.com\n"} },
		"long address":       func(p map[string]any) { p["to"] = []string{strings.Repeat("a", 250) + "@example.com"} },
		"line in subject":    func(p map[string]any) { p["subject"] = "a\r\nBcc: b@example.com" },
		"newline in subject": func(p map[string]any) { p["subject"] = "a\n" },
		"empty subject":      func(p map[string]any) { p["subject"] = "" },
		"long subject":       func(p map[string]any) { p["subject"] = strings.Repeat("x", 201) },
		"unknown field":      func(p map[string]any) { p["from"] = "boss@example.com" },
	} {
		payload := valid()
		change(payload)
		assert.Error(t, check(payload), name)
	}
}
