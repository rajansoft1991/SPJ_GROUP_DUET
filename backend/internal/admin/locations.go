package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/codes"
	"spjerp/internal/db"
	"spjerp/internal/httpx"
)

// ---- Company-owned locations (G7) ----
//
// Each company owns its own location identity, code, name and address. Two companies can work at
// the same street address with independent records. Editing, closing or remapping one company's
// location never changes another company's. A location row belongs to at most one company.

type locationCompany struct {
	CompanyID uuid.UUID `json:"companyId"`
	ShortName string    `json:"shortName"`
	BranchID  uuid.UUID `json:"branchId"`
	Kind      string    `json:"kind"`
	IsActive  bool      `json:"isActive"`
	Types     []string  `json:"types"` // the company's types of business run there
}

type groupLocation struct {
	ID        uuid.UUID         `json:"id"`
	Code      string            `json:"code"`
	Name      string            `json:"name"`
	Address   address           `json:"address"`
	Companies []locationCompany `json:"companies"`
}

// groupLocations lists the group's locations with the companies that have a branch there.
func (h *Handler) groupLocations(ctx context.Context, group uuid.UUID) ([]*groupLocation, error) {
	rows, err := h.pool.Query(ctx, `SELECT id, code, name, address FROM locations WHERE group_id = $1 AND deleted_at IS NULL AND retired_at IS NULL ORDER BY name, code`, group)
	if err != nil {
		return nil, err
	}
	list := []*groupLocation{}
	byID := map[uuid.UUID]*groupLocation{}
	for rows.Next() {
		l := &groupLocation{Companies: []locationCompany{}}
		var addr []byte
		if err := rows.Scan(&l.ID, &l.Code, &l.Name, &addr); err != nil {
			rows.Close()
			return nil, err
		}
		_ = json.Unmarshal(addr, &l.Address)
		list = append(list, l)
		byID[l.ID] = l
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = h.pool.Query(ctx, `
		SELECT b.location_id, c.id, c.short_name, b.id, b.kind, b.is_active,
		       COALESCE((SELECT array_agg(t.name ORDER BY t.name) FROM branch_business_types bt JOIN business_types t ON t.id = bt.business_type_id
		                  WHERE bt.branch_id = b.id), '{}')
		  FROM branches b JOIN companies c ON c.id = b.company_id
		 WHERE c.group_id = $1 ORDER BY b.is_active DESC, c.short_name`, group)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var lid uuid.UUID
		var c locationCompany
		if err := rows.Scan(&lid, &c.CompanyID, &c.ShortName, &c.BranchID, &c.Kind, &c.IsActive, &c.Types); err != nil {
			return nil, err
		}
		if l := byID[lid]; l != nil {
			l.Companies = append(l.Companies, c)
		}
	}
	return list, rows.Err()
}

type locationInput struct {
	// Code is given when adding. On an edit it may be left out or sent unchanged; a different
	// code is refused, because a code is locked once it is created (CODE-LOCK-01).
	Code       codes.Sent  `json:"code"`
	Name       string      `json:"name"`
	Address    address     `json:"address"`
	CompanyIDs []uuid.UUID `json:"companyIds"`
	code       string      // the checked code of a new location
}

func (in *locationInput) check(creating bool) map[string]string {
	in.Name = strings.TrimSpace(in.Name)
	f := map[string]string{}
	if creating {
		raw := in.Code.Value
		var msg string
		if in.code, msg = codes.Check(codes.Branch, raw); msg != "" {
			f["code"] = msg
		}
	}
	if httpx.CharCount(in.Name) < 2 || httpx.CharCount(in.Name) > 80 {
		f["name"] = "Use 2 to 80 characters."
	}
	checkAddress(&in.Address, f)
	return f
}

// codeTaken reports whether this company already holds code, compared trimmed and
// case-insensitively, deleted and closed locations included (a closed code stays reserved).
// company Nil checks unassigned locations of the group. It first takes the same transaction lock
// as the database's check (00045).
func codeTaken(ctx context.Context, tx pgx.Tx, group, company uuid.UUID, code string, except uuid.UUID) (bool, error) {
	scope := group
	if company != uuid.Nil {
		scope = company
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('locations:' || $1::text || ':' || $2, 45))`, scope, code); err != nil {
		return false, err
	}
	var taken bool
	var err error
	if company != uuid.Nil {
		err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM locations WHERE company_id = $1 AND upper(btrim(code)) = $2 AND id <> $3)`,
			company, code, except).Scan(&taken)
	} else {
		err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM locations WHERE group_id = $1 AND company_id IS NULL AND retired_at IS NULL AND upper(btrim(code)) = $2 AND id <> $3)`,
			group, code, except).Scan(&taken)
	}
	return taken, err
}

// syncLocation copies the location's code, name and address to the owning company's branch.
// Codes are locked (CODE-LOCK-01), so the copy never changes a branch's code.
func syncLocation(ctx context.Context, tx pgx.Tx, loc uuid.UUID) error {
	_, err := tx.Exec(ctx, `UPDATE branches b SET code = l.code, name = l.name, address = l.address
		FROM locations l WHERE l.id = $1 AND b.location_id = l.id
		  AND (l.company_id IS NULL OR b.company_id = l.company_id)`, loc)
	return err
}

// ownLocation returns a location this company may use: its own row, or a new independent copy
// when the named row belongs to another company. Copying happens once; later edits stay local.
func ownLocation(ctx context.Context, tx pgx.Tx, company, loc uuid.UUID) (uuid.UUID, error) {
	var owner *uuid.UUID
	var group uuid.UUID
	var retired *string
	err := tx.QueryRow(ctx, `SELECT company_id, group_id, retired_at::text FROM locations WHERE id = $1 AND deleted_at IS NULL`, loc).
		Scan(&owner, &group, &retired)
	if err != nil {
		return uuid.Nil, err
	}
	if retired != nil {
		return uuid.Nil, errLocation{"locationIds", "Choose a location of this company."}
	}
	if owner != nil && *owner == company {
		return loc, nil
	}
	if owner != nil && *owner != company {
		var code, name string
		var addr []byte
		if err := tx.QueryRow(ctx, `SELECT code, name, address FROM locations WHERE id = $1`, loc).Scan(&code, &name, &addr); err != nil {
			return uuid.Nil, err
		}
		if taken, err := codeTaken(ctx, tx, group, company, code, uuid.Nil); err != nil {
			return uuid.Nil, err
		} else if taken {
			var existing uuid.UUID
			err := tx.QueryRow(ctx, `SELECT id FROM locations WHERE company_id = $1 AND upper(btrim(code)) = upper(btrim($2)) AND deleted_at IS NULL AND retired_at IS NULL`,
				company, code).Scan(&existing)
			return existing, err
		}
		id := uuid.Must(uuid.NewV7())
		if _, err := tx.Exec(ctx, `INSERT INTO locations (id, group_id, company_id, original_location_id, code, name, address)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`, id, group, company, loc, code, name, addr); err != nil {
			return uuid.Nil, err
		}
		return id, nil
	}
	var others int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM branches WHERE location_id = $1 AND company_id <> $2`, loc, company).Scan(&others); err != nil {
		return uuid.Nil, err
	}
	if others > 0 {
		var code, name string
		var addr []byte
		if err := tx.QueryRow(ctx, `SELECT code, name, address FROM locations WHERE id = $1`, loc).Scan(&code, &name, &addr); err != nil {
			return uuid.Nil, err
		}
		if taken, err := codeTaken(ctx, tx, group, company, code, uuid.Nil); err != nil {
			return uuid.Nil, err
		} else if taken {
			var existing uuid.UUID
			err := tx.QueryRow(ctx, `SELECT id FROM locations WHERE company_id = $1 AND upper(btrim(code)) = upper(btrim($2)) AND deleted_at IS NULL AND retired_at IS NULL`,
				company, code).Scan(&existing)
			return existing, err
		}
		id := uuid.Must(uuid.NewV7())
		if _, err := tx.Exec(ctx, `INSERT INTO locations (id, group_id, company_id, original_location_id, code, name, address)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`, id, group, company, loc, code, name, addr); err != nil {
			return uuid.Nil, err
		}
		return id, nil
	}
	if _, err := tx.Exec(ctx, `UPDATE locations SET company_id = $2 WHERE id = $1 AND company_id IS NULL`, loc, company); err != nil {
		return uuid.Nil, err
	}
	return loc, nil
}

// errLocation is a problem the person can fix, shown against a field.
type errLocation struct{ field, msg string }

func (e errLocation) Error() string { return e.msg }

// heldLocation is the location row this company already uses for loc: loc itself, or the
// company's copy made from loc. Mapping never matches another company's row by code or name.
func heldLocation(ctx context.Context, tx pgx.Tx, company, loc uuid.UUID) (uuid.UUID, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT location_id FROM branches WHERE company_id = $1 AND location_id = $2`, company, loc).Scan(&id)
	if err == nil {
		return loc, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, err
	}
	err = tx.QueryRow(ctx, `SELECT id FROM locations WHERE company_id = $1 AND original_location_id = $2 AND deleted_at IS NULL AND retired_at IS NULL`,
		company, loc).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, err
	}
	return loc, nil
}

// attach opens the location for the company: it reopens the company's branch there, or adds one.
// Opening never makes a head office (ORG-01): a new branch is an ordinary branch, whatever the
// order of mapping and whether or not the company has a head office. A reopened branch keeps its
// own kind (plant, warehouse, store, office or branch). A closed former head office reopens as an
// ordinary branch, returned in taken, so it never takes the designation back without an explicit
// choice.
func attach(ctx context.Context, tx pgx.Tx, company, loc uuid.UUID) (opened bool, taken *headChange, err error) {
	owned, err := ownLocation(ctx, tx, company, loc)
	if err != nil {
		return false, nil, err
	}
	loc = owned
	var b branchRef
	var active bool
	var kind, short string
	err = tx.QueryRow(ctx, `SELECT b.id, b.code, b.name, b.is_active, b.kind, c.short_name FROM branches b JOIN companies c ON c.id = b.company_id
		WHERE b.company_id = $1 AND b.location_id = $2`, company, loc).Scan(&b.ID, &b.Code, &b.Name, &active, &kind, &short)
	if err == nil {
		if active {
			return false, nil, nil
		}
		if kind == headOffice {
			_, err = tx.Exec(ctx, `UPDATE branches SET is_active = true, kind = 'branch' WHERE id = $1`, b.ID)
			return true, &headChange{Company: company, Short: short, Branch: b, How: "reopened as a branch"}, err
		}
		_, err = tx.Exec(ctx, `UPDATE branches SET is_active = true WHERE id = $1`, b.ID)
		return true, nil, err
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return false, nil, err
	}
	var code, other string
	if err := tx.QueryRow(ctx, `SELECT l.code, c.short_name, COALESCE((SELECT b.name FROM branches b WHERE b.company_id = c.id AND b.code = l.code), '')
		  FROM locations l, companies c WHERE l.id = $1 AND c.id = $2`, loc, company).Scan(&code, &short, &other); err != nil {
		return false, nil, err
	}
	if other != "" {
		return false, nil, errLocation{"companyIds", fmt.Sprintf("%s already has a location with code %s (%s). Codes cannot change, so this location cannot be added to it.", short, code, other)}
	}
	// The new branch takes the location's code. A location made under an older rule has a code a
	// new branch may not take (CODE-LOCK-01); it is refused and left for the owner to review.
	if !codes.Conforms(codes.Branch, code) {
		return false, nil, errLocation{"companyIds", fmt.Sprintf("%s: %s", short, legacyLocationMsg)}
	}
	_, err = tx.Exec(ctx, `INSERT INTO branches (id, company_id, location_id, code, name, kind, address)
		SELECT $1, $2, l.id, l.code, l.name, 'branch', l.address FROM locations l WHERE l.id = $3`,
		uuid.Must(uuid.NewV7()), company, loc)
	return true, nil, err
}

// detach closes the company's branch at the location; its records stay. Closing the head office
// needs allowHead, given only after confirmRemovals accepted the person's confirmation of exactly
// this designation: it then becomes an ordinary closed branch, the company continues without a
// head office, and no other branch is promoted (ORG-01). Without allowHead a head office is
// refused and nothing changes. The caller holds the company lock.
func detach(ctx context.Context, tx pgx.Tx, company, loc uuid.UUID, allowHead bool) (bool, *headChange, error) {
	held, err := heldLocation(ctx, tx, company, loc)
	if err != nil {
		return false, nil, err
	}
	loc = held
	var b branchRef
	var kind, short string
	var active bool
	err = tx.QueryRow(ctx, `SELECT b.id, b.code, b.name, b.kind, b.is_active, c.short_name FROM branches b JOIN companies c ON c.id = b.company_id
		WHERE b.company_id = $1 AND b.location_id = $2 FOR UPDATE OF b`, company, loc).Scan(&b.ID, &b.Code, &b.Name, &kind, &active, &short)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !active) {
		return false, nil, nil
	}
	if err != nil {
		return false, nil, err
	}
	if kind == headOffice {
		if !allowHead {
			return false, nil, errHeadConfirm{items: []headRemovalInfo{{headRemoval{company, b.ID, removeByUnmap}, short, b.Code, b.Name}}}
		}
		_, err = tx.Exec(ctx, `UPDATE branches SET is_active = false, kind = 'branch' WHERE id = $1`, b.ID)
		return true, &headChange{Company: company, Short: short, Branch: b, How: "unmapped"}, err
	}
	_, err = tx.Exec(ctx, `UPDATE branches SET is_active = false WHERE id = $1`, b.ID)
	return true, nil, err
}

// headsToUnmap lists the open head offices at the location of companies not in keep, which the
// change would close. The caller holds the locks of these companies, so the list stays true until
// the transaction ends.
func headsToUnmap(ctx context.Context, tx pgx.Tx, loc uuid.UUID, keep []uuid.UUID) ([]headRemovalInfo, error) {
	return scanHeads(tx.Query(ctx, `SELECT b.company_id, b.id, c.short_name, b.code, b.name FROM branches b
		JOIN companies c ON c.id = b.company_id
		JOIN locations l ON l.id = b.location_id
		WHERE (l.id = $1 OR l.original_location_id = $1) AND b.is_active AND b.kind = 'head_office' AND NOT (b.company_id = ANY($2))`, loc, keep))
}

// headsOffLocations lists the company's open head office when it is at none of the kept
// locations, which the change would close. The caller holds the company lock.
func headsOffLocations(ctx context.Context, tx pgx.Tx, company uuid.UUID, keep []uuid.UUID) ([]headRemovalInfo, error) {
	return scanHeads(tx.Query(ctx, `SELECT b.company_id, b.id, c.short_name, b.code, b.name FROM branches b
		JOIN companies c ON c.id = b.company_id
		JOIN locations l ON l.id = b.location_id
		WHERE b.company_id = $1 AND b.is_active AND b.kind = 'head_office'
		  AND NOT (b.location_id = ANY($2) OR (l.original_location_id IS NOT NULL AND l.original_location_id = ANY($2)))`, company, keep))
}

func scanHeads(rows pgx.Rows, err error) ([]headRemovalInfo, error) {
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (headRemovalInfo, error) {
		var h headRemovalInfo
		h.Change = removeByUnmap
		err := r.Scan(&h.CompanyID, &h.BranchID, &h.Company, &h.Code, &h.Name)
		return h, err
	})
}

// writeLocationErr answers a failed change: a field problem, a clash of codes, or a server error.
func writeLocationErr(w http.ResponseWriter, r *http.Request, err error) {
	var le errLocation
	switch {
	case errors.As(err, &le):
		invalid(w, map[string]string{le.field: le.msg})
	case writeHeadErr(w, err):
	case isUnique(err):
		invalid(w, map[string]string{"code": codes.MsgDuplicate})
	case codeProblem(err) == "code_locked":
		invalid(w, map[string]string{"code": codes.MsgLocked})
	case codeProblem(err) == "code_format":
		invalid(w, map[string]string{"code": codes.MsgFour})
	default:
		httpx.Internal(w, r, err)
	}
}

// companiesInGroup checks that every id is a company of the group.
func (h *Handler) companiesInGroup(q *req, ids []uuid.UUID) (bool, error) {
	if len(ids) == 0 {
		return true, nil
	}
	var n int
	err := h.pool.QueryRow(q.ctx, `SELECT count(*) FROM companies WHERE group_id = $1 AND id = ANY($2)`, q.nodes.group.ID, ids).Scan(&n)
	seen := map[uuid.UUID]bool{}
	for _, id := range ids {
		seen[id] = true
	}
	return n == len(seen), err
}

func (h *Handler) createLocation(w http.ResponseWriter, r *http.Request) {
	var in locationInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	q, ok := h.groupLoad(w, r, authz.Edit)
	if !ok {
		return
	}
	if f := in.check(true); len(f) > 0 {
		invalid(w, f)
		return
	}
	if ok, err := h.companiesInGroup(q, in.CompanyIDs); err != nil || !ok {
		if err != nil {
			httpx.Internal(w, r, err)
		} else {
			invalid(w, map[string]string{"companyIds": "Choose companies of this group."})
		}
		return
	}
	id := uuid.Must(uuid.NewV7())
	addr, _ := json.Marshal(in.Address)
	err := db.WithTx(q.ctx, h.pool, func(tx pgx.Tx) error {
		if err := lockCompanies(q.ctx, tx, in.CompanyIDs); err != nil {
			return err
		}
		if len(in.CompanyIDs) == 0 {
			if taken, err := codeTaken(q.ctx, tx, q.nodes.group.ID, uuid.Nil, in.code, uuid.Nil); err != nil {
				return err
			} else if taken {
				return errLocation{"code", codes.MsgDuplicate}
			}
			if _, err := tx.Exec(q.ctx, `INSERT INTO locations (id, group_id, code, name, address) VALUES ($1, $2, $3, $4, $5)`,
				id, q.nodes.group.ID, in.code, in.Name, addr); err != nil {
				return err
			}
		} else {
			for i, c := range in.CompanyIDs {
				if taken, err := codeTaken(q.ctx, tx, q.nodes.group.ID, c, in.code, uuid.Nil); err != nil {
					return err
				} else if taken {
					return errLocation{"code", codes.MsgDuplicate}
				}
				row := id
				if i > 0 {
					row = uuid.Must(uuid.NewV7())
				}
				if _, err := tx.Exec(q.ctx, `INSERT INTO locations (id, group_id, company_id, code, name, address) VALUES ($1, $2, $3, $4, $5, $6)`,
					row, q.nodes.group.ID, c, in.code, in.Name, addr); err != nil {
					return err
				}
				if _, _, err := attach(q.ctx, tx, c, row); err != nil {
					return err
				}
			}
		}
		q.audit(tx, "group.location_created", "location", id.String(), map[string]any{"location": in.Name, "code": in.code, "companies": len(in.CompanyIDs)})
		return nil
	})
	if err != nil {
		writeLocationErr(w, r, err)
		return
	}
	h.engine.BumpEpoch()
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": id})
}

// locationInGroup reads the location in the URL, which must belong to the group.
func (h *Handler) locationInGroup(w http.ResponseWriter, r *http.Request, q *req) (uuid.UUID, string, string, bool) {
	id, ok := urlID(w, r, "locationID")
	if !ok {
		return uuid.Nil, "", "", false
	}
	var code, name string
	err := h.pool.QueryRow(q.ctx, `SELECT code, name FROM locations WHERE id = $1 AND group_id = $2 AND deleted_at IS NULL AND retired_at IS NULL`, id, q.nodes.group.ID).Scan(&code, &name)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Fail(w, http.StatusNotFound, "not_found", "Location not found.")
		return uuid.Nil, "", "", false
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return uuid.Nil, "", "", false
	}
	return id, code, name, true
}

// changeLocation saves a location's name and address and copies them to its branches. Its code
// is locked (CODE-LOCK-01): sent is the code the edit named, and anything other than the stored
// code (or nothing) is refused before any write. The companies at the location are locked first,
// in id order, as every other change of their branches does, and the location row is read again
// under that lock so the comparison is with the stored value of that moment.
func changeLocation(q *req, tx pgx.Tx, id uuid.UUID, sent codes.Sent, oldName, name string, addr address) error {
	rows, err := tx.Query(q.ctx, `SELECT DISTINCT company_id FROM branches WHERE location_id = $1`, id)
	if err != nil {
		return err
	}
	companies, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	if err := lockCompanies(q.ctx, tx, companies); err != nil {
		return err
	}
	var stored string
	if err := tx.QueryRow(q.ctx, `SELECT code FROM locations WHERE id = $1 FOR NO KEY UPDATE`, id).Scan(&stored); err != nil {
		return err
	}
	if !sent.Keeps(stored) {
		return errLocation{"code", codes.MsgLocked}
	}
	a, _ := json.Marshal(addr)
	if _, err := tx.Exec(q.ctx, `UPDATE locations SET name = $2, address = $3 WHERE id = $1`, id, name, a); err != nil {
		return err
	}
	if err := syncLocation(q.ctx, tx, id); err != nil {
		return err
	}
	details := map[string]any{"location": name}
	if oldName != name {
		details["previousName"] = oldName
	}
	q.audit(tx, "group.location_updated", "location", id.String(), details)
	return nil
}

func (h *Handler) updateLocation(w http.ResponseWriter, r *http.Request) {
	var in locationInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	q, ok := h.groupLoad(w, r, authz.Edit)
	if !ok {
		return
	}
	id, _, oldName, ok := h.locationInGroup(w, r, q)
	if !ok {
		return
	}
	if f := in.check(false); len(f) > 0 {
		invalid(w, f)
		return
	}
	err := db.WithTx(q.ctx, h.pool, func(tx pgx.Tx) error { return changeLocation(q, tx, id, in.Code, oldName, in.Name, in.Address) })
	if err != nil {
		writeLocationErr(w, r, err)
		return
	}
	h.engine.BumpEpoch()
	w.WriteHeader(http.StatusNoContent)
}

// deleteLocation removes a location that no company has ever used.
func (h *Handler) deleteLocation(w http.ResponseWriter, r *http.Request) {
	q, ok := h.groupLoad(w, r, authz.Edit)
	if !ok {
		return
	}
	id, code, name, ok := h.locationInGroup(w, r, q)
	if !ok {
		return
	}
	var used int
	if err := h.pool.QueryRow(q.ctx, `SELECT count(*) FROM branches WHERE location_id = $1`, id).Scan(&used); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if used > 0 {
		httpx.Fail(w, http.StatusConflict, "in_use", "A company has used this location, so it stays. Take it away from the companies to close it there.")
		return
	}
	err := db.WithTx(q.ctx, h.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(q.ctx, `UPDATE locations SET deleted_at = now(), deleted_by = $2 WHERE id = $1`, id, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "group.location_deleted", "location", id.String(), map[string]any{"location": name, "code": code})
		return nil
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// setLocationCompanies chooses which companies work at a location. Taking away a company whose
// head office is here needs a confirmation that names exactly that company, branch and change.
func (h *Handler) setLocationCompanies(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CompanyIDs []uuid.UUID `json:"companyIds"`
		// ConfirmHeadOfficeRemoval lists the head office designations the person confirmed taking
		// away, as the last refusal named them.
		ConfirmHeadOfficeRemoval []headRemoval `json:"confirmHeadOfficeRemoval"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if q, ok := h.groupLoad(w, r, authz.Edit); ok {
		h.mapLocationCompanies(w, r, q, in.CompanyIDs, in.ConfirmHeadOfficeRemoval)
	}
}

// mapLocationCompanies is setLocationCompanies after the group administrator check.
func (h *Handler) mapLocationCompanies(w http.ResponseWriter, r *http.Request, q *req, companyIDs []uuid.UUID, confirmed []headRemoval) {
	in := struct {
		CompanyIDs               []uuid.UUID
		ConfirmHeadOfficeRemoval []headRemoval
	}{companyIDs, confirmed}
	id, _, name, ok := h.locationInGroup(w, r, q)
	if !ok {
		return
	}
	if ok, err := h.companiesInGroup(q, in.CompanyIDs); err != nil || !ok {
		if err != nil {
			httpx.Internal(w, r, err)
		} else {
			invalid(w, map[string]string{"companyIds": "Choose companies of this group."})
		}
		return
	}
	err := db.WithTx(q.ctx, h.pool, func(tx pgx.Tx) error {
		// Every company of the group, locked in id order before anything is read.
		rows, err := tx.Query(q.ctx, `SELECT id FROM companies WHERE group_id = $1 ORDER BY id FOR UPDATE`, q.nodes.group.ID)
		if err != nil {
			return err
		}
		all, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		keep := in.CompanyIDs
		if keep == nil {
			keep = []uuid.UUID{}
		}
		found, err := headsToUnmap(q.ctx, tx, id, keep)
		if err != nil {
			return err
		}
		if err := confirmRemovals(found, in.ConfirmHeadOfficeRemoval); err != nil {
			return err
		}
		added, removed := 0, 0
		var taken []headChange
		for _, c := range all {
			var changed bool
			var t *headChange
			if slices.Contains(in.CompanyIDs, c) {
				changed, t, err = attach(q.ctx, tx, c, id)
			} else {
				changed, t, err = detach(q.ctx, tx, c, id, true)
			}
			if err != nil {
				return err
			}
			if t != nil {
				taken = append(taken, *t)
			}
			if changed && slices.Contains(in.CompanyIDs, c) {
				added++
			} else if changed {
				removed++
			}
		}
		q.auditTaken(tx, taken)
		q.audit(tx, "group.location_companies", "location", id.String(), map[string]any{"location": name, "added": added, "removed": removed})
		return nil
	})
	if err != nil {
		writeLocationErr(w, r, err)
		return
	}
	h.engine.BumpEpoch()
	w.WriteHeader(http.StatusNoContent)
}

// setCompanyLocations chooses the group locations a company works at. Taking away the location
// of its head office needs a confirmation that names exactly that branch and change.
func (h *Handler) setCompanyLocations(w http.ResponseWriter, r *http.Request) {
	var in struct {
		LocationIDs []uuid.UUID `json:"locationIds"`
		// ConfirmHeadOfficeRemoval lists the head office designation the person confirmed taking
		// away, as the last refusal named it.
		ConfirmHeadOfficeRemoval []headRemoval `json:"confirmHeadOfficeRemoval"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if q, ok := h.groupLoad(w, r, authz.Edit); ok {
		h.mapCompanyLocations(w, r, q, in.LocationIDs, in.ConfirmHeadOfficeRemoval)
	}
}

// mapCompanyLocations is setCompanyLocations after the group administrator check.
func (h *Handler) mapCompanyLocations(w http.ResponseWriter, r *http.Request, q *req, locationIDs []uuid.UUID, confirmed []headRemoval) {
	in := struct {
		LocationIDs              []uuid.UUID
		ConfirmHeadOfficeRemoval []headRemoval
	}{locationIDs, confirmed}
	company, short, ok := h.companyInGroup(w, r, q)
	if !ok {
		return
	}
	err := db.WithTx(q.ctx, h.pool, func(tx pgx.Tx) error {
		if err := lockCompany(q.ctx, tx, company); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `SELECT id, original_location_id FROM locations WHERE group_id = $1 AND deleted_at IS NULL AND retired_at IS NULL`, q.nodes.group.ID)
		if err != nil {
			return err
		}
		type locRow struct {
			id       uuid.UUID
			original *uuid.UUID
		}
		var all []locRow
		for rows.Next() {
			var r locRow
			if err := rows.Scan(&r.id, &r.original); err != nil {
				rows.Close()
				return err
			}
			all = append(all, r)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		ids := make([]uuid.UUID, len(all))
		for i, r := range all {
			ids[i] = r.id
		}
		for _, l := range in.LocationIDs {
			if !slices.Contains(ids, l) {
				return errLocation{"locationIds", "Choose locations of this group."}
			}
		}
		// The head office this change would close, read under the company lock.
		keep := in.LocationIDs
		if keep == nil {
			keep = []uuid.UUID{}
		}
		kept := func(r locRow) bool {
			if slices.Contains(keep, r.id) {
				return true
			}
			return r.original != nil && slices.Contains(keep, *r.original)
		}
		found, err := headsOffLocations(q.ctx, tx, company, keep)
		if err != nil {
			return err
		}
		if err := confirmRemovals(found, in.ConfirmHeadOfficeRemoval); err != nil {
			return err
		}
		added, removed := 0, 0
		var taken []headChange
		// The order of the ticked locations makes no difference: every newly opened one is an
		// ordinary branch (ORG-01).
		for _, r := range all {
			l := r.id
			var changed bool
			var t *headChange
			open := kept(r)
			if open {
				changed, t, err = attach(q.ctx, tx, company, l)
			} else {
				changed, t, err = detach(q.ctx, tx, company, l, true)
			}
			if err != nil {
				if le, ok := err.(errLocation); ok {
					le.field = "locationIds"
					return le
				}
				return err
			}
			if t != nil {
				taken = append(taken, *t)
			}
			if changed {
				if open {
					added++
				} else {
					removed++
				}
			}
		}
		q.auditTaken(tx, taken)
		q.audit(tx, "group.company_locations", "company", company.String(), map[string]any{"company": short, "added": added, "removed": removed})
		return nil
	})
	if err != nil {
		writeLocationErr(w, r, err)
		return
	}
	h.engine.BumpEpoch()
	w.WriteHeader(http.StatusNoContent)
}
