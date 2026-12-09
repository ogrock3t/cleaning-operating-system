package migrations

import "embed"

// Files contains the golang-migrate SQL sources.
//
//go:embed *.up.sql *.down.sql
var Files embed.FS
