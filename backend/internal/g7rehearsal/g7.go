// Package g7rehearsal rehearses Rajan's approved G7 design (docs/G7_LOCATIONS_DESIGN.md, Option A,
// approved 2026-12-17): every company owns its own location rows. A location used by one company
// becomes that company's, with the same id. A location shared by several companies is split: each
// company gets a new row copying today's code, name and address, with original_location_id pointing
// to the old row, which is kept, marked retired, as history. A location with no branch stays
// unassigned for an administrator. Branch ids never change; only branches.location_id is repointed.
//
// Rehearsal only. Convert and Reverse refuse any database that is not a plainly disposable test
// database on this machine (the testdb rules), so they cannot run against a real database. They are
// not called by start-up, by -release or by any migration, and no API route reaches them. The schema
// they need (three columns on locations, the per-company code index and four bookkeeping tables) is
// added inside the conversion's own transaction and removed again by Reverse, so an unconverted
// database is exactly as it was. At rehearsal time the application screens still followed the
// group-shared rules; G7-01 later made locations company-owned.
package g7rehearsal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/audit"
	"spjerp/internal/testdb"
)

// Finding is one location (or branch) the rehearsal reports.
type Finding struct {
	Kind       string   `json:"kind"`
	LocationID string   `json:"locationId"`
	Code       string   `json:"code"`
	Name       string   `json:"name"`
	Companies  []string `json:"companies,omitempty"`
	Detail     string   `json:"detail"`
}

// Report is what Preflight found. Blocking findings stop a conversion before it changes anything;
// Review findings are converted as designed and listed for an administrator.
type Report struct {
	Group     uuid.UUID `json:"group"`
	Locations int       `json:"locations"`
	Branches  int       `json:"branches"`
	Owned     int       `json:"owned"`
	Shared    int       `json:"shared"`
	Unlinked  int       `json:"unlinked"`
	Blocking  []Finding `json:"blocking"`
	Review    []Finding `json:"review"`
}

// Split is one company's new row cut from a shared location.
type Split struct {
	Original uuid.UUID   `json:"original"`
	Company  uuid.UUID   `json:"company"`
	New      uuid.UUID   `json:"new"`
	Branches []uuid.UUID `json:"branches"`
}

// Result is what a conversion did.
type Result struct {
	AlreadyConverted bool                            `json:"alreadyConverted"`
	Report           Report                          `json:"report"`
	Splits           []Split                         `json:"splits"`
	Before, After    map[uuid.UUID]map[string]string `json:"-"`
}

// ErrAmbiguous stops a conversion that found records it must not guess about. Nothing is changed.
type ErrAmbiguous struct{ Findings []Finding }

func (e ErrAmbiguous) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "g7 rehearsal stopped: %d ambiguous record(s), nothing was changed:", len(e.Findings))
	for _, f := range e.Findings {
		fmt.Fprintf(&b, "\n- %s %s (%s): %s", f.Kind, f.Code, f.Name, f.Detail)
	}
	return b.String()
}

// ErrEdited refuses a reversal after a split row was edited, because reversing would lose the edit.
type ErrEdited struct{ Findings []Finding }

func (e ErrEdited) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "g7 reversal refused: %d location(s) changed after the conversion, nothing was changed:", len(e.Findings))
	for _, f := range e.Findings {
		fmt.Fprintf(&b, "\n- %s %s (%s): %s", f.Kind, f.Code, f.Name, f.Detail)
	}
	return b.String()
}

// ErrNotConverted is returned by Reverse for a group with no conversion.
var ErrNotConverted = errors.New("g7 reversal: this group has not been converted")

// Options are the rehearsal's settings.
type Options struct {
	Actor string // recorded in the audit entries
	// Stage, when set, is called at each stage of a conversion ("schema", "split", "reconciled")
	// inside the transaction. A test returns an error, or blocks while it ends the connection, to
	// simulate an interruption, or changes a row through tx to prove the reconciliation catches it.
	Stage func(stage string, tx pgx.Tx) error
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Disposable refuses a pool that is not a plainly disposable local test database.
func Disposable(pool *pgxpool.Pool) error {
	if err := testdb.Check(pool.Config().ConnString()); err != nil {
		return fmt.Errorf("g7 rehearsal runs only on a disposable test database: %w", err)
	}
	return nil
}

type locRow struct {
	id        uuid.UUID
	code      string
	name      string
	address   []byte
	deleted   bool
	companies []uuid.UUID
	names     []string
}

// Preflight reads the group's locations and branches and reports what a conversion would do. It
// changes nothing.
func Preflight(ctx context.Context, q querier, group uuid.UUID) (Report, []locRow, error) {
	rep := Report{Group: group, Blocking: []Finding{}, Review: []Finding{}}
	rows, err := q.Query(ctx, `
		SELECT l.id, l.code, l.name, l.address, l.deleted_at IS NOT NULL,
		       COALESCE(array_agg(DISTINCT b.company_id ORDER BY b.company_id) FILTER (WHERE b.id IS NOT NULL), '{}'),
		       COALESCE(array_agg(DISTINCT c.short_name ORDER BY c.short_name) FILTER (WHERE b.id IS NOT NULL), '{}')
		  FROM locations l
		  LEFT JOIN branches b ON b.location_id = l.id
		  LEFT JOIN companies c ON c.id = b.company_id
		 WHERE l.group_id = $1
		 GROUP BY l.id ORDER BY l.code, l.name, l.id`, group)
	if err != nil {
		return rep, nil, err
	}
	var locs []locRow
	for rows.Next() {
		var l locRow
		if err := rows.Scan(&l.id, &l.code, &l.name, &l.address, &l.deleted, &l.companies, &l.names); err != nil {
			rows.Close()
			return rep, nil, err
		}
		locs = append(locs, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return rep, nil, err
	}
	for _, l := range locs {
		f := Finding{LocationID: l.id.String(), Code: l.code, Name: l.name, Companies: l.names}
		switch {
		case l.deleted && len(l.companies) > 0:
			f.Kind, f.Detail = "deleted_in_use", "the location is in the recycle bin but branches still point to it"
			rep.Blocking = append(rep.Blocking, f)
		case l.deleted:
			// a deleted, unused location stays as it is
		case len(l.companies) == 0:
			rep.Unlinked++
			f.Kind, f.Detail = "unlinked", "no branch uses this location; it stays unassigned for an administrator to decide"
			rep.Review = append(rep.Review, f)
		case len(l.companies) == 1:
			rep.Owned++
		default:
			rep.Shared++
			f.Kind, f.Detail = "shared_split", "used by several companies: each gets its own copy of today's code, name and address; "+
				"today's address may come from the 00035 merge, so an administrator should check each copy"
			rep.Review = append(rep.Review, f)
		}
		if !l.deleted {
			rep.Locations++
		}
	}
	// Drift: a branch whose code, name or address differs from its location. The application keeps
	// them equal, so a difference means something unexpected; it is never fixed silently.
	drift, err := q.Query(ctx, `
		SELECT l.id, l.code, l.name, b.code, b.name, c.short_name
		  FROM branches b JOIN locations l ON l.id = b.location_id JOIN companies c ON c.id = b.company_id
		 WHERE l.group_id = $1
		   AND (b.code <> l.code OR b.name <> l.name OR COALESCE(b.address, '{}') <> l.address)
		 ORDER BY l.code, c.short_name`, group)
	if err != nil {
		return rep, nil, err
	}
	for drift.Next() {
		var id uuid.UUID
		var lc, ln, bc, bn, co string
		if err := drift.Scan(&id, &lc, &ln, &bc, &bn, &co); err != nil {
			drift.Close()
			return rep, nil, err
		}
		rep.Blocking = append(rep.Blocking, Finding{Kind: "drift", LocationID: id.String(), Code: lc, Name: ln, Companies: []string{co},
			Detail: fmt.Sprintf("branch %s (%s) of %s differs from its location in code, name or address", bc, bn, co)})
	}
	drift.Close()
	if err := drift.Err(); err != nil {
		return rep, nil, err
	}
	// A branch at a location of another group would be split into the wrong group.
	var cross int
	if err := q.QueryRow(ctx, `
		SELECT count(*) FROM branches b JOIN companies c ON c.id = b.company_id JOIN locations l ON l.id = b.location_id
		 WHERE (c.group_id = $1) <> (l.group_id = $1)`, group).Scan(&cross); err != nil {
		return rep, nil, err
	}
	if cross > 0 {
		rep.Blocking = append(rep.Blocking, Finding{Kind: "cross_group", Detail: fmt.Sprintf("%d branch(es) point to a location of another group", cross)})
	}
	if err := q.QueryRow(ctx, `SELECT count(*) FROM branches b JOIN companies c ON c.id = b.company_id WHERE c.group_id = $1`, group).Scan(&rep.Branches); err != nil {
		return rep, nil, err
	}
	return rep, locs, nil
}

const lockKey = `SELECT pg_advisory_xact_lock(hashtext('spj g7 rehearsal'))`

var schemaUp = []string{
	`ALTER TABLE locations ADD COLUMN IF NOT EXISTS company_id uuid REFERENCES companies(id),
	                       ADD COLUMN IF NOT EXISTS original_location_id uuid REFERENCES locations(id),
	                       ADD COLUMN IF NOT EXISTS retired_at timestamptz`,
	`CREATE TABLE IF NOT EXISTS g7_conversions (group_id uuid PRIMARY KEY REFERENCES company_groups(id),
	   converted_at timestamptz NOT NULL DEFAULT now(), actor text NOT NULL, report jsonb NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS g7_splits (new_location_id uuid PRIMARY KEY, original_location_id uuid NOT NULL,
	   group_id uuid NOT NULL, company_id uuid NOT NULL, code text NOT NULL, name text NOT NULL, address jsonb NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS g7_branch_moves (branch_id uuid PRIMARY KEY, group_id uuid NOT NULL,
	   from_location_id uuid NOT NULL, to_location_id uuid NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS g7_owned (location_id uuid PRIMARY KEY, group_id uuid NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS g7_review (group_id uuid NOT NULL, location_id uuid, kind text NOT NULL, detail text NOT NULL)`,
	// Codes: unique per company among its open and closed locations (a closed branch keeps its
	// location row, so its code stays reserved). Rows without a company (unconverted groups, retired
	// history, unassigned) keep today's group rule.
	`DROP INDEX IF EXISTS locations_group_id_code_name_key`,
	`CREATE UNIQUE INDEX IF NOT EXISTS g7_locations_company_code ON locations (company_id, code)
	   WHERE company_id IS NOT NULL AND deleted_at IS NULL`,
	`CREATE UNIQUE INDEX IF NOT EXISTS g7_locations_group_code_name ON locations (group_id, code, name)
	   WHERE company_id IS NULL AND retired_at IS NULL AND deleted_at IS NULL`,
}

var schemaDown = []string{
	`DROP TABLE g7_conversions, g7_splits, g7_branch_moves, g7_owned, g7_review`,
	`DROP INDEX g7_locations_company_code`,
	`DROP INDEX g7_locations_group_code_name`,
	`ALTER TABLE locations DROP COLUMN company_id, DROP COLUMN original_location_id, DROP COLUMN retired_at`,
	`CREATE UNIQUE INDEX locations_group_id_code_name_key ON locations (group_id, code, name) WHERE deleted_at IS NULL`,
}

func hasSchema(ctx context.Context, q querier) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, `SELECT to_regclass('public.g7_conversions') IS NOT NULL`).Scan(&ok)
	return ok, err
}

// Convert converts one group in one transaction. A second run on a converted group changes nothing.
// Ambiguous records stop it before any change (ErrAmbiguous). Any failure, interruption or
// reconciliation mismatch rolls the whole transaction back, schema included.
func Convert(ctx context.Context, pool *pgxpool.Pool, group uuid.UUID, opt Options) (Result, error) {
	if err := Disposable(pool); err != nil {
		return Result{}, err
	}
	if opt.Actor == "" {
		return Result{}, errors.New("g7 rehearsal: name the actor")
	}
	var tx pgx.Tx
	stage := func(s string) error {
		if opt.Stage != nil {
			return opt.Stage(s, tx)
		}
		return nil
	}
	var res Result
	tx, err := pool.Begin(ctx)
	if err != nil {
		return res, err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	if _, err := tx.Exec(ctx, lockKey); err != nil {
		return res, err
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM company_groups WHERE id = $1 FOR UPDATE`, group); err != nil {
		return res, err
	}
	if ok, err := hasSchema(ctx, tx); err != nil {
		return res, err
	} else if ok {
		var done bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM g7_conversions WHERE group_id = $1)`, group).Scan(&done); err != nil {
			return res, err
		}
		if done {
			res.AlreadyConverted = true
			return res, tx.Commit(ctx)
		}
	}
	rep, locs, err := Preflight(ctx, tx, group)
	if err != nil {
		return res, err
	}
	res.Report = rep
	if len(rep.Blocking) > 0 {
		return res, ErrAmbiguous{rep.Blocking}
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM companies WHERE group_id = $1 ORDER BY id FOR UPDATE`, group); err != nil {
		return res, err
	}
	before, err := reconcile(ctx, tx, group)
	if err != nil {
		return res, err
	}
	for _, s := range schemaUp {
		if _, err := tx.Exec(ctx, s); err != nil {
			return res, fmt.Errorf("g7 schema: %w", err)
		}
	}
	if err := stage("schema"); err != nil {
		return res, err
	}
	for _, l := range locs {
		if l.deleted {
			continue
		}
		switch len(l.companies) {
		case 0:
			if _, err := tx.Exec(ctx, `INSERT INTO g7_review (group_id, location_id, kind, detail) VALUES ($1, $2, 'unlinked', 'no branch uses this location')`,
				group, l.id); err != nil {
				return res, err
			}
		case 1:
			if _, err := tx.Exec(ctx, `UPDATE locations SET company_id = $2 WHERE id = $1`, l.id, l.companies[0]); err != nil {
				return res, err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO g7_owned (location_id, group_id) VALUES ($1, $2)`, l.id, group); err != nil {
				return res, err
			}
		default:
			var news []string
			for _, co := range l.companies {
				sp := Split{Original: l.id, Company: co, New: uuid.New()}
				if _, err := tx.Exec(ctx, `
					INSERT INTO locations (id, group_id, code, name, address, company_id, original_location_id)
					SELECT $2, group_id, code, name, address, $3, id FROM locations WHERE id = $1`, l.id, sp.New, co); err != nil {
					return res, err
				}
				if _, err := tx.Exec(ctx, `INSERT INTO g7_splits (new_location_id, original_location_id, group_id, company_id, code, name, address)
					VALUES ($1, $2, $3, $4, $5, $6, $7)`, sp.New, l.id, group, co, l.code, l.name, l.address); err != nil {
					return res, err
				}
				rows, err := tx.Query(ctx, `UPDATE branches SET location_id = $3 WHERE location_id = $1 AND company_id = $2 RETURNING id`, l.id, co, sp.New)
				if err != nil {
					return res, err
				}
				sp.Branches, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
				if err != nil {
					return res, err
				}
				for _, b := range sp.Branches {
					if _, err := tx.Exec(ctx, `INSERT INTO g7_branch_moves (branch_id, group_id, from_location_id, to_location_id) VALUES ($1, $2, $3, $4)`,
						b, group, l.id, sp.New); err != nil {
						return res, err
					}
				}
				res.Splits = append(res.Splits, sp)
				news = append(news, sp.New.String())
			}
			if _, err := tx.Exec(ctx, `UPDATE locations SET retired_at = now() WHERE id = $1`, l.id); err != nil {
				return res, err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO g7_review (group_id, location_id, kind, detail) VALUES ($1, $2, 'shared_split', $3)`,
				group, l.id, "split into "+strings.Join(news, ", ")+"; check each company's address"); err != nil {
				return res, err
			}
			if err := record(ctx, tx, opt.Actor, "g7.location_split", "location", l.id, map[string]any{"code": l.code, "companies": l.names, "newLocations": news}); err != nil {
				return res, err
			}
		}
	}
	if err := stage("split"); err != nil {
		return res, err
	}
	after, err := reconcile(ctx, tx, group)
	if err != nil {
		return res, err
	}
	if diff := compare(before, after); len(diff) > 0 {
		return res, fmt.Errorf("g7 reconciliation failed, nothing was changed: %s", strings.Join(diff, "; "))
	}
	if err := checkOwnership(ctx, tx, group); err != nil {
		return res, err
	}
	res.Before, res.After = before, after
	if err := stage("reconciled"); err != nil {
		return res, err
	}
	repJSON, _ := json.Marshal(rep)
	if _, err := tx.Exec(ctx, `INSERT INTO g7_conversions (group_id, actor, report) VALUES ($1, $2, $3)`, group, opt.Actor, repJSON); err != nil {
		return res, err
	}
	if err := record(ctx, tx, opt.Actor, "g7.conversion", "group", group, map[string]any{"owned": rep.Owned, "shared": rep.Shared, "unlinked": rep.Unlinked,
		"newLocations": len(res.Splits), "rehearsal": true}); err != nil {
		return res, err
	}
	return res, tx.Commit(ctx)
}

// checkOwnership verifies that after the split every branch of the group points to an open location
// of its own company and that no company-owned location is shared.
func checkOwnership(ctx context.Context, tx pgx.Tx, group uuid.UUID) error {
	var bad int
	if err := tx.QueryRow(ctx, `
		SELECT count(*) FROM branches b JOIN companies c ON c.id = b.company_id JOIN locations l ON l.id = b.location_id
		 WHERE c.group_id = $1 AND (l.company_id IS DISTINCT FROM b.company_id OR l.retired_at IS NOT NULL)`, group).Scan(&bad); err != nil {
		return err
	}
	if bad > 0 {
		return fmt.Errorf("g7 reconciliation failed: %d branch(es) do not point to an open location of their own company", bad)
	}
	return nil
}

// reconcile returns, for each company of the group, its branch counts, a fingerprint of its branch
// rows without location_id, and for every table that refers to a branch the number and a
// fingerprint of the company's rows. A conversion must leave all of it unchanged.
func reconcile(ctx context.Context, tx pgx.Tx, group uuid.UUID) (map[uuid.UUID]map[string]string, error) {
	out := map[uuid.UUID]map[string]string{}
	put := func(rows pgx.Rows, key string) error {
		defer rows.Close()
		for rows.Next() {
			var co uuid.UUID
			var v string
			if err := rows.Scan(&co, &v); err != nil {
				return err
			}
			if out[co] == nil {
				out[co] = map[string]string{}
			}
			out[co][key] = v
		}
		return rows.Err()
	}
	rows, err := tx.Query(ctx, `
		SELECT c.id, format('%s branches, %s open, %s head office, %s', count(b.id), count(b.id) FILTER (WHERE b.is_active),
		       count(b.id) FILTER (WHERE b.is_active AND b.kind = 'head_office'),
		       md5(COALESCE(string_agg(concat_ws('|', b.id, b.code, b.name, b.kind, b.address, b.is_active, b.gstin), ',' ORDER BY b.id), '')))
		  FROM companies c LEFT JOIN branches b ON b.company_id = c.id
		 WHERE c.group_id = $1 GROUP BY c.id`, group)
	if err != nil {
		return nil, err
	}
	if err := put(rows, "branches"); err != nil {
		return nil, err
	}
	refs, err := tx.Query(ctx, `
		SELECT c.conrelid::regclass::text, a.attname
		  FROM pg_constraint c JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = c.conkey[1]
		 WHERE c.confrelid = 'branches'::regclass AND c.contype = 'f' ORDER BY 1, 2`)
	if err != nil {
		return nil, err
	}
	type ref struct{ table, col string }
	var list []ref
	for refs.Next() {
		var r ref
		if err := refs.Scan(&r.table, &r.col); err != nil {
			refs.Close()
			return nil, err
		}
		list = append(list, r)
	}
	refs.Close()
	for _, r := range list {
		q := fmt.Sprintf(`SELECT b.company_id, format('%%s rows %%s', count(*), md5(string_agg(t::text, ',' ORDER BY t::text)))
			FROM %s t JOIN branches b ON b.id = t.%s JOIN companies c ON c.id = b.company_id
			WHERE c.group_id = $1 GROUP BY b.company_id`, pgx.Identifier{r.table}.Sanitize(), pgx.Identifier{r.col}.Sanitize())
		rows, err := tx.Query(ctx, q, group)
		if err != nil {
			return nil, err
		}
		if err := put(rows, r.table+"."+r.col); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func compare(a, b map[uuid.UUID]map[string]string) []string {
	var diff []string
	seen := map[string]bool{}
	for co, m := range a {
		for k, v := range m {
			seen[co.String()+k] = true
			if b[co][k] != v {
				diff = append(diff, fmt.Sprintf("%s %s: %q became %q", co, k, v, b[co][k]))
			}
		}
	}
	for co, m := range b {
		for k, v := range m {
			if !seen[co.String()+k] {
				diff = append(diff, fmt.Sprintf("%s %s: new %q", co, k, v))
			}
		}
	}
	sort.Strings(diff)
	return diff
}

func record(ctx context.Context, tx pgx.Tx, actor, action, entity string, id uuid.UUID, details map[string]any) error {
	details["actor"] = actor
	audit.Write(ctx, tx, audit.Entry{Action: action, Entity: entity, EntityID: id.String(), Details: details})
	return nil
}

// Reverse undoes one group's conversion exactly: branches point to their original locations again,
// the new rows are removed and the originals reopened. It is refused (ErrEdited), with nothing
// changed, once a company copy, a moved branch, a retired original or a location of the group has
// changed, gone missing or been added since the conversion, because reversing would lose that
// change or attach a branch to a location that is deleted, of another group, still assigned to a
// company or no longer what it was. A retired original has no branches, so today's location
// delete and edit screens accept it; Reverse checks it against the copy taken at the split instead.
// After the change, and before commit, every branch of the group must point to an open location of
// the group; otherwise the transaction is rolled back. When no converted group is left, the
// rehearsal's schema is removed and the original group-wide index restored.
func Reverse(ctx context.Context, pool *pgxpool.Pool, group uuid.UUID, actor string) error {
	if err := Disposable(pool); err != nil {
		return err
	}
	if actor == "" {
		return errors.New("g7 rehearsal: name the actor")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	if _, err := tx.Exec(ctx, lockKey); err != nil {
		return err
	}
	if ok, err := hasSchema(ctx, tx); err != nil {
		return err
	} else if !ok {
		return ErrNotConverted
	}
	var done bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM g7_conversions WHERE group_id = $1)`, group).Scan(&done); err != nil {
		return err
	}
	if !done {
		return ErrNotConverted
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM companies WHERE group_id = $1 ORDER BY id FOR UPDATE`, group); err != nil {
		return err
	}
	var edits []Finding
	collect := func(kind, detail, sql string) error {
		rows, err := tx.Query(ctx, sql, group)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			var code, name string
			if err := rows.Scan(&id, &code, &name); err != nil {
				return err
			}
			edits = append(edits, Finding{Kind: kind, LocationID: id.String(), Code: code, Name: name, Detail: detail})
		}
		return rows.Err()
	}
	if err := collect("edited", "a company's copy was edited after the conversion", `
		SELECT s.new_location_id, l.code, l.name FROM g7_splits s JOIN locations l ON l.id = s.new_location_id
		 WHERE s.group_id = $1 AND (l.code, l.name, l.address, l.company_id, l.deleted_at IS NULL)
		       IS DISTINCT FROM (s.code, s.name, s.address, s.company_id, true)`); err != nil {
		return err
	}
	if err := collect("copy_missing", "a company's copy made by the conversion no longer exists", `
		SELECT s.new_location_id, s.code, s.name FROM g7_splits s
		 WHERE s.group_id = $1 AND NOT EXISTS (SELECT 1 FROM locations l WHERE l.id = s.new_location_id)`); err != nil {
		return err
	}
	if err := collect("original_missing", "the retired original of a split no longer exists", `
		SELECT DISTINCT ON (s.original_location_id) s.original_location_id, s.code, s.name FROM g7_splits s
		 WHERE s.group_id = $1 AND NOT EXISTS (SELECT 1 FROM locations o WHERE o.id = s.original_location_id)
		 ORDER BY s.original_location_id`); err != nil {
		return err
	}
	if err := collect("original_deleted", "the retired original of a split was deleted after the conversion", `
		SELECT DISTINCT ON (o.id) o.id, o.code, o.name FROM g7_splits s JOIN locations o ON o.id = s.original_location_id
		 WHERE s.group_id = $1 AND o.deleted_at IS NOT NULL ORDER BY o.id`); err != nil {
		return err
	}
	if err := collect("original_changed", "the retired original of a split was edited, reopened, given a company or moved after the conversion", `
		SELECT DISTINCT ON (o.id) o.id, o.code, o.name FROM g7_splits s JOIN locations o ON o.id = s.original_location_id
		 WHERE s.group_id = $1 AND o.deleted_at IS NULL
		   AND ((o.code, o.name, o.address, o.group_id) IS DISTINCT FROM (s.code, s.name, s.address, s.group_id)
		        OR o.retired_at IS NULL OR o.company_id IS NOT NULL)
		 ORDER BY o.id`); err != nil {
		return err
	}
	if err := collect("moved", "a branch no longer points where the conversion put it", `
		SELECT m.branch_id, b.code, b.name FROM g7_branch_moves m JOIN branches b ON b.id = m.branch_id
		 LEFT JOIN g7_splits s ON s.new_location_id = m.to_location_id
		 WHERE m.group_id = $1 AND (b.location_id <> m.to_location_id OR b.company_id IS DISTINCT FROM s.company_id)`); err != nil {
		return err
	}
	if err := collect("branch_missing", "a branch moved by the conversion no longer exists", `
		SELECT m.branch_id, '', '' FROM g7_branch_moves m
		 WHERE m.group_id = $1 AND NOT EXISTS (SELECT 1 FROM branches b WHERE b.id = m.branch_id)`); err != nil {
		return err
	}
	if err := collect("joined", "a branch that was not moved by the conversion now uses a company copy", `
		SELECT b.id, b.code, b.name FROM branches b JOIN g7_splits s ON s.new_location_id = b.location_id
		 WHERE s.group_id = $1 AND NOT EXISTS (SELECT 1 FROM g7_branch_moves m WHERE m.branch_id = b.id)`); err != nil {
		return err
	}
	if err := collect("added", "a location was added after the conversion", `
		SELECT l.id, l.code, l.name FROM locations l
		 WHERE l.group_id = $1 AND l.company_id IS NOT NULL
		   AND NOT EXISTS (SELECT 1 FROM g7_splits s WHERE s.new_location_id = l.id)
		   AND NOT EXISTS (SELECT 1 FROM g7_owned o WHERE o.location_id = l.id)`); err != nil {
		return err
	}
	if len(edits) > 0 {
		return ErrEdited{edits}
	}
	for _, s := range []string{
		`UPDATE branches b SET location_id = m.from_location_id FROM g7_branch_moves m WHERE m.branch_id = b.id AND m.group_id = $1`,
		`DELETE FROM locations l USING g7_splits s WHERE s.new_location_id = l.id AND s.group_id = $1`,
		`UPDATE locations SET retired_at = NULL, company_id = NULL WHERE group_id = $1`,
		`DELETE FROM g7_branch_moves WHERE group_id = $1`,
		`DELETE FROM g7_splits WHERE group_id = $1`,
		`DELETE FROM g7_owned WHERE group_id = $1`,
		`DELETE FROM g7_review WHERE group_id = $1`,
		`DELETE FROM g7_conversions WHERE group_id = $1`,
	} {
		if _, err := tx.Exec(ctx, s, group); err != nil {
			return fmt.Errorf("g7 reversal: %w", err)
		}
	}
	// No branch may end up on a deleted, retired, company-held or other group's location.
	var invalid int
	if err := tx.QueryRow(ctx, `
		SELECT count(*) FROM branches b JOIN companies c ON c.id = b.company_id
		  LEFT JOIN locations l ON l.id = b.location_id
		 WHERE c.group_id = $1 AND (l.id IS NULL OR l.deleted_at IS NOT NULL OR l.retired_at IS NOT NULL
		       OR l.company_id IS NOT NULL OR l.group_id <> c.group_id)`, group).Scan(&invalid); err != nil {
		return err
	}
	if invalid > 0 {
		return fmt.Errorf("g7 reversal refused, nothing was changed: %d branch(es) would point to an invalid location", invalid)
	}
	var left int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM g7_conversions`).Scan(&left); err != nil {
		return err
	}
	// Since migration 00071 the schema belongs to the database (the G7 build), so the rehearsal
	// leaves it in place; it removes only what it added itself on an older database.
	var migrated bool
	if err := tx.QueryRow(ctx, `SELECT to_regclass('public.locations_company_id_idx') IS NOT NULL`).Scan(&migrated); err != nil {
		return err
	}
	if left == 0 && !migrated {
		for _, s := range schemaDown {
			if _, err := tx.Exec(ctx, s); err != nil {
				return fmt.Errorf("g7 reversal schema: %w", err)
			}
		}
	}
	if err := record(ctx, tx, actor, "g7.reversal", "group", group, map[string]any{"schemaRemoved": left == 0 && !migrated, "rehearsal": true}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Review lists the review entries of a converted group.
func Review(ctx context.Context, q querier, group uuid.UUID) ([]Finding, error) {
	rows, err := q.Query(ctx, `SELECT COALESCE(r.location_id::text, ''), COALESCE(l.code, ''), COALESCE(l.name, ''), r.kind, r.detail
		FROM g7_review r LEFT JOIN locations l ON l.id = r.location_id WHERE r.group_id = $1 ORDER BY l.code, r.kind`, group)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Finding
	for rows.Next() {
		var f Finding
		if err := rows.Scan(&f.LocationID, &f.Code, &f.Name, &f.Kind, &f.Detail); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}
