// Package migrate brings the database's tables up to date: numbered SQL files, each applied once.
// A file that has been released never changes; add a new one. The tables are also used by the first
// version of the program, so files only add things.
package migrate

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed sql/*.sql
var files embed.FS

const (
	baseline = "0001_baseline"
	// A file with this ending has one statement and runs outside a transaction, as CREATE INDEX
	// CONCURRENTLY must. When that is interrupted it leaves an invalid index; the next run removes it.
	concurrent = ".concurrent"
)

// lastDjango are the last migrations of the Django version that changed the tables.
var lastDjango = []string{"pwb.0008_add_pwbunit_engagement", "user.0003_add_plan_to_user", "team.0001_initial"}

// ErrOldDjango: a database that an older Django version made.
var ErrOldDjango = errors.New("this database was not fully migrated by the last Django version: deploy that version first, then this one")

// Up applies what is missing. Two processes at once take turns.
func Up(ctx context.Context, pool *pgxpool.Pool) error {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock(727275)`); err != nil {
		return err
	}
	defer func() { _, _ = conn.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock(727275)`) }()

	if _, err := conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS public.schema_migrations (name text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		return err
	}
	rows, err := conn.Query(ctx, `SELECT name FROM public.schema_migrations`)
	if err != nil {
		return err
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	done := map[string]bool{}
	for _, name := range names {
		done[name] = true
	}
	list, err := fs.Glob(files, "sql/*.sql") // sorted by name
	if err != nil {
		return err
	}
	for _, path := range list {
		name := strings.TrimSuffix(strings.TrimPrefix(path, "sql/"), ".sql")
		if done[name] {
			continue
		}
		data, err := files.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.HasSuffix(name, concurrent) {
			err = applyConcurrent(ctx, conn, name, string(data))
		} else {
			err = pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error { return apply(ctx, tx, name, string(data)) })
		}
		if err != nil {
			return fmt.Errorf("migration %s: %w", name, err)
		}
		slog.Info("migration applied", "name", name)
	}
	return nil
}

const note = `INSERT INTO public.schema_migrations (name) VALUES ($1)`

func apply(ctx context.Context, tx pgx.Tx, name, sql string) error {
	skip := false
	if name == baseline {
		var err error
		if skip, err = djangoMade(ctx, tx); err != nil {
			return err
		}
	}
	if !skip {
		if _, err := tx.Exec(ctx, sql); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, note, name)
	return err
}

func applyConcurrent(ctx context.Context, conn *pgxpool.Conn, name, sql string) error {
	rows, err := conn.Query(ctx, `SELECT quote_ident(n.nspname) || '.' || quote_ident(c.relname) FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid
		JOIN pg_namespace n ON n.oid = c.relnamespace WHERE NOT i.indisvalid AND position(c.relname IN $1) > 0`, sql)
	if err != nil {
		return err
	}
	broken, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, index := range broken {
		if _, err := conn.Exec(ctx, `DROP INDEX CONCURRENTLY IF EXISTS `+index); err != nil {
			return err
		}
	}
	if _, err := conn.Exec(ctx, sql); err != nil {
		return err
	}
	_, err = conn.Exec(ctx, note, name)
	return err
}

// djangoMade: the Django version made these tables already. It must have made all of them.
func djangoMade(ctx context.Context, tx pgx.Tx) (bool, error) {
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT to_regclass('public.django_migrations') IS NOT NULL`).Scan(&exists); err != nil || !exists {
		return false, err
	}
	var applied int
	err := tx.QueryRow(ctx, `SELECT count(*) FROM public.django_migrations WHERE app || '.' || name = ANY($1)`, lastDjango).Scan(&applied)
	if err == nil && applied < len(lastDjango) {
		err = ErrOldDjango
	}
	return true, err
}
