// Package db carries the SQL that ships inside the binary.
//
// It exists as its own package because //go:embed cannot reach "../": the
// directives below must live beside the files they embed.
package db

import "embed"

// Migrations holds db/migrations/*.sql. The migration runner reads this
// directory, sorts by filename and applies each unapplied file once.
//
//go:embed migrations/*.sql
var Migrations embed.FS

// Seeds holds db/seed/*.sql: reference.sql, applied on every start, and
// demo.sql, applied only under --seed=demo.
//
//go:embed seed/*.sql
var Seeds embed.FS

// SchemaMigrationsDDL creates the migration ledger. The runner executes it
// before reading the ledger, so it is not itself a migration.
//
//go:embed schema_migrations.sql
var SchemaMigrationsDDL string

// MigrationsDir and SeedDir are the paths inside the embedded filesystems.
const (
	MigrationsDir = "migrations"
	SeedDir       = "seed"
)

// GrokLibrary holds db/grok: the pattern files this app ships, copied
// unmodified from logstash-patterns-core v4.3.4, together with that project's
// Apache-2.0 LICENSE and its NOTICE. db/grok/PROVENANCE.md says where each file
// came from.
//
// They are embedded as well as seeded because the seeded rows are meant to be
// editable and the files are not: a test in backend/store reads both and fails
// if a shipped definition has drifted from the line it was taken from, and the
// same files are what the corpus-compiles fixture runs through the engine.
//
//go:embed grok
var GrokLibrary embed.FS

// GrokDir is the path inside GrokLibrary.
const GrokDir = "grok"
