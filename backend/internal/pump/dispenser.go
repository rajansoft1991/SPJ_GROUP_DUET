package pump

import (
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
)

// The Dispenser master (schema 3): the pump unit on the forecourt that holds nozzles. It records
// what is where; readings, sales and stock still go by nozzle and tank.

func (h *Handler) createDispenser(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BranchID string `json:"branchId"`
		Code     string `json:"code"`
		Name     string `json:"name"`
		Make     string `json:"make"`
		SerialNo string `json:"serialNo"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	f := fieldErrors{}
	branch, err := uuid.Parse(in.BranchID)
	if err != nil || !q.branchAllowed(ResSetup, authz.Create, branch) {
		f["branchId"] = "Choose a branch where you may set up the pump."
	}
	code := strings.ToUpper(strings.TrimSpace(in.Code))
	if !codePattern.MatchString(code) {
		f["code"] = "Use 1 to 20 capital letters, digits, - or _."
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = code
	}
	if len([]rune(name)) > 80 {
		f["name"] = "Use at most 80 characters."
	}
	mk, serial := optText(in.Make), optText(in.SerialNo)
	if mk != nil && len([]rune(*mk)) > 80 {
		f["make"] = "Use at most 80 characters."
	}
	if serial != nil && len([]rune(*serial)) > 40 {
		f["serialNo"] = "Use at most 40 characters."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	var id uuid.UUID
	err = h.tx(q, ResSetup, authz.Create, func(tx pgx.Tx) error {
		id = uuid.New()
		if _, err := tx.Exec(q.ctx, `INSERT INTO pump_dispensers (id, company_id, branch_id, code, name, make, serial_no, created_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			id, q.company, branch, code, name, mk, serial, q.p.UserID); err != nil {
			var pe *pgconn.PgError
			if errors.As(err, &pe) && pe.Code == "23505" {
				return fieldErrors{"code": "This branch already has a dispenser with this code."}
			}
			return err
		}
		q.audit(tx, "dispenser_created", "pump_dispenser", id.String(), map[string]any{"code": code})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": id})
}

// setNozzleDispenser puts a nozzle on a dispenser of its own branch, or takes it off one.
func (h *Handler) setNozzleDispenser(w http.ResponseWriter, r *http.Request) {
	nozzle, err := uuid.Parse(chi.URLParam(r, "nozzleID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		DispenserID *string `json:"dispenserId"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	var disp *uuid.UUID
	if in.DispenserID != nil && *in.DispenserID != "" {
		d, err := uuid.Parse(*in.DispenserID)
		if err != nil {
			reply(w, r, fieldErrors{"dispenserId": "Choose a dispenser."})
			return
		}
		disp = &d
	}
	q := begin(r)
	err = h.tx(q, ResSetup, authz.Edit, func(tx pgx.Tx) error {
		var nb uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT branch_id FROM pump_nozzles WHERE id = $1 FOR UPDATE`, nozzle).Scan(&nb); err != nil {
			return err
		}
		if !q.branchAllowed(ResSetup, authz.Edit, nb) {
			return errNoAccess
		}
		if disp != nil {
			var db uuid.UUID
			var active bool
			if err := tx.QueryRow(q.ctx, `SELECT branch_id, is_active FROM pump_dispensers WHERE id = $1`, *disp).Scan(&db, &active); err != nil || db != nb || !active {
				return fieldErrors{"dispenserId": "Choose an active dispenser of the nozzle's branch."}
			}
		}
		if _, err := tx.Exec(q.ctx, `UPDATE pump_nozzles SET dispenser_id = $2, version = version + 1 WHERE id = $1`, nozzle, disp); err != nil {
			return err
		}
		q.audit(tx, "nozzle_dispenser_set", "pump_nozzle", nozzle.String(), map[string]any{"dispenser": disp})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func optText(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}
