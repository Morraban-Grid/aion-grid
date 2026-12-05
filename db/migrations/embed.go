// Package migrations holds the schema migrations of the Aion database.
package migrations

import "embed"

// Files are the goose migrations, included in the binary.
//
//go:embed *.sql
var Files embed.FS
