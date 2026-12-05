// Package db embeds the PostgreSQL schema migrations applied by internal/db.
package db

import "embed"

// Migrations holds migrations/*.sql, applied in lexical filename order.
//
//go:embed migrations/*.sql
var Migrations embed.FS
