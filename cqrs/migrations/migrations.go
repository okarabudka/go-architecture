// Package migrations embeds the SQL schema of the CQRS service: write model, outbox and read model.
package migrations

import "embed"

// FS holds the goose migrations.
//
//go:embed *.sql
var FS embed.FS
