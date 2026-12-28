package handling

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// Handling masters beyond sites and gangs: gang group types, the Labour Charges Master, the Vehicle
// Master and the Distance Master.

func (h *Handler) createGangType(w http.ResponseWriter, r *http.Request) {
	var in struct{ Code, Name string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	code := strings.ToUpper(strings.TrimSpace(in.Code))
	if !codePattern.MatchString(code) {
		f["code"] = "Use 1 to 20 capital letters, digits, - or _."
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || len([]rune(name)) > 80 {
		f["name"] = "Give the group type a name of up to 80 characters."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	var id uuid.UUID
	err := h.tx(q, ResSetup, authz.Create, func(tx pgx.Tx) error {
		if err := tx.QueryRow(q.ctx, `INSERT INTO handling_gang_types (company_id, code, name, created_by) VALUES ($1, $2, $3, $4) RETURNING id`,
			q.company, code, name, q.p.UserID).Scan(&id); err != nil {
			return err
		}
		q.audit(tx, "gang_type_created", "handling_gang_type", id.String(), map[string]any{"code": code})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": id})
}

// createLabourRate sets what a gang type earns a tonne for an operation at a branch from a date.
// A later rate takes over from its date; work before it keeps the rate in force then.
func (h *Handler) createLabourRate(w http.ResponseWriter, r *http.Request) {
	var in struct{ BranchID, SiteID, GangTypeID, Operation, Basis, Rate, ValidFrom string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	f := fieldErrors{}
	branch, err := uuid.Parse(in.BranchID)
	if err != nil || !q.branchAllowed(ResSetup, authz.Create, branch) {
		f["branchId"] = "Choose a branch where you may set up Handling."
	}
	gtype, err := uuid.Parse(in.GangTypeID)
	if err != nil {
		f["gangTypeId"] = "Choose the gang group type."
	}
	if in.Operation != "direct" && in.Operation != "indirect" {
		f["operation"] = "Choose Direct or Indirect."
	}
	basis := strings.ToUpper(strings.TrimSpace(in.Basis))
	if basis != "MT" && basis != "BAG" {
		f["basis"] = "Choose whether the gang is paid a tonne (MT) or a bag."
	}
	var site *uuid.UUID
	if strings.TrimSpace(in.SiteID) != "" {
		s, err := uuid.Parse(in.SiteID)
		if err != nil {
			f["siteId"] = "Choose the rake point, or leave it blank for every rake point."
		}
		site = &s
	}
	rate := parseMoney(in.Rate, f, "rate", false)
	from, err := time.Parse("2006-01-02", in.ValidFrom)
	if err != nil {
		f["validFrom"] = "Give the date the rate starts."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	var id uuid.UUID
	err = h.tx(q, ResSetup, authz.Create, func(tx pgx.Tx) error {
		var active bool
		if err := tx.QueryRow(q.ctx, `SELECT is_active FROM handling_gang_types WHERE id = $1 AND company_id = $2`, gtype, q.company).Scan(&active); err != nil || !active {
			return fieldErrors{"gangTypeId": "Choose an active gang group type."}
		}
		if site != nil {
			var sb uuid.UUID
			var kind string
			if err := tx.QueryRow(q.ctx, `SELECT branch_id, kind FROM handling_sites WHERE id = $1`, *site).Scan(&sb, &kind); err != nil || sb != branch || kind != "rake_point" {
				return fieldErrors{"siteId": "Choose a rake point of the same branch."}
			}
		}
		// Wages already posted were worked out at the rate then in force; a rate dated on or before
		// their work would change what they should have been.
		var paid bool
		if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM handling_unloads u JOIN handling_gangs g ON g.id = u.gang_id JOIN handling_jobs j ON j.id = u.job_id
			WHERE j.branch_id = $1 AND g.gang_type_id = $2 AND u.operation = $3 AND u.labour_id IS NOT NULL AND u.work_date >= $4)`, branch, gtype, in.Operation, from).Scan(&paid); err != nil {
			return err
		}
		if paid {
			return fieldErrors{"validFrom": "Wages of this gang type are already posted on or after this date; start the new rate after the last posted work."}
		}
		if err := tx.QueryRow(q.ctx, `INSERT INTO handling_labour_rates (company_id, branch_id, site_id, gang_type_id, operation, basis, rate, valid_from, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8, $9) RETURNING id`, q.company, branch, site, gtype, in.Operation, basis, tax.Money(rate), from, q.p.UserID).Scan(&id); err != nil {
			return err
		}
		q.audit(tx, "labour_rate_set", "handling_labour_rate", id.String(), map[string]any{"gangType": gtype, "site": site, "operation": in.Operation, "basis": basis, "rate": tax.Money(rate), "from": in.ValidFrom})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": id})
}

func (h *Handler) createVehicle(w http.ResponseWriter, r *http.Request) {
	var in struct{ BranchID, VehicleNo, Kind, Owner, Capacity string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	f := fieldErrors{}
	branch, err := uuid.Parse(in.BranchID)
	if err != nil || !q.branchAllowed(ResSetup, authz.Create, branch) {
		f["branchId"] = "Choose a branch where you may set up Handling."
	}
	no := strings.ToUpper(strings.Join(strings.Fields(in.VehicleNo), " "))
	if len(no) < 4 || len(no) > 20 {
		f["vehicleNo"] = "Give the registration number, such as JH02AB1234."
	}
	switch in.Kind {
	case "own", "hired", "vendor":
	default:
		f["kind"] = "Choose own, hired or the vendor's."
	}
	owner := optText(in.Owner)
	var capacity *string
	if strings.TrimSpace(in.Capacity) != "" {
		c := q3(parseQty(in.Capacity, f, "capacity"))
		capacity = &c
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	var id uuid.UUID
	err = h.tx(q, ResSetup, authz.Create, func(tx pgx.Tx) error {
		if err := tx.QueryRow(q.ctx, `INSERT INTO handling_vehicles (company_id, branch_id, vehicle_no, kind, owner, capacity, created_by) VALUES ($1, $2, $3, $4, $5, $6::numeric, $7) RETURNING id`,
			q.company, branch, no, in.Kind, owner, capacity, q.p.UserID).Scan(&id); err != nil {
			return err
		}
		q.audit(tx, "vehicle_created", "handling_vehicle", id.String(), map[string]any{"vehicleNo": no, "kind": in.Kind})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": id})
}

// createDistance records the km from a rake point to a warehouse or godown, or to a place.
func (h *Handler) createDistance(w http.ResponseWriter, r *http.Request) {
	var in struct{ BranchID, FromSiteID, ToSiteID, ToPlace, Km string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	f := fieldErrors{}
	branch, err := uuid.Parse(in.BranchID)
	if err != nil || !q.branchAllowed(ResSetup, authz.Create, branch) {
		f["branchId"] = "Choose a branch where you may set up Handling."
	}
	from, err := uuid.Parse(in.FromSiteID)
	if err != nil {
		f["fromSiteId"] = "Choose the rake point."
	}
	var toSite *uuid.UUID
	place := optText(in.ToPlace)
	if strings.TrimSpace(in.ToSiteID) != "" {
		t, err := uuid.Parse(in.ToSiteID)
		if err != nil {
			f["toSiteId"] = "Choose the warehouse or godown."
		}
		toSite = &t
	}
	if (toSite == nil) == (place == nil) {
		f["toSiteId"] = "Choose a warehouse or godown, or give a place, not both."
	}
	km, err := tax.ParseFixed(strings.TrimSpace(in.Km), 1)
	if err != nil || km <= 0 || km > 20000 {
		f["km"] = "Give the km, above 0 and up to 2,000, with up to 1 decimal."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	var id uuid.UUID
	err = h.tx(q, ResSetup, authz.Create, func(tx pgx.Tx) error {
		var fb uuid.UUID
		var kind string
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, kind FROM handling_sites WHERE id = $1`, from).Scan(&fb, &kind); err != nil || fb != branch || kind != "rake_point" {
			return fieldErrors{"fromSiteId": "Choose a rake point of the same branch."}
		}
		if toSite != nil {
			if err := tx.QueryRow(q.ctx, `SELECT branch_id, kind FROM handling_sites WHERE id = $1`, *toSite).Scan(&fb, &kind); err != nil || fb != branch || kind == "rake_point" {
				return fieldErrors{"toSiteId": "Choose a warehouse or godown of the same branch."}
			}
		}
		if err := tx.QueryRow(q.ctx, `INSERT INTO handling_distances (company_id, branch_id, from_site_id, to_site_id, to_place, km, created_by) VALUES ($1, $2, $3, $4, $5, $6::numeric, $7) RETURNING id`,
			q.company, branch, from, toSite, place, tax.FormatFixed(km, 1), q.p.UserID).Scan(&id); err != nil {
			return err
		}
		q.audit(tx, "distance_created", "handling_distance", id.String(), map[string]any{"from": from, "toSite": toSite, "toPlace": place, "km": tax.FormatFixed(km, 1)})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": id})
}
