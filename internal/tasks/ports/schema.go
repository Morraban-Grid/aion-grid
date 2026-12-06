package ports

import "github.com/Morraban-Grid/aion-grid/internal/shared/kernel"

// SchemaCompiler prepares JSON Schemas. It never reads files or the network.
type SchemaCompiler interface {
	Compile(schema []byte) (PayloadSchema, error)
}

// PayloadSchema checks payloads against one schema. It is safe for concurrent use.
type PayloadSchema interface {
	// Validate returns the wrong fields, named payload or payload.<field>, without the values
	// received. It returns nothing for a payload that fits.
	Validate(payload []byte) []kernel.FieldError
}
