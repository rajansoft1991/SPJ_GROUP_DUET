package mpump

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }

// The four tanker vouchers of a shift (stage 2): Pump Test, Transfer Qty, Net Sale Qty and
// Shortage/Excess, each opened from its tanker's row.
//   - A measured line (test, transfer, delivery) lies inside the unit's meter interval on the shift,
//     after its closing is recorded, and never overlaps another measured line of the unit.
//   - A pump test goes back into the same unit ("returned"): it is excluded from sales and makes no
//     invoice. Fuel used up by a flush leaves the unit's stock at close and is booked at cost to Pump
//     Expenses (Rajan's yes, 31 Dec 2026).
//   - A transfer moves litres from one unit to another at once (both sides, same product, within the
//     source's stock and the receiving unit's capacity); it is never a sale and makes no revenue.
//   - A delivery keeps the physical litres and their actual rate and amount apart from the billed
//     quantity, rate and amount; Difference Amount = Actual Amount − Billed Amount. Stock goes out by
//     the actual litres when the shift closes.
//   - Shortage and excess are physical litres of the unit with their reason; they move its stock when
//     the shift closes, and are never charged to a person by themselves.

var lineKinds = map[string]string{"test": "Pump Test", "transfer": "Transfer Qty", "delivery": "Net Sale Qty", "shortage": "Shortage", "excess": "Excess"}

var deliveryCategories = map[string]string{"customer": "Credit Customer Party Name", "day_manager": "Day Manager Name", "supervisor": "Supervisor Name",
	"dsm": "DSM Name", "driver": "Driver Name", "employee": "Employee Name"}

type lineIn struct {
	Kind           string  `json:"kind"`
	UnitID         string  `json:"unitId"`
	Opening        tax.Dec `json:"opening"`
	Closing        tax.Dec `json:"closing"`
	Qty            tax.Dec `json:"qty"`
	QtyReason      string  `json:"qtyReason"`
	Disposal       string  `json:"disposal"`
	ToUnitID       string  `json:"toUnitId"`
	Category       string  `json:"category"`
	PartyID        string  `json:"partyId"`
	VehicleNo      string  `json:"vehicleNo"`
	ItemID         string  `json:"itemId"`
	RateType       string  `json:"rateType"`
	Rate           tax.Dec `json:"rate"`
	BilledRateType string  `json:"billedRateType"`
	BilledRate     tax.Dec `json:"billedRate"`
	BilledQty      tax.Dec `json:"billedQty"`
	BilledAmount   tax.Dec `json:"billedAmount"`
	Challan        string  `json:"challan"`
	Remarks        string  `json:"remarks"`
}

// addLine answers POST /mpump/shifts/{shiftID}/lines: one line of a tanker voucher.
func (h *Handler) addLine(w http.ResponseWriter, r *http.Request) {
	shift, err := uuid.Parse(chi.URLParam(r, "shiftID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in lineIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	key, err := optionalKey(r)
	if err != nil {
		reply(w, r, err)
		return
	}
	q := begin(r)
	var id uuid.UUID
	status := http.StatusCreated
	err = h.tx(q, ResShift, authz.Create, func(tx pgx.Tx) error {
		branch, day, shiftStatus, _, err := shiftOf(q, tx, shift, authz.Create, true)
		if err != nil {
			return err
		}
		// MP-07: a retry of the same submission answers the first one and saves nothing twice.
		if first, again, err := replayOf(q, tx, key); err != nil {
			return err
		} else if again {
			id, status = first, http.StatusOK
			return nil
		}
		if !shiftEditable(shiftStatus) {
			return problem(http.StatusConflict, "shift_closed", "This shift is closed.")
		}
		if _, ok := lineKinds[in.Kind]; !ok {
			return fieldErrors{"kind": "Choose Pump Test, Transfer Qty, Net Sale Qty, Shortage or Excess."}
		}
		if err := lockUnits(q, tx, branch); err != nil {
			return err
		}
		f := fieldErrors{}
		unit, err := uuid.Parse(in.UnitID)
		if err != nil {
			return fieldErrors{"unitId": "Choose the tanker."}
		}
		var code, kind string
		var item uuid.UUID
		var capacity *string
		var mOpen int64
		var mClose *int64
		if err := tx.QueryRow(q.ctx, `SELECT u.code, u.kind, m.item_id, u.capacity::text, (m.opening * 1000)::bigint, (m.closing * 1000)::bigint
			FROM mpump_shift_meters m JOIN mpump_units u ON u.id = m.unit_id WHERE m.shift_id = $1 AND m.unit_id = $2`, shift, unit).
			Scan(&code, &kind, &item, &capacity, &mOpen, &mClose); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return fieldErrors{"unitId": "This unit is not on the shift's Tanker Detail."}
			}
			return err
		}
		measured := in.Kind == "test" || in.Kind == "transfer" || in.Kind == "delivery"
		stockUnit := kind == "tanker" || kind == "storage"
		if (in.Kind != "test") && !stockUnit {
			return fieldErrors{"unitId": code + " holds no stock: only a pump test is recorded on it."}
		}
		if n := len([]rune(in.Remarks)); n > 250 {
			f["remarks"] = "Up to 250 characters."
		}
		var opening, closing *string
		var qty int64
		if measured {
			if mClose == nil {
				return problem(http.StatusConflict, "closing_missing", "Save "+code+"'s closing meter on Tanker Detail first.")
			}
			o := fixed(in.Opening, tax.ScaleQty, false, f, "opening", "Give the opening meter, up to 3 decimals.")
			c := fixed(in.Closing, tax.ScaleQty, false, f, "closing", "Give the closing meter, up to 3 decimals.")
			if len(f) == 0 {
				switch {
				case c <= o:
					f["closing"] = "The closing meter is above the opening."
				case o < mOpen || c > *mClose:
					f["opening"] = fmt.Sprintf("Stay within %s's meter on the shift, %s to %s.", code, litres(mOpen), litres(*mClose))
				}
			}
			if len(f) == 0 {
				var clash *string
				if err := tx.QueryRow(q.ctx, `SELECT opening::text || ' to ' || closing::text FROM mpump_lines WHERE shift_id = $1 AND unit_id = $2 AND status = 'active'
					AND opening IS NOT NULL AND opening < $4::numeric / 1000 AND closing > $3::numeric / 1000 LIMIT 1`, shift, unit, o, c).Scan(&clash); err != nil && !errors.Is(err, pgx.ErrNoRows) {
					return err
				}
				if clash != nil {
					f["opening"] = "This meter interval overlaps a line already recorded on " + code + " (" + *clash + ")."
				}
			}
			os, cs := litres(o), litres(c)
			opening, closing = &os, &cs
			qty = c - o
			if in.Kind != "delivery" && strings.TrimSpace(string(in.Qty)) != "" {
				typed := fixed(in.Qty, tax.ScaleQty, false, f, "qty", "Give the quantity, up to 3 decimals.")
				if typed <= 0 && f["qty"] == "" {
					f["qty"] = "Give the quantity, above zero."
				}
				if typed != qty && typed > 0 {
					if n := len(strings.TrimSpace(in.QtyReason)); n < 3 || n > 250 {
						f["qtyReason"] = fmt.Sprintf("The meter reads %s L; give the reason for %s L (3 to 250 characters).", litres(qty), litres(typed))
					}
					qty = typed
				}
			}
		} else {
			qty = fixed(in.Qty, tax.ScaleQty, false, f, "qty", "Give the litres, up to 3 decimals.")
			if qty <= 0 && f["qty"] == "" {
				f["qty"] = "Give the litres, above zero."
			}
			if n := len(strings.TrimSpace(in.Remarks)); n < 3 {
				f["remarks"] = "Give the reason for the " + in.Kind + " (3 to 250 characters)."
			}
		}
		if len(f) > 0 {
			return f
		}
		avail, err := available(q, tx, unit)
		if err != nil && stockUnit {
			return err
		}
		capN := int64(0)
		if capacity != nil {
			capN, _ = tax.ParseFixed(*capacity, tax.ScaleQty)
		}
		id = uuid.New()
		args := map[string]any{}
		switch in.Kind {
		case "test":
			d := in.Disposal
			if d == "" {
				d = "returned"
			}
			if d != "returned" && d != "flush" {
				return fieldErrors{"disposal": "Choose returned to the same unit, or used up in a flush."}
			}
			if d == "flush" && qty > avail {
				return fieldErrors{"qty": code + " has " + litres(avail) + " L available; a flush of " + litres(qty) + " L is more than it holds."}
			}
			if in.ToUnitID != "" && in.ToUnitID != in.UnitID {
				return fieldErrors{"toUnitId": "A pump test goes back into " + code + " itself; a move to another unit is a transfer."}
			}
			args["disposal"] = d
		case "transfer":
			to, err := uuid.Parse(in.ToUnitID)
			if err != nil || to == unit {
				return fieldErrors{"toUnitId": "Choose the receiving tanker or storage tank (another unit)."}
			}
			var toCode, toKind string
			var toItem *uuid.UUID
			var toCap *string
			var toActive bool
			if err := tx.QueryRow(q.ctx, `SELECT code, kind, item_id, capacity::text, is_active AND branch_id = $2 FROM mpump_units WHERE id = $1`, to, branch).Scan(&toCode, &toKind, &toItem, &toCap, &toActive); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return fieldErrors{"toUnitId": "Choose a unit of this Moving Pump."}
				}
				return err
			}
			if !toActive || (toKind != "tanker" && toKind != "storage") {
				return fieldErrors{"toUnitId": toCode + " is not an active tanker or storage tank, so it cannot receive stock."}
			}
			if toItem == nil || *toItem != item {
				return fieldErrors{"toUnitId": toCode + " holds another product."}
			}
			if qty > avail {
				return fieldErrors{"qty": code + " has " + litres(avail) + " L available; it cannot transfer " + litres(qty) + " L."}
			}
			toBal, err := unitBalance(q, tx, to)
			if err != nil {
				return err
			}
			tc, _ := tax.ParseFixed(*toCap, tax.ScaleQty)
			if toBal+qty > tc {
				return fieldErrors{"qty": toCode + " holds " + litres(toBal) + " L of its " + *toCap + " L; " + litres(qty) + " L more does not fit."}
			}
			args["to"] = to
		case "delivery":
			cat := in.Category
			if _, ok := deliveryCategories[cat]; !ok {
				f["category"] = "Choose the category type."
			}
			var customer, employee *uuid.UUID
			if pid, err := uuid.Parse(in.PartyID); err != nil {
				f["partyId"] = "Choose the particular."
			} else if cat == "customer" {
				var ok bool
				if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM customers WHERE id = $1 AND company_id = $2 AND is_active)`, pid, q.company).Scan(&ok); err != nil {
					return err
				}
				if !ok {
					f["partyId"] = "Choose an active customer of this company."
				}
				customer = &pid
			} else if cat != "" {
				var ok bool
				sql := `SELECT EXISTS (SELECT 1 FROM employees WHERE id = $1 AND company_id = $2 AND (leaving_date IS NULL OR leaving_date >= CURRENT_DATE))`
				a := []any{pid, q.company}
				if cat != "employee" {
					sql = `SELECT EXISTS (SELECT 1 FROM mpump_staff_roles WHERE employee_id = $1 AND company_id = $2 AND branch_id = $3 AND role = $4)`
					a = append(a, branch, cat)
				}
				if err := tx.QueryRow(q.ctx, sql, a...).Scan(&ok); err != nil {
					return err
				}
				if !ok {
					f["partyId"] = "Choose a " + strings.TrimSuffix(deliveryCategories[cat], " Name") + " of this branch."
				}
				employee = &pid
			}
			if n := len(strings.TrimSpace(in.VehicleNo)); n < 1 || n > 15 {
				f["vehicleNo"] = "Give the vehicle number, up to 15 characters."
			}
			if in.ItemID != "" && in.ItemID != item.String() {
				f["itemId"] = code + " carries another product."
			}
			if n := len([]rune(in.Challan)); n > 50 {
				f["challan"] = "Up to 50 characters."
			}
			var dayRate int64
			if err := tx.QueryRow(q.ctx, `SELECT (rate * 100)::bigint FROM mpump_day_rates WHERE day_id = $1 AND item_id = $2`, day, item).Scan(&dayRate); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return fieldErrors{"itemId": "The day has no rate for this product."}
				}
				return err
			}
			canManual := q.branchAllowed(ResShift, authz.Approve, branch)
			rate, msg := rateOf(orDay(in.RateType), dayRate, in.Rate, canManual)
			if msg != "" {
				f["rateType"] = msg
			}
			bRate, msg := rateOf(orDay(in.BilledRateType), dayRate, in.BilledRate, canManual)
			if msg != "" {
				f["billedRateType"] = msg
			}
			if len(f) > 0 {
				return f
			}
			amount := amountOf(qty, rate)
			bq, ba, msg := billed(orQty(in.BilledQty, in.BilledAmount, qty), in.BilledAmount, bRate)
			if msg != "" {
				return fieldErrors{"billedQty": msg}
			}
			if qty > avail {
				return fieldErrors{"closing": code + " has " + litres(avail) + " L available; it cannot deliver " + litres(qty) + " L."}
			}
			args["category"], args["customer"], args["employee"] = cat, customer, employee
			args["rateType"], args["rate"], args["amount"] = orDay(in.RateType), rate, amount
			args["billedRateType"], args["billedRate"], args["billedQty"], args["billedAmount"] = orDay(in.BilledRateType), bRate, bq, ba
			args["difference"] = amount - ba
		case "shortage":
			if qty > avail {
				return fieldErrors{"qty": code + " has " + litres(avail) + " L available; a shortage of " + litres(qty) + " L is more than it holds."}
			}
		case "excess":
			bal, err := unitBalance(q, tx, unit)
			if err != nil {
				return err
			}
			if bal+qty > capN {
				return fieldErrors{"qty": "An excess of " + litres(qty) + " L takes " + code + " above its capacity of " + *capacity + " L."}
			}
		}
		money := func(k string) *string {
			v, ok := args[k].(int64)
			if !ok {
				return nil
			}
			s := tax.FormatFixed(v, tax.ScaleMoney)
			return &s
		}
		qtyText := func(k string) *string {
			v, ok := args[k].(int64)
			if !ok {
				return nil
			}
			s := litres(v)
			return &s
		}
		str := func(k string) *string {
			v, ok := args[k].(string)
			if !ok || v == "" {
				return nil
			}
			return &v
		}
		var to *uuid.UUID
		if v, ok := args["to"].(uuid.UUID); ok {
			to = &v
		}
		var customer, employee *uuid.UUID
		if v, ok := args["customer"].(*uuid.UUID); ok {
			customer = v
		}
		if v, ok := args["employee"].(*uuid.UUID); ok {
			employee = v
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO mpump_lines (id, company_id, branch_id, shift_id, unit_id, kind, item_id, opening, closing, qty, qty_reason, disposal, to_unit_id,
			category, customer_id, employee_id, vehicle_no, rate_type, rate, amount, billed_rate_type, billed_rate, billed_qty, billed_amount, difference, challan, remarks, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8::numeric, $9::numeric, $10::numeric / 1000, $11, $12, $13, $14, $15, $16, $17, $18, $19::numeric, $20::numeric, $21, $22::numeric,
			        $23::numeric, $24::numeric, $25::numeric, $26, $27, $28)`,
			id, q.company, branch, shift, unit, in.Kind, item, opening, closing, qty, nilIfBlank(in.QtyReason), str("disposal"), to,
			str("category"), customer, employee, nilIfBlank(strings.ToUpper(in.VehicleNo)), str("rateType"), money("rate"), money("amount"), str("billedRateType"), money("billedRate"),
			qtyText("billedQty"), money("billedAmount"), money("difference"), nilIfBlank(in.Challan), nilIfBlank(in.Remarks), q.p.UserID); err != nil {
			return err
		}
		if in.Kind == "transfer" {
			if err := transferMoves(q, tx, branch, day, id, unit, *to, item, qty, in.Remarks); err != nil {
				return err
			}
		}
		// MP-08: a line changes the shift's reconciliation, so it moves the shift's version, once, in
		// the same transaction; a close reviewed before it is refused as stale.
		if err := bumpShift(q, tx, shift); err != nil {
			return err
		}
		q.audit(tx, "line_added", "mpump_line", id.String(), map[string]any{"shift": shift, "kind": in.Kind, "unit": code, "qty": litres(qty), "to": to,
			"amount": money("amount"), "billedAmount": money("billedAmount"), "difference": money("difference")})
		return keepAnswer(q, tx, key, id)
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, status, map[string]string{"id": id.String()})
}

// bumpShift moves a shift's version on by one after a change to what it reconciles. The caller
// holds the shift row lock (shiftOf with lock), so the change and the new version are one revision.
func bumpShift(q *req, tx pgx.Tx, shift uuid.UUID) error {
	_, err := tx.Exec(q.ctx, `UPDATE mpump_shifts SET version = version + 1, updated_by = $2, updated_at = now() WHERE id = $1`, shift, q.p.UserID)
	return err
}

func orDay(s string) string {
	if strings.TrimSpace(s) == "" {
		return "day"
	}
	return s
}

// orQty bills the actual litres when neither the billed quantity nor the billed amount is given.
func orQty(q, a tax.Dec, actual int64) tax.Dec {
	if strings.TrimSpace(string(q)) == "" && strings.TrimSpace(string(a)) == "" {
		return tax.Dec(litres(actual))
	}
	return q
}

// transferMoves writes both sides of a transfer (sign 1) or of its reversal (sign -1) at once.
func transferMoves(q *req, tx pgx.Tx, branch, day, line, from, to, item uuid.UUID, qty int64, remarks string) error {
	for _, m := range []struct {
		unit uuid.UUID
		kind string
		qty  int64
	}{{from, "transfer_out", -qty}, {to, "transfer_in", qty}} {
		if _, err := tx.Exec(q.ctx, `INSERT INTO mpump_unit_moves (company_id, branch_id, unit_id, item_id, qty, kind, source, source_id, day_id, remarks, created_by)
			VALUES ($1, $2, $3, $4, $5::numeric / 1000, $6, 'mpump_line', $7, $8, $9, $10)`, q.company, branch, m.unit, item, m.qty, m.kind, line, day, nilIfBlank(remarks), q.p.UserID); err != nil {
			return err
		}
	}
	return nil
}

// cancelLine answers POST /mpump/lines/{lineID}/cancel: a line taken back with its reason while its shift
// is open. A transfer is taken back on both sides together, once the receiving unit still holds it.
func (h *Handler) cancelLine(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "lineID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if n := len(strings.TrimSpace(in.Reason)); n < 3 || n > 250 {
		reply(w, r, fieldErrors{"reason": "Give the reason, 3 to 250 characters."})
		return
	}
	q := begin(r)
	err = h.tx(q, ResShift, authz.Edit, func(tx pgx.Tx) error {
		var shift, unit, item uuid.UUID
		var to *uuid.UUID
		var kind, status string
		var qty int64
		if err := tx.QueryRow(q.ctx, `SELECT shift_id, unit_id, item_id, to_unit_id, kind, status, (qty * 1000)::bigint FROM mpump_lines WHERE id = $1 FOR UPDATE`, id).
			Scan(&shift, &unit, &item, &to, &kind, &status, &qty); err != nil {
			return err
		}
		branch, day, shiftStatus, _, err := shiftOf(q, tx, shift, authz.Edit, true)
		if err != nil {
			return err
		}
		if !shiftEditable(shiftStatus) {
			return problem(http.StatusConflict, "shift_closed", "This shift is closed.")
		}
		if status != "active" {
			return problem(http.StatusConflict, "already_cancelled", "This line is already cancelled.")
		}
		if err := lockUnits(q, tx, branch); err != nil {
			return err
		}
		if kind == "transfer" {
			avail, err := available(q, tx, *to)
			if err != nil {
				return err
			}
			if avail < qty {
				var code string
				_ = tx.QueryRow(q.ctx, `SELECT code FROM mpump_units WHERE id = $1`, *to).Scan(&code)
				return problem(http.StatusConflict, "transfer_spent", code+" has only "+litres(avail)+" L of this transfer left; correct its later lines first.")
			}
			if err := transferMoves(q, tx, branch, day, id, unit, *to, item, -qty, "Cancelled: "+in.Reason); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(q.ctx, `UPDATE mpump_lines SET status = 'cancelled', cancel_reason = $2, cancelled_by = $3, cancelled_at = now() WHERE id = $1`, id, strings.TrimSpace(in.Reason), q.p.UserID); err != nil {
			return err
		}
		if err := bumpShift(q, tx, shift); err != nil {
			return err
		}
		q.audit(tx, "line_cancelled", "mpump_line", id.String(), map[string]any{"shift": shift, "kind": kind, "qty": litres(qty), "reason": in.Reason})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type lineView struct {
	ID             string    `json:"id"`
	Kind           string    `json:"kind"`
	UnitID         string    `json:"unitId"`
	Unit           string    `json:"unit"`
	To             *string   `json:"to"`
	Opening        *string   `json:"opening"`
	Closing        *string   `json:"closing"`
	Qty            string    `json:"qty"`
	QtyReason      *string   `json:"qtyReason"`
	Disposal       *string   `json:"disposal"`
	Category       *string   `json:"category"`
	Particular     *string   `json:"particular"`
	VehicleNo      *string   `json:"vehicleNo"`
	Item           string    `json:"item"`
	RateType       *string   `json:"rateType"`
	Rate           *string   `json:"rate"`
	Amount         *string   `json:"amount"`
	BilledRateType *string   `json:"billedRateType"`
	BilledRate     *string   `json:"billedRate"`
	BilledQty      *string   `json:"billedQty"`
	BilledAmount   *string   `json:"billedAmount"`
	Difference     *string   `json:"differenceAmount"`
	Challan        *string   `json:"challan"`
	Remarks        *string   `json:"remarks"`
	Status         string    `json:"status"`
	CancelReason   *string   `json:"cancelReason"`
	By             *string   `json:"by"`
	At             time.Time `json:"at"`
}

func loadLines(q *req, tx pgx.Tx, shift uuid.UUID, unit *uuid.UUID) ([]lineView, error) {
	rows, err := tx.Query(q.ctx, `
		SELECT l.id::text, l.kind, l.unit_id::text, u.code, tu.code, l.opening::text, l.closing::text, l.qty::text, l.qty_reason, l.disposal, l.category,
		       COALESCE(c.code || ' ' || c.name, e.code || ' ' || e.name), l.vehicle_no, i.name, l.rate_type, l.rate::text, l.amount::text, l.billed_rate_type, l.billed_rate::text,
		       l.billed_qty::text, l.billed_amount::text, l.difference::text, l.challan, l.remarks, l.status, l.cancel_reason, us.full_name, l.created_at
		  FROM mpump_lines l JOIN mpump_units u ON u.id = l.unit_id JOIN items i ON i.id = l.item_id LEFT JOIN mpump_units tu ON tu.id = l.to_unit_id
		  LEFT JOIN customers c ON c.id = l.customer_id LEFT JOIN employees e ON e.id = l.employee_id LEFT JOIN users us ON us.id = l.created_by
		 WHERE l.shift_id = $1 AND ($2::uuid IS NULL OR l.unit_id = $2) ORDER BY u.code, l.kind, l.opening NULLS LAST, l.created_at`, shift, unit)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (lineView, error) {
		var x lineView
		return x, r.Scan(&x.ID, &x.Kind, &x.UnitID, &x.Unit, &x.To, &x.Opening, &x.Closing, &x.Qty, &x.QtyReason, &x.Disposal, &x.Category, &x.Particular, &x.VehicleNo, &x.Item,
			&x.RateType, &x.Rate, &x.Amount, &x.BilledRateType, &x.BilledRate, &x.BilledQty, &x.BilledAmount, &x.Difference, &x.Challan, &x.Remarks, &x.Status, &x.CancelReason, &x.By, &x.At)
	})
	if out == nil {
		out = []lineView{}
	}
	return out, err
}

// unitLines answers GET /mpump/shifts/{shiftID}/units/{unitID}: the tanker's transfer voucher, with its
// four tabs' lines (cancelled ones kept), its meter, what is allocated and what is still unreconciled.
func (h *Handler) unitLines(w http.ResponseWriter, r *http.Request) {
	shift, err1 := uuid.Parse(chi.URLParam(r, "shiftID"))
	unit, err2 := uuid.Parse(chi.URLParam(r, "unitID"))
	if err1 != nil || err2 != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	q := begin(r)
	out := map[string]any{}
	err := h.tx(q, ResShift, authz.View, func(tx pgx.Tx) error {
		if _, _, _, _, err := shiftOf(q, tx, shift, authz.View, false); err != nil {
			return err
		}
		grid, err := tankerGrid(q, tx, shift)
		if err != nil {
			return err
		}
		for _, t := range grid {
			if t.UnitID == unit.String() {
				out["tanker"] = t
			}
		}
		if out["tanker"] == nil {
			return pgx.ErrNoRows
		}
		lines, err := loadLines(q, tx, shift, &unit)
		if err != nil {
			return err
		}
		out["lines"] = lines
		v, err := loadShift(q, tx, shift)
		if err != nil {
			return err
		}
		// MP-21: the voucher carries the shift version and round it was read at, so a delivery correction
		// is made only where the voucher and the shift screen agree.
		out["shift"] = map[string]any{"ref": v.Ref, "eodNo": v.EODNo, "day": v.Day, "startAt": v.StartAt, "endAt": v.EndAt, "status": v.Status, "rates": v.Rates,
			"version": v.Version, "correctionRound": v.Round}
		avail, err := available(q, tx, unit)
		if err != nil {
			return err
		}
		out["available"] = litres(avail)
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	out["categories"], out["kinds"] = deliveryCategories, lineKinds
	httpx.JSON(w, http.StatusOK, out)
}

// breakdown answers GET /mpump/shifts/{shiftID}/breakdown: Total Transfer Breakdown, every unit's four
// groups of active lines with their totals, read only.
func (h *Handler) breakdown(w http.ResponseWriter, r *http.Request) {
	shift, err := uuid.Parse(chi.URLParam(r, "shiftID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	q := begin(r)
	type group struct {
		Lines []lineView `json:"lines"`
		Total string     `json:"total"`
	}
	type unitGroups struct {
		Tanker tankerRow        `json:"tanker"`
		Groups map[string]group `json:"groups"`
	}
	var out []unitGroups
	products := map[string]map[string]int64{}
	err = h.tx(q, ResShift, authz.View, func(tx pgx.Tx) error {
		if _, _, _, _, err := shiftOf(q, tx, shift, authz.View, false); err != nil {
			return err
		}
		grid, err := tankerGrid(q, tx, shift)
		if err != nil {
			return err
		}
		lines, err := loadLines(q, tx, shift, nil)
		if err != nil {
			return err
		}
		for _, t := range grid {
			g := unitGroups{Tanker: t, Groups: map[string]group{}}
			for _, k := range []string{"test", "transfer", "delivery", "shortage", "excess"} {
				var total int64
				ls := []lineView{}
				for _, l := range lines {
					if l.UnitID == t.UnitID && l.Kind == k && l.Status == "active" {
						ls = append(ls, l)
						n, _ := tax.ParseFixed(l.Qty, tax.ScaleQty)
						total += n
						if products[l.Item] == nil {
							products[l.Item] = map[string]int64{}
						}
						products[l.Item][k] += n
					}
				}
				g.Groups[k] = group{Lines: ls, Total: litres(total)}
			}
			out = append(out, g)
		}
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	if out == nil {
		out = []unitGroups{}
	}
	byProduct := map[string]map[string]string{}
	for p, m := range products {
		byProduct[p] = map[string]string{}
		for k, v := range m {
			byProduct[p][k] = litres(v)
		}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"units": out, "products": byProduct})
}
