package mpump

import (
	"errors"
	"fmt"
	"net/http"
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

// Moving Pump masters (stage 1): the branch's RO and products, its tankers and other units with their
// own calibration charts, its staff by role and its rates over time. Nothing here is hardcoded: no
// vehicle, capacity, person or product.

var unitKinds = map[string]string{"tanker": "Tanker", "storage": "Storage tank", "metered": "Metered point (no stock)", "logical": "Logical unit (no stock, no meter)"}

// staffRoles are the roles a branch's people hold for the dependent Particular lists.
var staffRoles = map[string]string{"day_manager": "Day Manager", "supervisor": "Supervisor", "dsm": "DSM", "driver": "Driver"}

type unitView struct {
	ID          string  `json:"id"`
	Code        string  `json:"code"`
	Name        string  `json:"name"`
	Kind        string  `json:"kind"`
	Vehicle     *string `json:"vehicle"`
	ItemID      *string `json:"itemId"`
	Item        *string `json:"item"`
	Capacity    *string `json:"capacity"`
	Compartment *int    `json:"compartments"`
	MeterCode   *string `json:"meterCode"`
	Active      bool    `json:"active"`
	ChartPoints int     `json:"chartPoints"`
	Stock       string  `json:"stock"`
}

func loadUnits(q *req, tx pgx.Tx, branch uuid.UUID) ([]unitView, error) {
	rows, err := tx.Query(q.ctx, `
		SELECT u.id::text, u.code, u.name, u.kind, u.vehicle, u.item_id::text, i.name, u.capacity::text, u.compartments, u.meter_code, u.is_active,
		       (SELECT count(*) FROM mpump_unit_charts c WHERE c.unit_id = u.id)::int,
		       COALESCE((SELECT sum(m.qty) FROM mpump_unit_moves m WHERE m.unit_id = u.id), 0)::numeric(14,3)::text
		  FROM mpump_units u LEFT JOIN items i ON i.id = u.item_id
		 WHERE u.branch_id = $1 ORDER BY u.kind <> 'tanker', u.code`, branch)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (unitView, error) {
		var x unitView
		return x, r.Scan(&x.ID, &x.Code, &x.Name, &x.Kind, &x.Vehicle, &x.ItemID, &x.Item, &x.Capacity, &x.Compartment, &x.MeterCode, &x.Active, &x.ChartPoints, &x.Stock)
	})
	if out == nil {
		out = []unitView{}
	}
	return out, err
}

// setup answers GET /mpump/setup?branch=: the branch's settings, products, units, staff roles and rates.
func (h *Handler) setup(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil || !q.branchAllowed(ResSetup, authz.View, branch) {
		reply(w, r, fieldErrors{"branch": "Choose a branch where the Moving Pump is on."})
		return
	}
	out := map[string]any{}
	err = h.tx(q, ResSetup, authz.View, func(tx pgx.Tx) error {
		var roCode, roName, customer, cashAcc, bankAcc *string
		maxShifts := 1
		err := tx.QueryRow(q.ctx, `SELECT ro_code, ro_name, max_shifts, customer_id::text, cash_account_id::text, bank_account_id::text FROM mpump_branches WHERE branch_id = $1`, branch).
			Scan(&roCode, &roName, &maxShifts, &customer, &cashAcc, &bankAcc)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		br := map[string]any{"configured": err == nil, "roCode": roCode, "roName": roName, "maxShifts": maxShifts, "customerId": customer, "cashAccountId": cashAcc, "bankAccountId": bankAcc}
		if err == nil {
			vals := make([]*string, len(postingAccounts))
			dest, cols := []any{}, []string{}
			for i, a := range postingAccounts {
				dest, cols = append(dest, &vals[i]), append(cols, a.col+"::text")
			}
			if err := tx.QueryRow(q.ctx, `SELECT `+strings.Join(cols, ", ")+` FROM mpump_branches WHERE branch_id = $1`, branch).Scan(dest...); err != nil {
				return err
			}
			for i, a := range postingAccounts {
				br[a.field] = vals[i]
			}
		}
		out["branch"] = br
		type product struct {
			ID   string `json:"id"`
			Name string `json:"name"`
			Rate string `json:"rate"`
		}
		rows, err := tx.Query(q.ctx, `SELECT i.id::text, i.name, COALESCE((SELECT r.rate::text FROM mpump_rates r WHERE r.branch_id = $1 AND r.item_id = i.id AND r.effective_from <= now()
			ORDER BY r.effective_from DESC LIMIT 1), '') FROM mpump_products p JOIN items i ON i.id = p.item_id WHERE p.branch_id = $1 ORDER BY i.name`, branch)
		if err != nil {
			return err
		}
		products, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (product, error) {
			var x product
			return x, r.Scan(&x.ID, &x.Name, &x.Rate)
		})
		if err != nil {
			return err
		}
		if products == nil {
			products = []product{}
		}
		out["products"] = products
		units, err := loadUnits(q, tx, branch)
		if err != nil {
			return err
		}
		out["units"] = units
		type staff struct {
			EmployeeID string `json:"employeeId"`
			Name       string `json:"name"`
			Role       string `json:"role"`
		}
		rows, err = tx.Query(q.ctx, `SELECT s.employee_id::text, e.code || ' ' || e.name, s.role FROM mpump_staff_roles s JOIN employees e ON e.id = s.employee_id
			WHERE s.branch_id = $1 ORDER BY s.role, e.name`, branch)
		if err != nil {
			return err
		}
		roles, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (staff, error) {
			var x staff
			return x, r.Scan(&x.EmployeeID, &x.Name, &x.Role)
		})
		if err != nil {
			return err
		}
		if roles == nil {
			roles = []staff{}
		}
		out["staffRoles"] = roles
		type rate struct {
			Item string    `json:"item"`
			Rate string    `json:"rate"`
			From time.Time `json:"from"`
			By   *string   `json:"by"`
		}
		rows, err = tx.Query(q.ctx, `SELECT i.name, r.rate::text, r.effective_from, u.full_name FROM mpump_rates r JOIN items i ON i.id = r.item_id
			LEFT JOIN users u ON u.id = r.created_by WHERE r.branch_id = $1 ORDER BY r.effective_from DESC LIMIT 50`, branch)
		if err != nil {
			return err
		}
		rates, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (rate, error) {
			var x rate
			return x, r.Scan(&x.Item, &x.Rate, &x.From, &x.By)
		})
		if err != nil {
			return err
		}
		if rates == nil {
			rates = []rate{}
		}
		out["rates"] = rates
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	out["unitKinds"], out["roles"] = unitKinds, staffRoles
	httpx.JSON(w, http.StatusOK, out)
}

// saveBranch answers PUT /mpump/branches/{branchID}: the RO, the products sold and the shifts a day may
// run. More than one shift a day stays off until the owner allows it (the observed operation is one
// full-day shift). A branch that runs the Fixed Pump is refused: the Moving Pump is a business of its
// own and takes a branch of its own (G5), so the two never share a branch's stock.
func (h *Handler) saveBranch(w http.ResponseWriter, r *http.Request) {
	branch, err := uuid.Parse(chi.URLParam(r, "branchID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		ROCode        string   `json:"roCode"`
		ROName        string   `json:"roName"`
		MaxShifts     int      `json:"maxShifts"`
		Products      []string `json:"products"`
		CustomerID    string   `json:"customerId"`
		CashAccountID string   `json:"cashAccountId"`
		BankAccountID string   `json:"bankAccountId"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	if !q.branchAllowed(ResSetup, authz.Edit, branch) {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	f := fieldErrors{}
	if in.MaxShifts == 0 {
		in.MaxShifts = 1
	}
	if in.MaxShifts < 1 || in.MaxShifts > 5 {
		f["maxShifts"] = "Choose 1 to 5 shifts a day."
	}
	if len(strings.TrimSpace(in.ROCode)) > 40 {
		f["roCode"] = "Up to 40 characters."
	}
	if len(strings.TrimSpace(in.ROName)) > 120 {
		f["roName"] = "Up to 120 characters."
	}
	if len(in.Products) == 0 {
		f["products"] = "Choose the products this Moving Pump sells."
	}
	optID := func(s, field, msg string) *uuid.UUID {
		if strings.TrimSpace(s) == "" {
			return nil
		}
		id, err := uuid.Parse(s)
		if err != nil {
			f[field] = msg
			return nil
		}
		return &id
	}
	customer := optID(in.CustomerID, "customerId", "Choose the summary party.")
	cash := optID(in.CashAccountID, "cashAccountId", "Choose the cash account.")
	bank := optID(in.BankAccountID, "bankAccountId", "Choose the bank account.")
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	err = h.tx(q, ResSetup, authz.Edit, func(tx pgx.Tx) error {
		var fixed bool
		if err := tx.QueryRow(q.ctx, `SELECT to_regclass('pump_tanks') IS NOT NULL`).Scan(&fixed); err != nil {
			return err
		}
		if fixed {
			if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM pump_tanks WHERE branch_id = $1 AND is_active)`, branch).Scan(&fixed); err != nil {
				return err
			}
			if fixed {
				return problem(http.StatusConflict, "fixed_pump_branch", "This branch runs the Fixed Pump. The Moving Pump is a business of its own; set it up at its own branch.")
			}
		}
		var open int
		if err := tx.QueryRow(q.ctx, `SELECT count(*) FROM mpump_days WHERE branch_id = $1 AND shifts_planned > $2`, branch, in.MaxShifts).Scan(&open); err != nil {
			return err
		}
		if open > 0 {
			return fieldErrors{"maxShifts": fmt.Sprintf("%d day(s) already run more shifts than that.", open)}
		}
		for _, id := range in.Products {
			var ok bool
			if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM items WHERE id = $1 AND company_id = $2 AND is_active)`, id, q.company).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return fieldErrors{"products": "Choose active products of this company."}
			}
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO mpump_branches (company_id, branch_id, ro_code, ro_name, max_shifts, customer_id, cash_account_id, bank_account_id, updated_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			ON CONFLICT (branch_id) DO UPDATE SET ro_code = $3, ro_name = $4, max_shifts = $5, customer_id = COALESCE($6, mpump_branches.customer_id), cash_account_id = COALESCE($7, mpump_branches.cash_account_id),
			       bank_account_id = COALESCE($8, mpump_branches.bank_account_id), updated_by = $9, updated_at = now()`,
			q.company, branch, nilIfBlank(in.ROCode), nilIfBlank(in.ROName), in.MaxShifts, customer, cash, bank, q.p.UserID); err != nil {
			return err
		}
		// A product a unit still carries stays.
		var used []string
		rows, err := tx.Query(q.ctx, `SELECT DISTINCT i.name FROM mpump_units u JOIN items i ON i.id = u.item_id WHERE u.branch_id = $1 AND u.is_active AND NOT (u.item_id::text = ANY ($2))`, branch, in.Products)
		if err != nil {
			return err
		}
		if used, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return err
		}
		if len(used) > 0 {
			return fieldErrors{"products": strings.Join(used, ", ") + " is carried by an active unit; keep it."}
		}
		if _, err := tx.Exec(q.ctx, `DELETE FROM mpump_products WHERE branch_id = $1 AND NOT (item_id::text = ANY ($2))`, branch, in.Products); err != nil {
			return err
		}
		for _, id := range in.Products {
			if _, err := tx.Exec(q.ctx, `INSERT INTO mpump_products (company_id, branch_id, item_id) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, q.company, branch, id); err != nil {
				return err
			}
		}
		q.audit(tx, "branch_set", "mpump_branch", branch.String(), map[string]any{"roCode": in.ROCode, "roName": in.ROName, "maxShifts": in.MaxShifts, "products": in.Products})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type unitIn struct {
	BranchID     string  `json:"branchId"`
	Code         string  `json:"code"`
	Name         string  `json:"name"`
	Kind         string  `json:"kind"`
	Vehicle      string  `json:"vehicle"`
	ItemID       string  `json:"itemId"`
	Capacity     tax.Dec `json:"capacity"`
	Compartments int     `json:"compartments"`
	MeterCode    string  `json:"meterCode"`
	Active       *bool   `json:"active"`
}

// checkUnit validates a unit against its kind: a tanker carries its vehicle; stock-holding units a
// product of the branch and a capacity; a metered point a meter and a product; a logical unit neither.
func checkUnit(q *req, tx pgx.Tx, in unitIn, branch uuid.UUID) (fieldErrors, *uuid.UUID, *string, error) {
	f := fieldErrors{}
	in.Code = strings.ToUpper(strings.TrimSpace(in.Code))
	if !unitCode(in.Code) {
		f["code"] = "Use 1 to 20 capital letters, digits, - or _, starting with a letter or digit."
	}
	if n := len(strings.TrimSpace(in.Name)); n < 1 || n > 80 {
		f["name"] = "Give a name of up to 80 characters."
	}
	if _, ok := unitKinds[in.Kind]; !ok {
		f["kind"] = "Choose tanker, storage tank, metered point or logical unit."
	}
	stock := in.Kind == "tanker" || in.Kind == "storage"
	if in.Kind == "tanker" {
		if n := len(strings.TrimSpace(in.Vehicle)); n < 1 || n > 15 {
			f["vehicle"] = "Give the tanker's vehicle number, up to 15 characters."
		}
	} else if strings.TrimSpace(in.Vehicle) != "" {
		f["vehicle"] = "Only a tanker carries a vehicle number."
	}
	var item *uuid.UUID
	if in.Kind != "logical" {
		id, err := uuid.Parse(in.ItemID)
		if err != nil {
			f["itemId"] = "Choose the product it holds or meters."
		} else {
			var ok bool
			if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM mpump_products WHERE branch_id = $1 AND item_id = $2)`, branch, id).Scan(&ok); err != nil {
				return f, nil, nil, err
			}
			if !ok {
				f["itemId"] = "Choose one of this Moving Pump's products (set them on the branch first)."
			}
			item = &id
		}
	} else if strings.TrimSpace(in.ItemID) != "" {
		f["itemId"] = "A logical unit carries no product."
	}
	var capacity *string
	if stock {
		c := fixed(in.Capacity, tax.ScaleQty, false, f, "capacity", "Give the capacity in litres, up to 3 decimals.")
		if c <= 0 && f["capacity"] == "" {
			f["capacity"] = "Give the capacity in litres."
		}
		s := tax.FormatFixed(c, tax.ScaleQty)
		capacity = &s
		if in.Compartments < 0 || in.Compartments > 9 {
			f["compartments"] = "Give 1 to 9 compartments, or leave it empty."
		}
	} else if strings.TrimSpace(string(in.Capacity)) != "" || in.Compartments != 0 {
		f["capacity"] = "Only a tanker or storage tank has a capacity."
	}
	switch in.Kind {
	case "logical":
		if strings.TrimSpace(in.MeterCode) != "" {
			f["meterCode"] = "A logical unit has no meter."
		}
	case "metered":
		if n := len(strings.TrimSpace(in.MeterCode)); n < 1 || n > 40 {
			f["meterCode"] = "Give the meter's identification."
		}
	default:
		if len(strings.TrimSpace(in.MeterCode)) > 40 {
			f["meterCode"] = "Up to 40 characters."
		}
	}
	return f, item, capacity, nil
}

func unitCode(s string) bool {
	if len(s) < 1 || len(s) > 20 {
		return false
	}
	for i, c := range s {
		ok := c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || (i > 0 && (c == '-' || c == '_'))
		if !ok {
			return false
		}
	}
	return true
}

func intOrNil(n int) *int {
	if n == 0 {
		return nil
	}
	return &n
}

// createUnit answers POST /mpump/units.
func (h *Handler) createUnit(w http.ResponseWriter, r *http.Request) {
	var in unitIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	branch, err := uuid.Parse(in.BranchID)
	if err != nil || !q.branchAllowed(ResSetup, authz.Create, branch) {
		reply(w, r, fieldErrors{"branchId": "Choose a branch where the Moving Pump is on."})
		return
	}
	var id uuid.UUID
	err = h.tx(q, ResSetup, authz.Create, func(tx pgx.Tx) error {
		var configured bool
		if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM mpump_branches WHERE branch_id = $1)`, branch).Scan(&configured); err != nil {
			return err
		}
		if !configured {
			return problem(http.StatusConflict, "branch_not_set", "Save this branch's Moving Pump settings and products first.")
		}
		f, item, capacity, err := checkUnit(q, tx, in, branch)
		if err != nil {
			return err
		}
		if len(f) > 0 {
			return f
		}
		if _, err := tx.Exec(q.ctx, `SAVEPOINT mp_unit`); err != nil {
			return err
		}
		err = tx.QueryRow(q.ctx, `INSERT INTO mpump_units (company_id, branch_id, code, name, kind, vehicle, item_id, capacity, compartments, meter_code, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8::numeric, $9, $10, $11) RETURNING id`,
			q.company, branch, strings.ToUpper(strings.TrimSpace(in.Code)), strings.TrimSpace(in.Name), in.Kind, nilIfBlank(strings.ToUpper(in.Vehicle)), item, capacity,
			intOrNil(in.Compartments), nilIfBlank(in.MeterCode), q.p.UserID).Scan(&id)
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			if _, err := tx.Exec(q.ctx, `ROLLBACK TO SAVEPOINT mp_unit`); err != nil {
				return err
			}
			return fieldErrors{"code": "This code is already used at this branch."}
		}
		if err != nil {
			return err
		}
		q.audit(tx, "unit_created", "mpump_unit", id.String(), map[string]any{"code": in.Code, "kind": in.Kind, "vehicle": in.Vehicle, "capacity": capacity})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]string{"id": id.String()})
}

// updateUnit answers PUT /mpump/units/{unitID}: name, vehicle, capacity, meter and active. The kind,
// code and product of a unit that has stock moves stay, so its history keeps its meaning.
func (h *Handler) updateUnit(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "unitID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in unitIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	err = h.tx(q, ResSetup, authz.Edit, func(tx pgx.Tx) error {
		var branch uuid.UUID
		var code, kind string
		var item *string
		var moved bool
		var stock string
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, code, kind, item_id::text, EXISTS (SELECT 1 FROM mpump_unit_moves m WHERE m.unit_id = u.id),
			COALESCE((SELECT sum(qty) FROM mpump_unit_moves m WHERE m.unit_id = u.id), 0)::text FROM mpump_units u WHERE id = $1 FOR UPDATE`, id).
			Scan(&branch, &code, &kind, &item, &moved, &stock); err != nil {
			return err
		}
		if !q.branchAllowed(ResSetup, authz.Edit, branch) {
			return pgx.ErrNoRows
		}
		in.Code = code
		if moved && (in.Kind != kind || (item != nil && in.ItemID != *item)) {
			return fieldErrors{"kind": "This unit has stock moves; its kind and product stay as they are."}
		}
		f, newItem, capacity, err := checkUnit(q, tx, in, branch)
		if err != nil {
			return err
		}
		active := in.Active == nil || *in.Active
		if !active {
			if n, _ := tax.ParseFixed(stock, tax.ScaleQty); n != 0 {
				f["active"] = "This unit still holds " + stock + " L; move it out before switching it off."
			}
		}
		if len(f) > 0 {
			return f
		}
		if _, err := tx.Exec(q.ctx, `UPDATE mpump_units SET name = $2, kind = $3, vehicle = $4, item_id = $5, capacity = $6::numeric, compartments = $7, meter_code = $8,
			is_active = $9, updated_by = $10, updated_at = now() WHERE id = $1`, id, strings.TrimSpace(in.Name), in.Kind, nilIfBlank(strings.ToUpper(in.Vehicle)), newItem, capacity,
			intOrNil(in.Compartments), nilIfBlank(in.MeterCode), active, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "unit_updated", "mpump_unit", id.String(), map[string]any{"name": in.Name, "vehicle": in.Vehicle, "capacity": capacity, "active": active})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// saveChart answers PUT /mpump/units/{unitID}/chart: the unit's own calibration, dip in mm to litres,
// both rising, the last point at most the capacity.
func (h *Handler) saveChart(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "unitID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		Points []struct {
			DipMM  tax.Dec `json:"dipMm"`
			Litres tax.Dec `json:"litres"`
		} `json:"points"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	err = h.tx(q, ResSetup, authz.Edit, func(tx pgx.Tx) error {
		var branch uuid.UUID
		var kind string
		var capacity *string
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, kind, capacity::text FROM mpump_units WHERE id = $1`, id).Scan(&branch, &kind, &capacity); err != nil {
			return err
		}
		if !q.branchAllowed(ResSetup, authz.Edit, branch) {
			return pgx.ErrNoRows
		}
		if kind != "tanker" && kind != "storage" {
			return problem(http.StatusConflict, "no_stock_unit", "Only a tanker or storage tank has a calibration chart.")
		}
		f := fieldErrors{}
		if len(in.Points) < 2 {
			f["points"] = "Give at least two points of the chart."
		}
		cap, _ := tax.ParseFixed(*capacity, tax.ScaleQty)
		var lastMM, lastL int64 = -1, -1
		for i, p := range in.Points {
			mm := fixed(p.DipMM, 1, false, f, fmt.Sprintf("points.%d.dipMm", i), "Give the dip in mm, up to 1 decimal.")
			l := fixed(p.Litres, tax.ScaleQty, false, f, fmt.Sprintf("points.%d.litres", i), "Give the litres, up to 3 decimals.")
			if mm <= lastMM || l < lastL {
				f[fmt.Sprintf("points.%d.dipMm", i)] = "Each point's dip and litres rise from the one before."
			}
			if l > cap {
				f[fmt.Sprintf("points.%d.litres", i)] = "Above the unit's capacity of " + *capacity + " L."
			}
			lastMM, lastL = mm, l
		}
		if len(f) > 0 {
			return f
		}
		if _, err := tx.Exec(q.ctx, `DELETE FROM mpump_unit_charts WHERE unit_id = $1`, id); err != nil {
			return err
		}
		for _, p := range in.Points {
			if _, err := tx.Exec(q.ctx, `INSERT INTO mpump_unit_charts (company_id, unit_id, dip_mm, litres) VALUES ($1, $2, $3::numeric, $4::numeric)`,
				q.company, id, strings.TrimSpace(string(p.DipMM)), strings.TrimSpace(string(p.Litres))); err != nil {
				return err
			}
		}
		q.audit(tx, "chart_set", "mpump_unit", id.String(), map[string]any{"points": len(in.Points)})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// litresAt reads the unit's stock at a dip by its own chart, straight-line between the points around
// it. ok is false when the unit has no chart; a dip beyond the chart is an error for the field.
func litresAt(q *req, tx pgx.Tx, unit uuid.UUID, mmScaled1 int64) (int64, bool, error) {
	rows, err := tx.Query(q.ctx, `SELECT (dip_mm * 10)::bigint, (litres * 1000)::bigint FROM mpump_unit_charts WHERE unit_id = $1 ORDER BY dip_mm`, unit)
	if err != nil {
		return 0, false, err
	}
	type pt struct{ mm, l int64 }
	pts, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (pt, error) {
		var x pt
		return x, r.Scan(&x.mm, &x.l)
	})
	if err != nil || len(pts) == 0 {
		return 0, false, err
	}
	if mmScaled1 < pts[0].mm || mmScaled1 > pts[len(pts)-1].mm {
		return 0, true, errOffChart
	}
	for i := 1; i < len(pts); i++ {
		a, b := pts[i-1], pts[i]
		if mmScaled1 <= b.mm {
			// round half up to the millilitre
			num := (mmScaled1 - a.mm) * (b.l - a.l)
			den := b.mm - a.mm
			return a.l + (2*num+den)/(2*den), true, nil
		}
	}
	return pts[len(pts)-1].l, true, nil
}

var errOffChart = errors.New("off chart")

// saveStaffRoles answers PUT /mpump/staff-roles: the people of a branch by role (replaces the list).
func (h *Handler) saveStaffRoles(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BranchID string `json:"branchId"`
		Lines    []struct {
			EmployeeID string `json:"employeeId"`
			Role       string `json:"role"`
		} `json:"lines"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	branch, err := uuid.Parse(in.BranchID)
	if err != nil || !q.branchAllowed(ResSetup, authz.Edit, branch) {
		reply(w, r, fieldErrors{"branchId": "Choose a branch where the Moving Pump is on."})
		return
	}
	err = h.tx(q, ResSetup, authz.Edit, func(tx pgx.Tx) error {
		f := fieldErrors{}
		seen := map[string]bool{}
		for i, l := range in.Lines {
			if _, ok := staffRoles[l.Role]; !ok {
				f[fmt.Sprintf("lines.%d.role", i)] = "Choose day manager, supervisor, DSM or driver."
				continue
			}
			var ok bool
			if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM employees WHERE id::text = $1 AND company_id = $2 AND (leaving_date IS NULL OR leaving_date >= CURRENT_DATE))`,
				l.EmployeeID, q.company).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				f[fmt.Sprintf("lines.%d.employeeId", i)] = "Choose an employee of this company."
			}
			k := l.EmployeeID + "/" + l.Role
			if seen[k] {
				f[fmt.Sprintf("lines.%d.employeeId", i)] = "Listed twice for this role."
			}
			seen[k] = true
		}
		if len(f) > 0 {
			return f
		}
		if _, err := tx.Exec(q.ctx, `DELETE FROM mpump_staff_roles WHERE branch_id = $1`, branch); err != nil {
			return err
		}
		for _, l := range in.Lines {
			if _, err := tx.Exec(q.ctx, `INSERT INTO mpump_staff_roles (company_id, branch_id, employee_id, role) VALUES ($1, $2, $3, $4)`, q.company, branch, l.EmployeeID, l.Role); err != nil {
				return err
			}
		}
		q.audit(tx, "staff_roles_set", "mpump_branch", branch.String(), map[string]any{"lines": len(in.Lines)})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// createRate answers POST /mpump/rates: a product's rate from a moment on, never back into a closed day.
func (h *Handler) createRate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BranchID string    `json:"branchId"`
		ItemID   string    `json:"itemId"`
		Rate     tax.Dec   `json:"rate"`
		From     time.Time `json:"from"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	f := fieldErrors{}
	branch, err1 := uuid.Parse(in.BranchID)
	item, err2 := uuid.Parse(in.ItemID)
	if err1 != nil || !q.branchAllowed(ResSetup, authz.Create, branch) {
		f["branchId"] = "Choose a branch where the Moving Pump is on."
	}
	if err2 != nil {
		f["itemId"] = "Choose a product."
	}
	rate := fixed(in.Rate, tax.ScaleMoney, false, f, "rate", "Give the rate per litre with up to 2 decimals.")
	if rate <= 0 && f["rate"] == "" {
		f["rate"] = "Give the rate per litre."
	}
	if in.From.IsZero() {
		f["from"] = "Give the moment the rate takes effect."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	err := h.tx(q, ResSetup, authz.Create, func(tx pgx.Tx) error {
		var ok bool
		if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM mpump_products WHERE branch_id = $1 AND item_id = $2)`, branch, item).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return fieldErrors{"itemId": "Choose one of this Moving Pump's products."}
		}
		var last *time.Time
		if err := tx.QueryRow(q.ctx, `SELECT max(closed_at) FROM mpump_days WHERE branch_id = $1 AND status = 'closed'`, branch).Scan(&last); err != nil {
			return err
		}
		if last != nil && !in.From.After(*last) {
			return fieldErrors{"from": "A rate takes effect after the last closed day of this branch, closed " + last.In(ist).Format("02/01/2006 15:04") + "."}
		}
		if _, err := tx.Exec(q.ctx, `SAVEPOINT mp_rate`); err != nil {
			return err
		}
		_, err := tx.Exec(q.ctx, `INSERT INTO mpump_rates (company_id, branch_id, item_id, rate, effective_from, created_by) VALUES ($1, $2, $3, $4::numeric / 100, $5, $6)`,
			q.company, branch, item, rate, in.From, q.p.UserID)
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			if _, err := tx.Exec(q.ctx, `ROLLBACK TO SAVEPOINT mp_rate`); err != nil {
				return err
			}
			return fieldErrors{"from": "This product already has a rate from that moment."}
		}
		if err != nil {
			return err
		}
		q.audit(tx, "rate_set", "mpump_rate", item.String(), map[string]any{"branch": branch, "rate": tax.Money(rate), "from": in.From})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

// people answers GET /mpump/people?branch=&role=: the people of a branch who hold a role (a day
// manager, supervisor, DSM or driver), every employee working on the day (role=employee), or the
// company's active customers (role=customer), for the dependent Particular lists.
func (h *Handler) people(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	role := r.URL.Query().Get("role")
	if _, ok := staffRoles[role]; err != nil || (!ok && role != "employee" && role != "customer") {
		reply(w, r, fieldErrors{"role": "Choose a role."})
		return
	}
	day := tax.Today()
	if d, err := time.Parse(tax.DateLayout, r.URL.Query().Get("day")); err == nil {
		day = d
	}
	type opt struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	out := []opt{}
	err = h.txAny(q, func(tx pgx.Tx) error {
		var rows pgx.Rows
		var err error
		if role == "customer" {
			rows, err = tx.Query(q.ctx, `SELECT id::text, code || ' ' || name FROM customers WHERE company_id = $1 AND is_active ORDER BY name LIMIT 1000`, q.company)
		} else if role == "employee" {
			rows, err = tx.Query(q.ctx, `SELECT id::text, code || ' ' || name FROM employees WHERE company_id = $1 AND joining_date <= $2 AND (leaving_date IS NULL OR leaving_date >= $2)
				ORDER BY name LIMIT 1000`, q.company, day)
		} else {
			rows, err = tx.Query(q.ctx, `SELECT e.id::text, e.code || ' ' || e.name FROM mpump_staff_roles s JOIN employees e ON e.id = s.employee_id
				WHERE s.branch_id = $1 AND s.role = $2 AND e.joining_date <= $3 AND (e.leaving_date IS NULL OR e.leaving_date >= $3) ORDER BY e.name`, branch, role, day)
		}
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (opt, error) {
			var x opt
			return x, r.Scan(&x.ID, &x.Name)
		})
		if out == nil {
			out = []opt{}
		}
		return err
	}, branch)
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"options": out})
}

// txAny runs fn under the first of the module's rights the person may view the branch by.
func (h *Handler) txAny(q *req, fn func(pgx.Tx) error, branch uuid.UUID) error {
	for _, res := range []string{ResSetup, ResDay, ResShift, ResStock} {
		if q.branchAllowed(res, authz.View, branch) {
			return h.tx(q, res, authz.View, fn)
		}
	}
	return errNoAccess
}
