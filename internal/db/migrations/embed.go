// Package migrations holds SQL migration files embedded at build time.
// Goose reads from this FS to apply schema changes on controller startup.
package migrations

import "embed"

// FS is the embedded file system containing all goose migration files.
//
//go:embed *.sql
var FS embed.FS
