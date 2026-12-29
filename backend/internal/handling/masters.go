package handling

import (
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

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
	var in struct {
		BranchID, VehicleNo, Kind, Owner, Capacity, TransporterID, SupplierID string
		InsuranceUpto, FitnessUpto, PermitUpto, PucUpto                       string
	}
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
	case "own", "transporter", "direct", "vendor":
	default:
		f["kind"] = "Choose own, from a local transporter, hired direct from the owner, or the vendor's."
	}
	var transporter *uuid.UUID
	if in.Kind == "transporter" {
		t, err := uuid.Parse(in.TransporterID)
		if err != nil {
			f["transporterId"] = "Choose the local transporter who provides it."
		}
		transporter = &t
	}
	var supplier *uuid.UUID
	if in.Kind == "direct" {
		s, err := uuid.Parse(in.SupplierID)
		if err != nil {
			f["supplierId"] = "Choose the owner's party ledger (a supplier): the truck's hire is owed there."
		}
		supplier = &s
	}
	owner := optText(in.Owner)
	var capacity *string
	if strings.TrimSpace(in.Capacity) != "" {
		c := q3(parseQty(in.Capacity, f, "capacity"))
		capacity = &c
	}
	papers := vehiclePapers(in.InsuranceUpto, in.FitnessUpto, in.PermitUpto, in.PucUpto, f)
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	var id uuid.UUID
	err = h.tx(q, ResSetup, authz.Create, func(tx pgx.Tx) error {
		if transporter != nil {
			var tb uuid.UUID
			var active bool
			if err := tx.QueryRow(q.ctx, `SELECT branch_id, is_active FROM handling_transporters WHERE id = $1`, *transporter).Scan(&tb, &active); err != nil || tb != branch || !active {
				return fieldErrors{"transporterId": "Choose an active transporter of the same branch."}
			}
		}
		if supplier != nil {
			if err := checkSupplier(q, tx, *supplier, "supplierId"); err != nil {
				return err
			}
		}
		if err := tx.QueryRow(q.ctx, `INSERT INTO handling_vehicles (company_id, branch_id, vehicle_no, kind, owner, capacity, transporter_id, supplier_id, created_by,
			insurance_upto, fitness_upto, permit_upto, puc_upto)
			VALUES ($1, $2, $3, $4, $5, $6::numeric, $7, $8, $9, $10::date, $11::date, $12::date, $13::date) RETURNING id`,
			q.company, branch, no, in.Kind, owner, capacity, transporter, supplier, q.p.UserID, papers[0], papers[1], papers[2], papers[3]).Scan(&id); err != nil {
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

// setActive switches a master on or off. An inactive master stays on the records that used it but
// cannot be chosen for new work. Each kind has its own statement: the table never comes from the
// request.
func (h *Handler) setActive(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct{ Active *bool }
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.Active == nil {
		reply(w, r, fieldErrors{"active": "Say whether it is active."})
		return
	}
	kind := chi.URLParam(r, "kind")
	var branchSQL, updateSQL string
	switch kind {
	case "sites":
		branchSQL, updateSQL = `SELECT branch_id FROM handling_sites WHERE id = $1`, `UPDATE handling_sites SET is_active = $2 WHERE id = $1`
	case "gangs":
		branchSQL, updateSQL = `SELECT branch_id FROM handling_gangs WHERE id = $1`, `UPDATE handling_gangs SET is_active = $2 WHERE id = $1`
	case "vehicles":
		branchSQL, updateSQL = `SELECT branch_id FROM handling_vehicles WHERE id = $1`, `UPDATE handling_vehicles SET is_active = $2 WHERE id = $1`
	case "transporters":
		branchSQL, updateSQL = `SELECT branch_id FROM handling_transporters WHERE id = $1`, `UPDATE handling_transporters SET is_active = $2 WHERE id = $1`
	case "distances":
		branchSQL, updateSQL = `SELECT branch_id FROM handling_distances WHERE id = $1`, `UPDATE handling_distances SET is_active = $2 WHERE id = $1`
	case "contracts":
		branchSQL, updateSQL = `SELECT branch_id FROM handling_contracts WHERE id = $1`, `UPDATE handling_contracts SET is_active = $2 WHERE id = $1`
	case "gang-types":
		updateSQL = `UPDATE handling_gang_types SET is_active = $2 WHERE id = $1 AND company_id = $3`
	case "services":
		updateSQL = `UPDATE handling_services SET is_active = $2 WHERE id = $1 AND company_id = $3`
	case "parties":
		updateSQL = `UPDATE handling_parties SET is_active = $2 WHERE id = $1 AND company_id = $3`
	case "rake-lookups":
		updateSQL = `UPDATE handling_rake_lookups SET is_active = $2 WHERE id = $1 AND company_id = $3`
	default:
		reply(w, r, pgx.ErrNoRows)
		return
	}
	q := begin(r)
	err = h.tx(q, ResSetup, authz.Edit, func(tx pgx.Tx) error {
		var tag pgconn.CommandTag
		var err error
		if branchSQL != "" {
			var branch uuid.UUID
			if err := tx.QueryRow(q.ctx, branchSQL, id).Scan(&branch); err != nil {
				return err
			}
			if !q.branchAllowed(ResSetup, authz.Edit, branch) {
				return errNoAccess
			}
			// A contract switched back on must not overlap the one in force since.
			if kind == "contracts" && *in.Active {
				var cust uuid.UUID
				var from time.Time
				var to *time.Time
				if err := tx.QueryRow(q.ctx, `SELECT customer_id, valid_from, valid_to FROM handling_contracts WHERE id = $1`, id).Scan(&cust, &from, &to); err != nil {
					return err
				}
				if err := contractClash(q, tx, branch, cust, from, to, id, "active"); err != nil {
					return err
				}
			}
			tag, err = tx.Exec(q.ctx, updateSQL, id, *in.Active)
		} else {
			tag, err = tx.Exec(q.ctx, updateSQL, id, *in.Active, q.company)
		}
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		q.audit(tx, "master_active_set", "handling_"+strings.ReplaceAll(kind, "-", "_"), id.String(), map[string]any{"active": *in.Active})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// createTransporter adds a local transporter who provides trucks at the rake point, with its party
// ledger. Its hire comes from the Truck Rate Master.
func (h *Handler) createTransporter(w http.ResponseWriter, r *http.Request) {
	var in struct{ BranchID, Code, Name, Phone, SupplierID, PAN, GSTMode, TDSDeclaredOn string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	f := fieldErrors{}
	branch, err := uuid.Parse(in.BranchID)
	if err != nil || !q.branchAllowed(ResSetup, authz.Create, branch) {
		f["branchId"] = "Choose a branch where you may set up H&T."
	}
	pan := readPAN(in.PAN, f)
	mode := in.GSTMode
	if mode == "" {
		mode = "none"
	}
	if mode != "none" && mode != "rcm" && mode != "forward" {
		f["gstMode"] = "Choose: not a goods transport agency, a GTA under reverse charge, or a GTA charging GST."
	}
	var declared *time.Time
	if strings.TrimSpace(in.TDSDeclaredOn) != "" {
		d, err := time.Parse("2006-01-02", in.TDSDeclaredOn)
		if err != nil || d.After(istDate(time.Now())) {
			f["tdsDeclaredOn"] = "Give the date of its declaration; not in the future."
		}
		declared = &d
		if pan == nil {
			f["pan"] = "The section 194C(6) declaration holds only with the transporter's PAN."
		}
	}
	code := strings.ToUpper(strings.TrimSpace(in.Code))
	if !codePattern.MatchString(code) {
		f["code"] = "Use 1 to 20 capital letters, digits, - or _."
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || len([]rune(name)) > 80 {
		f["name"] = "Give the transporter's name, up to 80 characters."
	}
	sup, err := uuid.Parse(in.SupplierID)
	if err != nil {
		f["supplierId"] = "Choose the transporter's party ledger (a supplier)."
	}
	phone := optText(in.Phone)
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	var id uuid.UUID
	err = h.tx(q, ResSetup, authz.Create, func(tx pgx.Tx) error {
		if err := checkSupplier(q, tx, sup, "supplierId"); err != nil {
			return err
		}
		if err := tx.QueryRow(q.ctx, `INSERT INTO handling_transporters (company_id, branch_id, code, name, phone, supplier_id, created_by, pan, gst_mode, tds_declared_on)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING id`, q.company, branch, code, name, phone, sup, q.p.UserID, pan, mode, declared).Scan(&id); err != nil {
			return err
		}
		q.audit(tx, "transporter_created", "handling_transporter", id.String(), map[string]any{"code": code, "supplier": sup})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": id})
}

// readPAN reads an optional PAN.
func readPAN(s string, f fieldErrors) *string {
	p := strings.ToUpper(strings.TrimSpace(s))
	if p == "" {
		return nil
	}
	if !panRe.MatchString(p) {
		f["pan"] = "A PAN has 5 letters, 4 digits and a letter."
	}
	return &p
}

var panRe = regexp.MustCompile(`^[A-Z]{5}[0-9]{4}[A-Z]$`)

// checkSupplier refuses a party ledger that is not an active supplier of the company.
func checkSupplier(q *req, tx pgx.Tx, id uuid.UUID, field string) error {
	var active bool
	if err := tx.QueryRow(q.ctx, `SELECT is_active FROM suppliers WHERE id = $1 AND company_id = $2`, id, q.company).Scan(&active); err != nil || !active {
		return fieldErrors{field: "Choose an active supplier of this company as the party ledger."}
	}
	return nil
}

// createTruckRate sets the hire for a truck on a route, a tonne, a bag or a trip, from a date: for
// one transporter's trucks, or (no transporter) for trucks hired direct and transporters without a
// rate of their own.
func (h *Handler) createTruckRate(w http.ResponseWriter, r *http.Request) {
	var in struct{ BranchID, DistanceID, TransporterID, Basis, Rate, ValidFrom string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	f := fieldErrors{}
	branch, err := uuid.Parse(in.BranchID)
	if err != nil || !q.branchAllowed(ResSetup, authz.Create, branch) {
		f["branchId"] = "Choose a branch where you may set up H&T."
	}
	dist, err := uuid.Parse(in.DistanceID)
	if err != nil {
		f["distanceId"] = "Choose the route from the Distance Master."
	}
	var transporter *uuid.UUID
	if strings.TrimSpace(in.TransporterID) != "" {
		t, err := uuid.Parse(in.TransporterID)
		if err != nil {
			f["transporterId"] = "Choose the transporter, or leave it blank for every truck."
		}
		transporter = &t
	}
	basis := strings.ToUpper(strings.TrimSpace(in.Basis))
	if basis != "MT" && basis != "BAG" && basis != "TRIP" {
		f["basis"] = "Choose a tonne (MT), a bag or a trip."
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
		var db uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT branch_id FROM handling_distances WHERE id = $1`, dist).Scan(&db); err != nil || db != branch {
			return fieldErrors{"distanceId": "Choose a route of the same branch."}
		}
		if transporter != nil {
			var tb uuid.UUID
			if err := tx.QueryRow(q.ctx, `SELECT branch_id FROM handling_transporters WHERE id = $1`, *transporter).Scan(&tb); err != nil || tb != branch {
				return fieldErrors{"transporterId": "Choose a transporter of the same branch."}
			}
		}
		// Hire already billed was worked out at the rate then in force.
		var billed bool
		if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM handling_loads l JOIN handling_vehicles v ON v.id = l.vehicle_id
			WHERE l.distance_id = $1 AND l.hire_id IS NOT NULL AND l.load_date >= $2 AND ($3::uuid IS NULL OR v.transporter_id = $3))`, dist, from, transporter).Scan(&billed); err != nil {
			return err
		}
		if billed {
			return fieldErrors{"validFrom": "Truck hire on this route is already billed on or after this date; start the new rate after it."}
		}
		if err := tx.QueryRow(q.ctx, `INSERT INTO handling_truck_rates (company_id, branch_id, distance_id, transporter_id, basis, rate, valid_from, created_by)
			VALUES ($1, $2, $3, $4, $5, $6::numeric, $7, $8) RETURNING id`, q.company, branch, dist, transporter, basis, tax.Money(rate), from, q.p.UserID).Scan(&id); err != nil {
			return err
		}
		q.audit(tx, "truck_rate_set", "handling_truck_rate", id.String(), map[string]any{"route": dist, "transporter": transporter, "basis": basis, "rate": tax.Money(rate), "from": in.ValidFrom})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": id})
}

// vehiclePapers reads the four paper dates (insurance, fitness, permit, PUC); a blank one is not kept.
func vehiclePapers(ins, fit, per, puc string, f fieldErrors) [4]*string {
	var out [4]*string
	for i, x := range []struct{ v, field string }{{ins, "insuranceUpto"}, {fit, "fitnessUpto"}, {per, "permitUpto"}, {puc, "pucUpto"}} {
		v := strings.TrimSpace(x.v)
		if v == "" {
			continue
		}
		if _, err := time.Parse("2006-01-02", v); err != nil {
			f[x.field] = "Give the date the paper is valid up to."
			continue
		}
		out[i] = &v
	}
	return out
}

// setVehiclePapers records renewed papers of a vehicle.
func (h *Handler) setVehiclePapers(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "vehicleID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct{ InsuranceUpto, FitnessUpto, PermitUpto, PucUpto string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	papers := vehiclePapers(in.InsuranceUpto, in.FitnessUpto, in.PermitUpto, in.PucUpto, f)
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	err = h.tx(q, ResSetup, authz.Edit, func(tx pgx.Tx) error {
		var branch uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT branch_id FROM handling_vehicles WHERE id = $1 FOR UPDATE`, id).Scan(&branch); err != nil {
			return err
		}
		if !q.branchAllowed(ResSetup, authz.Edit, branch) {
			return errNoAccess
		}
		if _, err := tx.Exec(q.ctx, `UPDATE handling_vehicles SET insurance_upto = $2::date, fitness_upto = $3::date, permit_upto = $4::date, puc_upto = $5::date WHERE id = $1`,
			id, papers[0], papers[1], papers[2], papers[3]); err != nil {
			return err
		}
		q.audit(tx, "vehicle_papers_set", "handling_vehicle", id.String(), map[string]any{"insurance": papers[0], "fitness": papers[1], "permit": papers[2], "puc": papers[3]})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
