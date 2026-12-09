package app

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/domain"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/ports"
)

// Registry knows the task types that exist (ADR-0059). It does not change after it is built.
type Registry struct {
	types map[string]registered
}

type registered struct {
	declaration domain.TaskType
	schema      ports.PayloadSchema
}

// NewRegistry checks every declaration and prepares its schema.
func NewRegistry(types []domain.TaskType, compiler ports.SchemaCompiler) (*Registry, error) {
	registry := &Registry{types: make(map[string]registered, len(types))}
	for _, declaration := range types {
		if err := declaration.Check(); err != nil {
			return nil, err
		}
		if _, exists := registry.types[declaration.Name]; exists {
			return nil, fmt.Errorf("task type %q is declared twice", declaration.Name)
		}
		schema, err := compiler.Compile(declaration.Schema)
		if err != nil {
			return nil, fmt.Errorf("task type %q: %w", declaration.Name, err)
		}
		declaration.Schema = bytes.Clone(declaration.Schema)
		registry.types[declaration.Name] = registered{declaration: declaration, schema: schema}
	}
	return registry, nil
}

// List returns every task type, sorted by name.
func (r *Registry) List() []domain.TaskType {
	list := make([]domain.TaskType, 0, len(r.types))
	for _, name := range slices.Sorted(maps.Keys(r.types)) {
		declaration := r.types[name].declaration
		declaration.Schema = bytes.Clone(declaration.Schema)
		list = append(list, declaration)
	}
	return list
}

// Lookup returns the declaration of a task type.
func (r *Registry) Lookup(name string) (domain.TaskType, bool) {
	registered, known := r.types[name]
	if !known {
		return domain.TaskType{}, false
	}
	declaration := registered.declaration
	declaration.Schema = bytes.Clone(declaration.Schema)
	return declaration, true
}

// Request is what a client asks for a new task.
type Request struct {
	Type    string
	Payload []byte
	domain.Options
}

// Check returns the values a new task gets, or an invalid input error naming every wrong field.
func (r *Registry) Check(request Request) (domain.Resolved, error) {
	taskType, known := r.types[request.Type]
	if !known {
		return domain.Resolved{}, kernel.InvalidInput("the task is not valid",
			kernel.FieldError{Field: "type", Message: "is not a registered task type"})
	}
	var fields []kernel.FieldError
	resolved, err := taskType.declaration.Resolve(request.Options)
	if err != nil {
		var invalid *kernel.Error
		if !errors.As(err, &invalid) {
			return domain.Resolved{}, err
		}
		fields = invalid.Fields
	}
	fields = append(fields, taskType.schema.Validate(request.Payload)...)
	if len(fields) > 0 {
		return domain.Resolved{}, kernel.InvalidInput("the task is not valid", fields...)
	}
	return resolved, nil
}
