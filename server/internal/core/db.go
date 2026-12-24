package core

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Connect opens the pool. Few connections, closed when idle: each one costs the database several
// MB of memory, and a request holds one for a millisecond or two.
func Connect(ctx context.Context, cfg *Config) (*pgxpool.Pool, error) {
	pc, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		return nil, errors.New("DATABASE_URL is not a valid Postgres address") // (the error would quote the password)
	}
	pc.MaxConns = int32(cfg.DBMaxConns)
	pc.MinConns = 0
	pc.MaxConnIdleTime = 5 * time.Minute
	pc.MaxConnLifetime = time.Hour
	pc.HealthCheckPeriod = time.Minute
	pc.ConnConfig.ConnectTimeout = 5 * time.Second
	pc.ConnConfig.RuntimeParams["timezone"] = "UTC"
	pc.ConnConfig.RuntimeParams["application_name"] = "pwb"
	pc.ConnConfig.RuntimeParams["jit"] = "off" // our queries take milliseconds; compiling one takes fifty
	pc.ConnConfig.Tracer = cfg.Tracer
	return pgxpool.NewWithConfig(ctx, pc)
}

// NoRows says that a query for one row found none.
func NoRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

// Violates says that a row breaks a rule of the database: "23505" unique, "23503" foreign key.
func Violates(err error, code string) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == code
}

// Printable is a text that the database can compare: it takes no NUL and no broken characters.
func Printable(s string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(s, "\ufffd"), "\x00", "\ufffd")
}
