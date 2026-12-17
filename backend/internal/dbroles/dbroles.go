// Package dbroles keeps the database logins apart (F10): the owner runs migrations, the runtime
// login serves the API with row-level reads and writes only, and the maintenance login takes and
// restores backups by acting as the owner. deploy/db-roles.sql creates the logins once; every
// release refuses a separate runtime login with more than row rights before it changes anything
// (Check), then grants it what it needs (Grant), and every start checks that it holds nothing more
// (Inspect). With separate logins, superuser, database or object ownership is refused too.
package dbroles

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

// readOnlyTables are tables the runtime login may read but never write: the release records and
// the record of a restore whose release has not finished (migration 00043), and the record of the
// demo organisation that only the release's demo seed writes (migration 00046).
var readOnlyTables = []string{"goose_db_version", "release_state", "release_log", "restore_pending", "demo_installations"}

// appendOnlyTables may be added to but not changed or emptied by the runtime login.
var appendOnlyTables = []string{"audit_log"}

// UserOf returns the login named in a PostgreSQL connection URL, or "" when there is none.
func UserOf(url string) string {
	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		return ""
	}
	return cfg.User
}

// Grant gives the runtime login exactly what the serving API needs, from a connection acting as
// the schema owner: row reads and writes on the application's tables (the release records read
// only, the audit trail append only), its sequences, and the erp_app role every business
// transaction switches to. It refuses a login that holds more than that.
func Grant(ctx context.Context, conn *pgx.Conn, runtime string) error {
	if runtime == "" {
		return errors.New("no runtime login given")
	}
	var current string
	if err := conn.QueryRow(ctx, `SELECT current_user`).Scan(&current); err != nil {
		return err
	}
	if current == runtime {
		return nil // one login for everything (no MIGRATION_DATABASE_URL): nothing to separate
	}
	var exists bool
	if err := conn.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = $1)`, runtime).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("the runtime login %q in DATABASE_URL does not exist; create it with deploy/db-roles.sql (docs/DATABASE_ROLES.md)", runtime)
	}
	r := pgx.Identifier{runtime}.Sanitize()
	stmts := []string{
		`GRANT USAGE ON SCHEMA public TO ` + r,
		`GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO ` + r,
		`GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO ` + r,
		`REVOKE TRUNCATE, REFERENCES, TRIGGER ON ALL TABLES IN SCHEMA public FROM ` + r,
		`REVOKE INSERT, UPDATE, DELETE ON ` + idents(readOnlyTables) + ` FROM ` + r,
		`REVOKE UPDATE, DELETE ON ` + idents(appendOnlyTables) + ` FROM ` + r,
		`GRANT erp_app TO ` + r,
		// erp_app, the role company transactions switch to, never writes the release records
		// and only adds to the audit trail (migration 00042 does the same once for every
		// installation).
		`REVOKE INSERT, UPDATE, DELETE, TRUNCATE ON ` + idents(readOnlyTables) + ` FROM erp_app`,
		`REVOKE UPDATE, DELETE, TRUNCATE ON ` + idents(appendOnlyTables) + ` FROM erp_app`,
		// Tables and sequences the owner creates in later releases reach erp_app as they did
		// with one login (migration 00005). Set again here because a restore replaces schema
		// public, and with it the default privileges kept for it.
		`ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO erp_app`,
		`ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT USAGE, SELECT ON SEQUENCES TO erp_app`,
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after commit
	for _, s := range stmts {
		if _, err := tx.Exec(ctx, s); err != nil {
			return fmt.Errorf("grant the runtime login %q: %w", runtime, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	st, err := inspectRole(ctx, conn, runtime)
	if err != nil {
		return err
	}
	return st.Problem(true)
}

// Check refuses, before the release changes anything, a login setup the release must not run with.
// It changes nothing.
//
//   - No runtime login (DATABASE_URL empty or not a connection string): always refused.
//   - Separate logins (separate: MIGRATION_DATABASE_URL or MAINTENANCE_DATABASE_URL differs from
//     DATABASE_URL, the same rule the serving API applies): the release must not run as the
//     runtime login, must run as a login that owns the database or is a superuser (the owner, or
//     the maintenance login acting as the owner), and the runtime login must hold no more than row
//     rights, the owner's rights included (R1-5, R2-2).
//   - One login for everything (not separate, the connection's own login is the runtime login):
//     passes, as before F10.
func Check(ctx context.Context, conn *pgx.Conn, runtime string, separate bool) error {
	if runtime == "" {
		return errors.New("DATABASE_URL names no login (it is empty or not a valid connection string), so the runtime login is unknown. Nothing was changed")
	}
	var current string
	var exists, owner bool
	if err := conn.QueryRow(ctx, `SELECT current_user, EXISTS (SELECT 1 FROM pg_roles WHERE rolname = $1),
		(SELECT rolsuper FROM pg_roles WHERE rolname = current_user)
		OR (SELECT pg_get_userbyid(datdba) FROM pg_database WHERE datname = current_database()) = current_user`, runtime).Scan(&current, &exists, &owner); err != nil {
		return err
	}
	if current == runtime {
		if separate {
			return fmt.Errorf("separate logins are configured (MIGRATION_DATABASE_URL or MAINTENANCE_DATABASE_URL differs from DATABASE_URL), "+
				"but the release would run as the runtime login %q. Set MIGRATION_DATABASE_URL to the schema owner's login (docs/DATABASE_ROLES.md). Nothing was changed", runtime)
		}
		return nil
	}
	if !owner {
		return fmt.Errorf("the release would run as %q, which neither owns the database nor is a superuser; set MIGRATION_DATABASE_URL to the schema owner's login "+
			"(docs/DATABASE_ROLES.md). Nothing was changed", current)
	}
	if !exists {
		return fmt.Errorf("the runtime login %q in DATABASE_URL does not exist; create it with deploy/db-roles.sql (docs/DATABASE_ROLES.md). Nothing was changed", runtime)
	}
	st, err := inspectRole(ctx, conn, runtime)
	if err != nil {
		return err
	}
	if err := st.Problem(true); err != nil {
		return fmt.Errorf("%w. Nothing was changed", err)
	}
	return nil
}

func idents(names []string) string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = pgx.Identifier{n}.Sanitize()
	}
	return strings.Join(out, ", ")
}

// Status describes the login a connection serves with.
type Status struct {
	Role string
	// Owner is true when the login is a superuser, owns the database or owns objects in it: one
	// login for everything, as before F10. Allowed only when the logins are not separate, and
	// every start says so. OwnerWhy says which.
	Owner    bool
	OwnerWhy []string
	// Excess lists rights a runtime login must not have. Empty for a least-privilege login.
	Excess []string
}

// Problem returns an error when the runtime login holds more than it should. With separate logins
// (separate true) the owner's rights count too; with one login for everything an owner is
// accepted as before F10.
func (s Status) Problem(separate bool) error {
	excess := s.Excess
	if separate {
		excess = append(append([]string{}, s.OwnerWhy...), excess...)
	} else if s.Owner {
		return nil
	}
	if len(excess) == 0 {
		return nil
	}
	return fmt.Errorf("the runtime database login %q has rights it must not have: %s. Fix it with deploy/db-roles.sql (docs/DATABASE_ROLES.md)",
		s.Role, strings.Join(excess, "; "))
}

// Inspect reports on the login of the connection.
func Inspect(ctx context.Context, q interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}) (Status, error) {
	var role string
	if err := q.QueryRow(ctx, `SELECT session_user`).Scan(&role); err != nil {
		return Status{}, err
	}
	return inspectRole(ctx, q, role)
}

func inspectRole(ctx context.Context, q interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, role string) (Status, error) {
	s := Status{Role: role}
	var super, createRole, createDB, bypass, replication, dbOwner, ownsObjects, schemaCreate, dbCreate, ownerMember bool
	err := q.QueryRow(ctx, `
		SELECT r.rolsuper, r.rolcreaterole, r.rolcreatedb, r.rolbypassrls, r.rolreplication,
		       d.datdba = r.oid,
		       EXISTS (SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		                WHERE n.nspname = 'public' AND c.relowner = r.oid),
		       has_schema_privilege(r.oid, 'public', 'CREATE'),
		       has_database_privilege(r.oid, d.oid, 'CREATE'),
		       d.datdba <> r.oid AND pg_has_role(r.oid, d.datdba, 'MEMBER')
		  FROM pg_roles r, pg_database d
		 WHERE r.rolname = $1 AND d.datname = current_database()`, role).
		Scan(&super, &createRole, &createDB, &bypass, &replication, &dbOwner, &ownsObjects, &schemaCreate, &dbCreate, &ownerMember)
	if err != nil {
		return s, fmt.Errorf("inspect database login %q: %w", role, err)
	}
	s.Owner = super || dbOwner || ownsObjects
	for _, x := range []struct {
		is   bool
		what string
	}{{super, "is a superuser"}, {dbOwner, "owns the database"}, {ownsObjects, "owns objects in schema public"}} {
		if x.is {
			s.OwnerWhy = append(s.OwnerWhy, x.what)
		}
	}
	for _, x := range []struct {
		bad  bool
		what string
	}{
		{createRole, "can create roles (CREATEROLE)"},
		{createDB, "can create databases (CREATEDB)"},
		{bypass, "bypasses row-level security (BYPASSRLS)"},
		{replication, "can replicate (REPLICATION)"},
		{schemaCreate, "can create objects in schema public"},
		{dbCreate, "can create schemas in the database"},
		{ownerMember, "is a member of the database owner's role"},
	} {
		if x.bad {
			s.Excess = append(s.Excess, x.what)
		}
	}
	return s, nil
}
