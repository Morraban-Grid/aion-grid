package asynqadapter

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

// envelopeVersion is the only version of the envelope that exists.
const envelopeVersion = 1

// Encode wraps the JSON payload of a task and its trace context into the payload that the broker
// carries: {"v":1,"payload":<the payload as it is>,"trace":"<text>"}. The payload is copied byte
// for byte; a worker of any runtime reads it with Decode or with a JSON library.
func Encode(payload []byte, trace string) ([]byte, error) {
	if len(payload) == 0 || !json.Valid(payload) {
		return nil, errors.New("the payload of a task has to be JSON")
	}
	quoted, err := json.Marshal(trace)
	if err != nil { // cannot happen: a string always encodes
		return nil, fmt.Errorf("encode the trace: %w", err)
	}
	var out bytes.Buffer
	fmt.Fprintf(&out, `{"v":%d,"payload":`, envelopeVersion)
	out.Write(payload)
	out.WriteString(`,"trace":`)
	out.Write(quoted)
	out.WriteByte('}')
	return out.Bytes(), nil
}

// Decode returns the payload and the trace context of an envelope. It refuses data that is empty,
// damaged, without payload, or of another version.
func Decode(data []byte) (payload []byte, trace string, err error) {
	var envelope struct {
		Version int             `json:"v"`
		Payload json.RawMessage `json:"payload"`
		Trace   string          `json:"trace"`
	}
	if len(data) == 0 {
		return nil, "", errors.New("the envelope is empty")
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		return nil, "", fmt.Errorf("the envelope is damaged: %w", err)
	}
	if envelope.Version != envelopeVersion {
		return nil, "", fmt.Errorf("the envelope has version %d, and only %d is known", envelope.Version, envelopeVersion)
	}
	if len(envelope.Payload) == 0 || string(envelope.Payload) == "null" {
		return nil, "", errors.New("the envelope has no payload")
	}
	return envelope.Payload, envelope.Trace, nil
}
