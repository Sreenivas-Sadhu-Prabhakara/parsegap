// Package store is the only package in this app that talks to SQLite. It
// implements the interface declared in backend/domain, which never sees
// anything in here.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"sort"

	"github.com/Sreenivas-Sadhu-Prabhakara/parsegap/db"
)

// migrationName matches NNNN_snake_case_description.sql and captures the
// four-digit version. A file that does not match is an error, not a file to
// skip: a migration the runner silently ignored is a schema change that never
// happened on somebody's machine.
var migrationName = regexp.MustCompile(`^([0-9]{4})_[a-z0-9_]+\.sql$`)

// Migrate applies the migrations that ship inside the binary.
func Migrate(ctx context.Context, sqlDB *sql.DB) ([]string, error) {
	return MigrateFS(ctx, sqlDB, db.Migrations, db.MigrationsDir, db.SchemaMigrationsDDL)
}

// MigrateFS applies every migration in dir that is not already recorded in
// schema_migrations, in ascending filename order, and returns the versions it
// applied.
//
// Three properties this function is built around:
//
//   - One transaction per file. Each migration runs inside a single BEGIN ...
//     COMMIT together with the ledger read that decided to run it and its own
//     INSERT INTO schema_migrations, so a failure rolls the whole file back and
//     the ledger and the schema can never disagree. A half-applied migration is
//     impossible. SQLite is one of the databases where this actually holds for
//     schema changes as well as for rows: a table made inside a rolled-back
//     transaction leaves nothing behind. The SQL files therefore contain no
//     BEGIN or COMMIT of their own.
//   - Idempotent at the runner level, and across processes. A second call
//     applies nothing and returns an empty slice. So does a second PROCESS
//     started at the same moment against the same fresh file: the decision
//     "is 0001 applied?" and the act of applying it are one transaction, taken
//     under the write lock (backend/store.DSN sets _txlock=immediate), so the
//     loser of the race re-reads a ledger that already names 0001 and applies
//     nothing. Checking the ledger outside the transaction, as an earlier
//     version of this file did, let two processes both decide to apply 0001 and
//     handed the loser a raw UNIQUE-constraint error on its first run.
//   - Forward-only. There are no down-migrations. A mistake is corrected by a
//     new numbered file, never by editing or renumbering an applied one.
func MigrateFS(ctx context.Context, sqlDB *sql.DB, fsys fs.FS, dir, ledgerDDL string) ([]string, error) {
	if _, err := sqlDB.ExecContext(ctx, ledgerDDL); err != nil {
		return nil, fmt.Errorf("create schema_migrations: %w", err)
	}

	files, err := migrationFiles(fsys, dir)
	if err != nil {
		return nil, err
	}

	var ran []string
	for _, f := range files {
		sqlText, err := fs.ReadFile(fsys, f.path)
		if err != nil {
			return ran, fmt.Errorf("read migration %s: %w", f.name, err)
		}
		applied, err := applyMigration(ctx, sqlDB, f.version, string(sqlText))
		if err != nil {
			return ran, fmt.Errorf("migration %s (%s): %w", f.version, f.name, err)
		}
		if applied {
			ran = append(ran, f.version)
		}
	}
	return ran, nil
}

type migrationFile struct {
	version string
	name    string
	path    string
}

// migrationFiles lists and validates the migrations in dir, sorted by filename.
// Because the version is a zero-padded four-digit prefix stored as text,
// lexical order and numeric order agree.
func migrationFiles(fsys fs.FS, dir string) ([]migrationFile, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil, fmt.Errorf("read migrations directory %q: %w", dir, err)
	}

	seen := make(map[string]string, len(entries))
	out := make([]migrationFile, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		m := migrationName.FindStringSubmatch(e.Name())
		if m == nil {
			return nil, fmt.Errorf("migration %q is not named NNNN_snake_case_description.sql", e.Name())
		}
		if first, dup := seen[m[1]]; dup {
			return nil, fmt.Errorf("migrations %q and %q share version %s", first, e.Name(), m[1])
		}
		seen[m[1]] = e.Name()
		out = append(out, migrationFile{version: m[1], name: e.Name(), path: path.Join(dir, e.Name())})
	}

	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out, nil
}

// versionApplied reads the ledger for one version INSIDE the caller's
// transaction. It is deliberately not a helper that takes a *sql.DB: a ledger
// read that happens outside the transaction that acts on it is the race this
// runner exists to avoid.
func versionApplied(ctx context.Context, tx *sql.Tx, version string) (bool, error) {
	var one int
	err := tx.QueryRowContext(ctx,
		`SELECT 1 FROM schema_migrations WHERE version = ?`, version).Scan(&one)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("read schema_migrations: %w", err)
	}
	return true, nil
}

// applyMigration checks the ledger, runs one file and records it, all in one
// transaction, and reports whether it ran. False with a nil error means the
// version was already in the ledger when the transaction opened.
//
// The whole file is handed to one ExecContext with no bind parameters, which
// modernc.org/sqlite executes statement by statement as written, so a migration
// is free to hold as many statements as it needs. The ledger row is written by
// a second, parameterised statement inside the same transaction.
func applyMigration(ctx context.Context, sqlDB *sql.DB, version, sqlText string) (bool, error) {
	ran := false
	err := withTx(ctx, sqlDB, func(tx *sql.Tx) error {
		done, err := versionApplied(ctx, tx, version)
		if err != nil {
			return err
		}
		if done {
			return nil
		}
		if _, err := tx.ExecContext(ctx, sqlText); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`,
			version, nowTimestamp()); err != nil {
			return fmt.Errorf("record in schema_migrations: %w", err)
		}
		ran = true
		return nil
	})
	return ran, err
}
