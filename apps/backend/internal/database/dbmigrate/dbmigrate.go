// Package dbmigrate applies the embedded migrations that have not run yet, each in its own transaction,
// under an advisory lock so two processes starting at once cannot apply the same file twice.
package dbmigrate

import (
	"context"
	"fmt"
	"io/fs"
	"sort"
	"strings"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/migrations"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/platform/sqldb"
)

const lockKey = 7_317_001 // arbitrary, fixed: identifies "mythlore migrations" in pg_advisory_lock

// Up applies pending migrations and returns the names it applied.
func Up(ctx context.Context, db *sqldb.DB) ([]string, error) {
	files, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil {
		return nil, err
	}
	sort.Strings(files)

	var applied []string
	err = db.WithTransaction(ctx, func(tx *sqldb.DB) error {
		// A transaction-scoped lock is released by the commit, even if this process dies mid-way.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, lockKey); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS public.schema_migrations (
			name text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
			return err
		}
		done, err := sqldb.All[struct {
			Name string `db:"name"`
		}](ctx, tx, `SELECT name FROM public.schema_migrations`)
		if err != nil {
			return err
		}
		have := map[string]bool{}
		for _, d := range done {
			have[d.Name] = true
		}
		for _, f := range files {
			name := strings.TrimSuffix(f, ".sql")
			if have[name] {
				continue
			}
			body, err := fs.ReadFile(migrations.FS, f)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, string(body)); err != nil {
				return fmt.Errorf("migration %s: %w", name, err)
			}
			if _, err := tx.Exec(ctx, `INSERT INTO public.schema_migrations (name) VALUES ($1)`, name); err != nil {
				return err
			}
			applied = append(applied, name)
		}
		return nil
	})
	return applied, err
}
