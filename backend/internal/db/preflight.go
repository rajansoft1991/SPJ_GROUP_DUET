package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// StartHint says how to start the database on a developer's PC. It goes into Preflight's messages.
const StartHint = `on this PC run .\scripts\dev-db.ps1 start, or .\scripts\dev-db.ps1 init the first time`

// Preflight connects once before migrations, so a missing or misconfigured database stops the API with
// a message that says what to do instead of a driver error. It never prints the password.
func Preflight(ctx context.Context, url string) error {
	if url == "" {
		return errors.New(`DATABASE_URL is empty: set it in backend\.env; on this PC .\scripts\dev-db.ps1 init writes it`)
	}
	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		return fmt.Errorf("DATABASE_URL is not a valid PostgreSQL address: %w", err)
	}
	where := fmt.Sprintf("database %q as user %q at %s:%d", cfg.Database, cfg.User, cfg.Host, cfg.Port)
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	conn, err := pgx.ConnectConfig(cctx, cfg)
	if err == nil {
		return conn.Close(ctx)
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "28P01", "28000":
			return fmt.Errorf("PostgreSQL refused the sign-in for %s: check the password and user in DATABASE_URL in backend\\.env", where)
		case "3D000":
			return fmt.Errorf("PostgreSQL is running but %s does not exist. Create it (%s) or fix DATABASE_URL in backend\\.env", where, StartHint)
		}
		return fmt.Errorf("PostgreSQL answered with an error for %s: %s (code %s)", where, pgErr.Message, pgErr.Code)
	}
	return fmt.Errorf("cannot reach PostgreSQL for %s. Start it (%s) or fix DATABASE_URL in backend\\.env", where, StartHint)
}
