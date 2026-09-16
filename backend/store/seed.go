package store

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"path"

	"github.com/Sreenivas-Sadhu-Prabhakara/parsegap/db"
)

// SeedMode says which seed layers to apply.
type SeedMode string

const (
	// SeedNone applies the reference seed only. This is what a real install
	// runs, every start.
	SeedNone SeedMode = "none"
	// SeedDemo applies the reference seed and then the demo seed. It is opt-in:
	// with SeedNone the demo tables stay empty.
	SeedDemo SeedMode = "demo"
)

// ParseSeedMode turns a flag value into a SeedMode. An unrecognised value is an
// error rather than a silent fallback, so a typo cannot quietly ship a database
// full of sample jobs.
func ParseSeedMode(s string) (SeedMode, error) {
	switch SeedMode(s) {
	case SeedNone:
		return SeedNone, nil
	case SeedDemo:
		return SeedDemo, nil
	default:
		return "", fmt.Errorf("unknown seed mode %q: use %q or %q", s, SeedNone, SeedDemo)
	}
}

// Seed file names inside the seed directory.
const (
	referenceSeedFile = "reference.sql"
	demoSeedFile      = "demo.sql"
)

// Seed applies the seeds that ship inside the binary.
func Seed(ctx context.Context, sqlDB *sql.DB, mode SeedMode) error {
	return SeedFS(ctx, sqlDB, db.Seeds, db.SeedDir, mode)
}

// SeedFS applies the two seed layers, in order, after all migrations.
//
//   - reference.sql is applied on EVERY start, in its own transaction. It holds
//     the defaults the app is useless without, so it is the product's
//     onboarding rather than test data. Every statement in it upserts on a
//     natural key under a provenance guard, so re-applying it leaves every value
//     identical, and a row the shopkeeper has edited is never reached.
//   - demo.sql is applied only under SeedDemo, after the reference seed. Its
//     rows are self-evidently fictional and are written as the shopkeeper's own
//     entries, not as defaults, so the reference seed never treats them as its
//     own.
//
// Each file gets its own transaction. The reference seed must be able to succeed
// even if a later demo seed fails.
func SeedFS(ctx context.Context, sqlDB *sql.DB, fsys fs.FS, dir string, mode SeedMode) error {
	if err := applySeedFile(ctx, sqlDB, fsys, path.Join(dir, referenceSeedFile)); err != nil {
		return err
	}
	if mode != SeedDemo {
		return nil
	}
	return applySeedFile(ctx, sqlDB, fsys, path.Join(dir, demoSeedFile))
}

func applySeedFile(ctx context.Context, sqlDB *sql.DB, fsys fs.FS, filePath string) error {
	sqlText, err := fs.ReadFile(fsys, filePath)
	if err != nil {
		return fmt.Errorf("read seed %s: %w", filePath, err)
	}
	err = withTx(ctx, sqlDB, func(tx *sql.Tx) error {
		_, execErr := tx.ExecContext(ctx, string(sqlText))
		return execErr
	})
	if err != nil {
		return fmt.Errorf("apply seed %s: %w", filePath, err)
	}
	return nil
}
