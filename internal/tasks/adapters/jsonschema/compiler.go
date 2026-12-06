// Package jsonschema checks payloads with JSON Schema draft 2020-12.
package jsonschema

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	schemalib "github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/ports"
)

// resource is the name each schema is compiled under. Nothing is read from it.
const resource = "urn:aion:task-payload"

// Compiler is a ports.SchemaCompiler.
type Compiler struct{}

// NewCompiler returns a compiler that refuses references to files or the network.
func NewCompiler() Compiler { return Compiler{} }

type noLoader struct{}

func (noLoader) Load(string) (any, error) {
	return nil, errors.New("external references are not allowed")
}

// Compile prepares one schema.
func (Compiler) Compile(schema []byte) (ports.PayloadSchema, error) {
	document, err := schemalib.UnmarshalJSON(bytes.NewReader(schema))
	if err != nil {
		return nil, fmt.Errorf("read schema: %w", err)
	}
	compiler := schemalib.NewCompiler()
	compiler.DefaultDraft(schemalib.Draft2020)
	compiler.UseLoader(noLoader{})
	if err := compiler.AddResource(resource, document); err != nil {
		return nil, fmt.Errorf("add schema: %w", err)
	}
	compiled, err := compiler.Compile(resource)
	if err != nil {
		return nil, fmt.Errorf("compile schema: %w", err)
	}
	return payloadSchema{compiled}, nil
}

type payloadSchema struct{ schema *schemalib.Schema }

// Validate returns the wrong fields, sorted by name.
func (s payloadSchema) Validate(payload []byte) []kernel.FieldError {
	value, err := schemalib.UnmarshalJSON(bytes.NewReader(payload))
	if err != nil {
		return []kernel.FieldError{{Field: "payload", Message: "must be valid JSON"}}
	}
	err = s.schema.Validate(value)
	if err == nil {
		return nil
	}
	var invalid *schemalib.ValidationError
	if !errors.As(err, &invalid) {
		return []kernel.FieldError{{Field: "payload", Message: "does not fit the schema"}}
	}
	fields := collect(invalid, nil)
	slices.SortStableFunc(fields, func(a, b kernel.FieldError) int { return cmp.Compare(a.Field, b.Field) })
	return fields
}

// collect adds one field error for each leaf of the error tree. Messages are written here because
// the ones of the library repeat the values received.
func collect(err *schemalib.ValidationError, fields []kernel.FieldError) []kernel.FieldError {
	if len(err.Causes) > 0 {
		for _, cause := range err.Causes {
			fields = collect(cause, fields)
		}
		return fields
	}
	add := func(message string, path ...string) {
		name := strings.Join(append([]string{"payload"}, path...), ".")
		fields = append(fields, kernel.FieldError{Field: name, Message: message})
	}
	location := slices.Clip(err.InstanceLocation)
	switch problem := err.ErrorKind.(type) {
	case *kind.AdditionalProperties:
		for _, property := range problem.Properties {
			add("is not a known field", append(location, property)...)
		}
	case *kind.Required:
		for _, property := range problem.Missing {
			add("is required", append(location, property)...)
		}
	case *kind.Type:
		add("must be of type "+strings.Join(problem.Want, " or "), location...)
	case *kind.Minimum:
		add("must be at least "+problem.Want.RatString(), location...)
	case *kind.Maximum:
		add("must be at most "+problem.Want.RatString(), location...)
	default:
		add("does not fit the schema", location...)
	}
	return fields
}
