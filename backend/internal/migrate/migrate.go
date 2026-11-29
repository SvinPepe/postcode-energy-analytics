// Package migrate applies each module's numbered SQL files once per database.
// Base schema.sql files only create missing tables; changes to existing tables
// go into migrations/NNN_name.sql so that databases on persistent volumes get them.
package migrate

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"path"
	"sort"
)

type Step struct{ ID, SQL string }

// WriteLock serializes bootstrap, demo resets and changes to data used by the
// stored monthly calculations.
const WriteLock = "SELECT pg_advisory_xact_lock(763215)"

// MustLoad reads migrations/*.sql from an embedded module directory in name order.
func MustLoad(module string, files fs.FS) []Step {
	names, err := fs.Glob(files, "migrations/*.sql")
	if err != nil {
		panic(err)
	}
	sort.Strings(names)
	steps := make([]Step, 0, len(names))
	for _, name := range names {
		body, err := fs.ReadFile(files, name)
		if err != nil {
			panic(err)
		}
		steps = append(steps, Step{ID: module + "/" + path.Base(name), SQL: string(body)})
	}
	return steps
}

// Apply runs steps that are not yet recorded. Call it inside the bootstrap
// transaction that holds the advisory lock, so a failed step rolls back whole.
func Apply(ctx context.Context, tx *sql.Tx, steps []Step) error {
	if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
    id text PRIMARY KEY,
    applied_at timestamptz NOT NULL DEFAULT now()
)`); err != nil {
		return err
	}
	for _, s := range steps {
		res, err := tx.ExecContext(ctx, "INSERT INTO schema_migrations(id) VALUES ($1) ON CONFLICT DO NOTHING", s.ID)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx, s.SQL); err != nil {
			return fmt.Errorf("migration %s: %w", s.ID, err)
		}
	}
	return nil
}
