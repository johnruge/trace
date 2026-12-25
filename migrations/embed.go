// Package migrations holds the SQL files that create and change the database.
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
