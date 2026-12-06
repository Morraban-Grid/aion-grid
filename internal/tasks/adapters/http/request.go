package httpadapter

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/Morraban-Grid/aion-grid/internal/identity"
	"github.com/Morraban-Grid/aion-grid/internal/shared/api"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/app"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/domain"
)

const (
	submitPath = "/api/v1/tasks"
	keyHeader  = "Idempotency-Key"
	// commandKey holds the command read from a request.
	commandKey = "aion.tasks.submission"
	// bodyAllowance is what a body may hold besides the payload (ADR-0090).
	bodyAllowance = 16 * 1024
	maxKeyLength  = 255
)

// Middleware runs before the generated server.
type Middleware = gin.HandlerFunc

// ReadSubmission reads and checks a submission itself, because the generated code would ignore
// unknown fields and would not tell the wrong ones apart. Other requests pass.
func (h *Handler) ReadSubmission(c *gin.Context) {
	if c.Request.Method != http.MethodPost || c.FullPath() != submitPath {
		return
	}
	// The authentication of the identity module runs before this; without it nothing is stored.
	principal, authenticated := identity.PrincipalFrom(c.Request.Context())
	if !authenticated {
		api.WriteError(c, kernel.NewError(kernel.KindUnauthenticated, "The access token is missing or not valid."))
		return
	}
	key, err := readKey(c.Request.Header.Values(keyHeader))
	if err != nil {
		api.WriteError(c, err)
		return
	}
	mediaType, _, err := mime.ParseMediaType(c.GetHeader("Content-Type"))
	if err != nil || mediaType != "application/json" {
		api.WriteBadRequest(c, "The body has to be sent as application/json.")
		return
	}
	tooLarge := kernel.NewError(kernel.KindContentTooLarge,
		fmt.Sprintf("the payload may have at most %d bytes", h.maxPayload))
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, h.maxPayload+bodyAllowance))
	var overLimit *http.MaxBytesError
	if errors.As(err, &overLimit) {
		api.WriteError(c, tooLarge)
		return
	}
	var members map[string]json.RawMessage
	if err != nil || !utf8.Valid(body) || json.Unmarshal(body, &members) != nil || members == nil {
		api.WriteBadRequest(c, "The body has to be a JSON object.")
		return
	}
	if int64(len(members["payload"])) > h.maxPayload {
		api.WriteError(c, tooLarge)
		return
	}
	command, fields := parseCommand(members)
	if len(fields) > 0 {
		api.WriteError(c, kernel.InvalidInput("the task is not valid", fields...))
		return
	}
	command.ClientID, command.Key = principal.ClientID, key
	if command.BodyHash, err = hash(body); err != nil {
		api.WriteError(c, err)
		return
	}
	c.Set(commandKey, command)
	// The generated code decodes the body again; it has nothing left to do with it.
	c.Request.Body = io.NopCloser(strings.NewReader("{}"))
}

// readKey returns the idempotency key, or an empty string when there is none.
func readKey(values []string) (string, error) {
	if len(values) == 0 {
		return "", nil
	}
	visible := func(r rune) bool { return r < '!' || r > '~' }
	key := values[0]
	if len(values) > 1 || key == "" || len(key) > maxKeyLength || strings.ContainsFunc(key, visible) {
		return "", kernel.InvalidInput("the task is not valid", kernel.FieldError{
			Field: keyHeader, Message: "must be one value of 1 to 255 visible ASCII characters",
		})
	}
	return key, nil
}

// parseCommand checks that the body has only known fields with the right kind of value. Whether
// the values are allowed is decided by the application.
func parseCommand(members map[string]json.RawMessage) (app.SubmitCommand, []kernel.FieldError) {
	var command app.SubmitCommand
	var fields []kernel.FieldError
	wrong := func(field, message string) {
		fields = append(fields, kernel.FieldError{Field: field, Message: message})
	}
	for _, required := range []string{"type", "payload"} {
		if _, present := members[required]; !present {
			wrong(required, "is required")
		}
	}
	for _, name := range slices.Sorted(maps.Keys(members)) {
		raw := bytes.TrimSpace(members[name])
		switch name {
		case "type":
			if value, ok := text(raw); ok {
				command.Type = value
			} else {
				wrong(name, "must be a string")
			}
		case "payload":
			if len(raw) > 0 && raw[0] == '{' {
				command.Payload = raw
			} else {
				wrong(name, "must be an object")
			}
		case "priority":
			if value, ok := text(raw); ok {
				priority := domain.Priority(value)
				command.Priority = &priority
			} else {
				wrong(name, "must be a string")
			}
		case "process_at":
			value, ok := text(raw)
			at, err := time.Parse(time.RFC3339Nano, strings.ToUpper(value))
			if ok && err == nil {
				command.ProcessAt = &at
			} else {
				wrong(name, "must be an RFC 3339 time")
			}
		case "timeout_seconds":
			if n, ok := whole(raw); ok {
				timeout := time.Duration(n) * time.Second
				command.Timeout = &timeout
			} else {
				wrong(name, "must be a whole number")
			}
		case "max_retries":
			if n, ok := whole(raw); ok {
				retries := int(n)
				command.MaxRetries = &retries
			} else {
				wrong(name, "must be a whole number")
			}
		default:
			wrong(name, "is not a known field")
		}
	}
	return command, fields
}

// text returns a JSON string. null is not one.
func text(raw []byte) (string, bool) {
	var value string
	if len(raw) == 0 || raw[0] != '"' || json.Unmarshal(raw, &value) != nil {
		return "", false
	}
	return value, true
}

// whole returns a JSON number without fraction, limited to 32 bits: larger values are out of any
// allowed range anyway.
func whole(raw []byte) (int64, bool) {
	if len(raw) == 0 || (raw[0] != '-' && (raw[0] < '0' || raw[0] > '9')) {
		return 0, false
	}
	// A number too large for a float is returned as infinity, which the limits below handle.
	value, err := strconv.ParseFloat(string(raw), 64)
	if (err != nil && !errors.Is(err, strconv.ErrRange)) || value != math.Trunc(value) {
		return 0, false
	}
	return int64(min(max(value, math.MinInt32), math.MaxInt32)), true
}

// hash identifies the data of a body: spacing and the order of object fields do not change it,
// and numbers are kept as written (ADR-0089).
func hash(body []byte) (string, error) {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return "", fmt.Errorf("decode body: %w", err)
	}
	normal, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("encode body: %w", err)
	}
	sum := sha256.Sum256(normal)
	return hex.EncodeToString(sum[:]), nil
}
