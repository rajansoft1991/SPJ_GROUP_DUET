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

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// The shift's money vouchers (stage 3). None moves stock: fuel leaves only by a tanker's Net Sale Qty.
//   - Sales By MOP: how the shift's sale was received (a tender or an adjustment mode), and Cash Loading
//     (a customer topping up a fleet card at the pump); any other allocation mode is filled from its own
//     screen, never typed here.
//   - Fleet Sale Customer and Own Party: card sales by card number and name, with the vehicle, product,
//     rate type, quantity and amount. A customer card in the master must match its name; an own card
//     must be one of the business's own cards. A line may name the Net Sale delivery it settles; the
//     fleet lines of a delivery never exceed its billed amount, so a delivery is never sold twice.
//   - Apna Card Reconcile: an own-card line split over categories (customer, mode, people), never more
//     than the own-card line.
//   - DSM Shortage: money short from a person (never a tanker's physical shortage); no payroll deduction.
//   - Shift Expenses: an expense head's particular and amount.
//   - Credit Receipt: previous dues received from a customer or person by a mode that takes receipts.
//   - Payment Made: paid to a customer or person by a mode that makes payments.
//   - Net Loading: fleet card sales made on the oil company's behalf, kept apart from Cash Loading.

var entryKinds = map[string]string{"mop": "Sales By MOP", "fleet_customer": "Fleet Sale Customer", "fleet_own": "Fleet Sale Own Party", "apna": "Apna Card Reconcile",
	"dsm_shortage": "DSM Shortage", "expense": "Shift Expenses", "credit_receipt": "Credit Receipt", "payment": "Payment Made", "net_loading": "Net Loading"}

var entryCategories = map[string]string{"customer": "Credit Customer Party Name", "mode": "Transaction Mode", "day_manager": "Day Manager Name", "supervisor": "Supervisor Name",
	"dsm": "DSM Name", "driver": "Driver Name", "employee": "Employee Name"}

// categoriesFor lists the categories each voucher takes.
var categoriesFor = map[string][]string{
	"apna":           {"customer", "mode", "day_manager", "supervisor", "dsm", "driver", "employee"},
	"dsm_shortage":   {"day_manager", "supervisor", "dsm", "driver", "employee"},
	"credit_receipt": {"customer", "day_manager", "supervisor", "dsm", "driver", "employee"},
	"payment":        {"customer", "day_manager", "supervisor", "dsm", "driver", "employee"},
}

type entryIn struct {
	Kind           string  `json:"kind"`
	Amount         tax.Dec `json:"amount"`
	MopID          string  `json:"mopId"`
	CardNo         string  `json:"cardNo"`
	CardName       string  `json:"cardName"`
	VehicleNo      string  `json:"vehicleNo"`
	ItemID         string  `json:"itemId"`
	RateType       string  `json:"rateType"`
	Rate           tax.Dec `json:"rate"`
	Qty            tax.Dec `json:"qty"`
	Category       string  `json:"category"`
	PartyID        string  `json:"partyId"`
	ExpenseItemID  string  `json:"expenseItemId"`
	SourceEntryID  string  `json:"sourceEntryId"`
	DeliveryLineID string  `json:"deliveryLineId"`
	Challan        string  `json:"challan"`
	Remarks        string  `json:"remarks"`
}

func contains2(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// addEntry answers POST /mpump/shifts/{shiftID}/entries.
func (h *Handler) addEntry(w http.ResponseWriter, r *http.Request) {
	shift, err := uuid.Parse(chi.URLParam(r, "shiftID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in entryIn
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
		if _, ok := entryKinds[in.Kind]; !ok {
			return fieldErrors{"kind": "Choose the voucher."}
		}
		f := fieldErrors{}
		if n := len([]rune(in.Remarks)); n > 250 {
			f["remarks"] = "Up to 250 characters."
		}
		if n := len([]rune(in.Challan)); n > 50 {
			f["challan"] = "Up to 50 characters."
		}
		var mop, card, item, customer, employee, partyMop, expense, source, delivery *uuid.UUID
		var cardNo, cardName, vehicle, rateType *string
		var rate, qty *string
		fuel := in.Kind == "fleet_customer" || in.Kind == "fleet_own" || in.Kind == "apna"
		var amount int64
		if !fuel || strings.TrimSpace(string(in.Amount)) != "" {
			amount = fixed(in.Amount, tax.ScaleMoney, false, f, "amount", "Give the amount in rupees and paise.")
		}
		// The transaction mode, where the voucher takes one.
		needMop := in.Kind == "mop" || in.Kind == "credit_receipt" || in.Kind == "payment" || in.Kind == "net_loading"
		if needMop {
			id, err := uuid.Parse(in.MopID)
			if err != nil {
				f["mopId"] = "Choose the transaction mode."
			} else {
				var kind string
				var src *string
				var acc *uuid.UUID
				var receipt, payment, active bool
				if err := tx.QueryRow(q.ctx, `SELECT kind, source, account_id, receipt, payment, active FROM mpump_mops WHERE id = $1 AND branch_id = $2`, id, branch).
					Scan(&kind, &src, &acc, &receipt, &payment, &active); err != nil {
					if !errors.Is(err, pgx.ErrNoRows) {
						return err
					}
					f["mopId"] = "Choose a transaction mode of this branch."
				} else {
					switch {
					case !active:
						f["mopId"] = "This mode is switched off."
					case in.Kind == "mop" && kind == "allocation" && deref(src) != "cash_loading":
						f["mopId"] = "An allocation mode is filled from its own screen (" + mopSources[deref(src)] + "), not typed here."
					case in.Kind == "credit_receipt" && !receipt:
						f["mopId"] = "This mode does not take receipts."
					case in.Kind == "payment" && !payment:
						f["mopId"] = "This mode does not make payments."
					case (kind == "adjustment" || kind == "account") && acc == nil:
						f["mopId"] = "This mode has no account yet; set it in Moving Pump masters > transaction modes."
					}
				}
				mop = &id
			}
		}
		// Cards.
		if in.Kind == "fleet_customer" || in.Kind == "fleet_own" || in.Kind == "net_loading" {
			no, name := strings.ToUpper(strings.TrimSpace(in.CardNo)), strings.TrimSpace(in.CardName)
			if n := len(no); n < 1 || n > 20 {
				f["cardNo"] = "Give the card number, up to 20 characters."
			}
			if n := len(name); n < 1 || n > 50 {
				f["cardName"] = "Give the name on the card, up to 50 characters."
			}
			var cid uuid.UUID
			var mName string
			var own bool
			err := tx.QueryRow(q.ctx, `SELECT id, card_name, own FROM mpump_fleet_cards WHERE branch_id = $1 AND upper(card_no) = $2 AND active`, branch, no).Scan(&cid, &mName, &own)
			switch {
			case err != nil && !errors.Is(err, pgx.ErrNoRows):
				return err
			case err == nil:
				if !strings.EqualFold(mName, name) {
					f["cardName"] = "Card " + no + " is " + mName + " in the master."
				}
				if in.Kind == "fleet_own" && !own {
					f["cardNo"] = "Card " + no + " is a customer's card, not one of your own."
				}
				if in.Kind == "fleet_customer" && own {
					f["cardNo"] = "Card " + no + " is one of your own cards; use Fleet Sale Own Party."
				}
				card = &cid
			case in.Kind == "fleet_own":
				f["cardNo"] = "Choose one of your own cards (Moving Pump masters > fleet cards)."
			}
			cardNo, cardName = &no, &name
		}
		// Fuel lines: vehicle, product, rate type, quantity and amount.
		if fuel {
			v := strings.ToUpper(strings.TrimSpace(in.VehicleNo))
			if n := len(v); n < 1 || n > 15 {
				f["vehicleNo"] = "Give the vehicle number, up to 15 characters."
			}
			vehicle = &v
			it, err := uuid.Parse(in.ItemID)
			var dayRate int64
			if err != nil {
				f["itemId"] = "Choose the product."
			} else if err := tx.QueryRow(q.ctx, `SELECT (rate * 100)::bigint FROM mpump_day_rates WHERE day_id = $1 AND item_id = $2`, day, it).Scan(&dayRate); err != nil {
				if !errors.Is(err, pgx.ErrNoRows) {
					return err
				}
				f["itemId"] = "Choose a product of the day."
			}
			item = &it
			rt := orDay(in.RateType)
			rv, msg := rateOf(rt, dayRate, in.Rate, q.branchAllowed(ResShift, authz.Approve, branch))
			if msg != "" && f["itemId"] == "" {
				f["rateType"] = msg
			}
			rateType = &rt
			if len(f) == 0 {
				l, a, msg := billed(in.Qty, in.Amount, rv)
				if msg != "" {
					f["qty"] = strings.ReplaceAll(strings.ReplaceAll(msg, "billed ", ""), "Billed ", "")
				} else {
					amount = a
					rs, qs := tax.FormatFixed(rv, tax.ScaleMoney), litres(l)
					rate, qty = &rs, &qs
				}
			}
		}
		if amount <= 0 && f["amount"] == "" && f["qty"] == "" {
			f["amount"] = "Give the amount, above zero."
		}
		// Category and Particular.
		if cats, ok := categoriesFor[in.Kind]; ok {
			if !contains2(cats, in.Category) {
				f["category"] = "Choose the category type."
			} else if pid, err := uuid.Parse(in.PartyID); err != nil {
				f["partyId"] = "Choose the particular."
			} else {
				var ok bool
				var e error
				switch in.Category {
				case "customer":
					e = tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM customers WHERE id = $1 AND company_id = $2 AND is_active)`, pid, q.company).Scan(&ok)
					customer = &pid
				case "mode":
					e = tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM mpump_mops WHERE id = $1 AND branch_id = $2 AND active AND kind NOT IN ('allocation'))`, pid, branch).Scan(&ok)
					partyMop = &pid
				case "employee":
					e = tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM employees WHERE id = $1 AND company_id = $2 AND (leaving_date IS NULL OR leaving_date >= CURRENT_DATE))`, pid, q.company).Scan(&ok)
					employee = &pid
				default:
					e = tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM mpump_staff_roles WHERE employee_id = $1 AND branch_id = $2 AND role = $3)`, pid, branch, in.Category).Scan(&ok)
					employee = &pid
				}
				if e != nil {
					return e
				}
				if !ok {
					f["partyId"] = "Choose a " + strings.TrimSuffix(entryCategories[in.Category], " Name") + " of this branch."
				}
			}
		}
		if in.Kind == "expense" {
			eid, err := uuid.Parse(in.ExpenseItemID)
			ok := false
			if err == nil {
				if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM mpump_expense_items WHERE id = $1 AND branch_id = $2 AND active)`, eid, branch).Scan(&ok); err != nil {
					return err
				}
			}
			if !ok {
				f["expenseItemId"] = "Choose the expense head and particular."
			}
			expense = &eid
		}
		if len(f) > 0 {
			return f
		}
		// Apna Card Reconcile: against an own-card line of this shift, never more than it.
		if in.Kind == "apna" {
			sid, err := uuid.Parse(in.SourceEntryID)
			if err != nil {
				return fieldErrors{"sourceEntryId": "Choose the own-card line this reconciles."}
			}
			var own, used int64
			if err := tx.QueryRow(q.ctx, `SELECT (e.amount * 100)::bigint, COALESCE((SELECT (sum(x.amount) * 100)::bigint FROM mpump_entries x WHERE x.source_entry_id = e.id AND x.status = 'active'), 0)
				FROM mpump_entries e WHERE e.id = $1 AND e.shift_id = $2 AND e.kind = 'fleet_own' AND e.status = 'active' FOR UPDATE`, sid, shift).Scan(&own, &used); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return fieldErrors{"sourceEntryId": "Choose an own-card line of this shift."}
				}
				return err
			}
			if used+amount > own {
				return fieldErrors{"amount": fmt.Sprintf("The own-card line is ₹%s, ₹%s already reconciled; ₹%s more is too much.", tax.Money(own), tax.Money(used), tax.Money(amount))}
			}
			source = &sid
		}
		// A fleet line may settle a Net Sale delivery; its fleet lines never exceed its billed amount.
		if (in.Kind == "fleet_customer" || in.Kind == "fleet_own") && strings.TrimSpace(in.DeliveryLineID) != "" {
			did, err := uuid.Parse(in.DeliveryLineID)
			if err != nil {
				return fieldErrors{"deliveryLineId": "Choose a Net Sale line of this shift."}
			}
			var billedAmt, used int64
			if err := tx.QueryRow(q.ctx, `SELECT (l.billed_amount * 100)::bigint, COALESCE((SELECT (sum(e.amount) * 100)::bigint FROM mpump_entries e WHERE e.delivery_line_id = l.id AND e.status = 'active'), 0)
				FROM mpump_lines l WHERE l.id = $1 AND l.shift_id = $2 AND l.kind = 'delivery' AND l.status = 'active' FOR UPDATE`, did, shift).Scan(&billedAmt, &used); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return fieldErrors{"deliveryLineId": "Choose a Net Sale line of this shift."}
				}
				return err
			}
			if used+amount > billedAmt {
				return fieldErrors{"deliveryLineId": fmt.Sprintf("That Net Sale was billed ₹%s and ₹%s is already settled by card; this line would sell it twice.", tax.Money(billedAmt), tax.Money(used))}
			}
			delivery = &did
		}
		var category *string
		if in.Category != "" && categoriesFor[in.Kind] != nil {
			category = &in.Category
		}
		id = uuid.New()
		if _, err := tx.Exec(q.ctx, `INSERT INTO mpump_entries (id, company_id, branch_id, shift_id, kind, amount, mop_id, card_id, card_no, card_name, vehicle_no, item_id, rate_type, rate, qty,
			category, customer_id, employee_id, party_mop_id, expense_item_id, source_entry_id, delivery_line_id, challan, remarks, created_by)
			VALUES ($1, $2, $3, $4, $5, $6::numeric / 100, $7, $8, $9, $10, $11, $12, $13, $14::numeric, $15::numeric, $16, $17, $18, $19, $20, $21, $22, $23, $24, $25)`,
			id, q.company, branch, shift, in.Kind, amount, mop, card, cardNo, cardName, vehicle, item, rateType, rate, qty, category, customer, employee, partyMop, expense, source, delivery,
			nilIfBlank(in.Challan), nilIfBlank(in.Remarks), q.p.UserID); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE mpump_shifts SET version = version + 1, updated_by = $2, updated_at = now() WHERE id = $1`, shift, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "entry_added", "mpump_entry", id.String(), map[string]any{"shift": shift, "kind": in.Kind, "amount": tax.Money(amount)})
		return keepAnswer(q, tx, key, id)
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, status, map[string]string{"id": id.String()})
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// cancelEntry answers POST /mpump/entries/{entryID}/cancel: an entry taken back with its reason while its
// shift is open; an own-card line with reconciliations is taken back after them.
func (h *Handler) cancelEntry(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "entryID"))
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
		var shift uuid.UUID
		var kind, status string
		if err := tx.QueryRow(q.ctx, `SELECT shift_id, kind, status FROM mpump_entries WHERE id = $1 FOR UPDATE`, id).Scan(&shift, &kind, &status); err != nil {
			return err
		}
		_, _, shiftStatus, _, err := shiftOf(q, tx, shift, authz.Edit, true)
		if err != nil {
			return err
		}
		if !shiftEditable(shiftStatus) {
			return problem(http.StatusConflict, "shift_closed", "This shift is closed.")
		}
		if status != "active" {
			return problem(http.StatusConflict, "already_cancelled", "This entry is already cancelled.")
		}
		var children int
		if err := tx.QueryRow(q.ctx, `SELECT count(*) FROM mpump_entries WHERE source_entry_id = $1 AND status = 'active'`, id).Scan(&children); err != nil {
			return err
		}
		if children > 0 {
			return problem(http.StatusConflict, "reconciled", fmt.Sprintf("%d Apna Card Reconcile line(s) stand on this own-card line; cancel them first.", children))
		}
		if _, err := tx.Exec(q.ctx, `UPDATE mpump_entries SET status = 'cancelled', cancel_reason = $2, cancelled_by = $3, cancelled_at = now() WHERE id = $1`, id, strings.TrimSpace(in.Reason), q.p.UserID); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE mpump_shifts SET version = version + 1, updated_by = $2, updated_at = now() WHERE id = $1`, shift, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "entry_cancelled", "mpump_entry", id.String(), map[string]any{"shift": shift, "kind": kind, "reason": in.Reason})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type entryView struct {
	ID           string    `json:"id"`
	Kind         string    `json:"kind"`
	Amount       string    `json:"amount"`
	Mop          *string   `json:"mop"`
	CardNo       *string   `json:"cardNo"`
	CardName     *string   `json:"cardName"`
	Matched      bool      `json:"matchedCard"`
	VehicleNo    *string   `json:"vehicleNo"`
	Item         *string   `json:"item"`
	RateType     *string   `json:"rateType"`
	Rate         *string   `json:"rate"`
	Qty          *string   `json:"qty"`
	Category     *string   `json:"category"`
	Particular   *string   `json:"particular"`
	ExpenseHead  *string   `json:"expenseHead"`
	SourceEntry  *string   `json:"sourceEntryId"`
	DeliveryLine *string   `json:"deliveryLineId"`
	Reconciled   string    `json:"reconciled"`
	Challan      *string   `json:"challan"`
	Remarks      *string   `json:"remarks"`
	Status       string    `json:"status"`
	CancelReason *string   `json:"cancelReason"`
	By           *string   `json:"by"`
	At           time.Time `json:"at"`
}

func loadEntries(q *req, tx pgx.Tx, shift uuid.UUID) ([]entryView, error) {
	rows, err := tx.Query(q.ctx, `
		SELECT e.id::text, e.kind, e.amount::text, m.name, e.card_no, e.card_name, e.card_id IS NOT NULL, e.vehicle_no, i.name, e.rate_type, e.rate::text, e.qty::text, e.category,
		       COALESCE(c.code || ' ' || c.name, em.code || ' ' || em.name, pm.name), x.head || ' / ' || x.particular, e.source_entry_id::text, e.delivery_line_id::text,
		       COALESCE((SELECT sum(r.amount) FROM mpump_entries r WHERE r.source_entry_id = e.id AND r.status = 'active'), 0)::numeric(14,2)::text,
		       e.challan, e.remarks, e.status, e.cancel_reason, u.full_name, e.created_at
		  FROM mpump_entries e LEFT JOIN mpump_mops m ON m.id = e.mop_id LEFT JOIN items i ON i.id = e.item_id LEFT JOIN customers c ON c.id = e.customer_id
		  LEFT JOIN employees em ON em.id = e.employee_id LEFT JOIN mpump_mops pm ON pm.id = e.party_mop_id LEFT JOIN mpump_expense_items x ON x.id = e.expense_item_id
		  LEFT JOIN users u ON u.id = e.created_by
		 WHERE e.shift_id = $1 ORDER BY e.kind, e.created_at`, shift)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (entryView, error) {
		var x entryView
		return x, r.Scan(&x.ID, &x.Kind, &x.Amount, &x.Mop, &x.CardNo, &x.CardName, &x.Matched, &x.VehicleNo, &x.Item, &x.RateType, &x.Rate, &x.Qty, &x.Category, &x.Particular,
			&x.ExpenseHead, &x.SourceEntry, &x.DeliveryLine, &x.Reconciled, &x.Challan, &x.Remarks, &x.Status, &x.CancelReason, &x.By, &x.At)
	})
	if out == nil {
		out = []entryView{}
	}
	return out, err
}

// moneyTotals is the shift's monetary summary from its lines and entries (paise):
//
//	Collection Total   = Nozzle Sale + Cash Loading + Dues Receipt
//	Shift Grand Total  = Collection Total − Payment Made
//
// Nozzle Sale is the Net Sale lines' actual amount (Amount As Company, nozzle-wise, Rajan's answer Q7);
// the billed amount and the Invoice Rate Difference are shown beside it. Cash Loading is the Sales By
// MOP lines of the Cash Loading mode; Net Loading is shown on its own and never counted as Cash Loading.
func moneyTotals(q *req, tx pgx.Tx, shift uuid.UUID) (map[string]string, error) {
	var nozzle, actual, cashLoading, dues, paid, netLoading int64
	if err := tx.QueryRow(q.ctx, `SELECT
		COALESCE((SELECT (sum(billed_amount) * 100)::bigint FROM mpump_lines WHERE shift_id = $1 AND kind = 'delivery' AND status = 'active'), 0),
		COALESCE((SELECT (sum(amount) * 100)::bigint FROM mpump_lines WHERE shift_id = $1 AND kind = 'delivery' AND status = 'active'), 0),
		COALESCE((SELECT (sum(e.amount) * 100)::bigint FROM mpump_entries e JOIN mpump_mops m ON m.id = e.mop_id WHERE e.shift_id = $1 AND e.kind = 'mop' AND e.status = 'active'
		          AND m.source = 'cash_loading'), 0),
		COALESCE((SELECT (sum(amount) * 100)::bigint FROM mpump_entries WHERE shift_id = $1 AND kind = 'credit_receipt' AND status = 'active'), 0),
		COALESCE((SELECT (sum(amount) * 100)::bigint FROM mpump_entries WHERE shift_id = $1 AND kind = 'payment' AND status = 'active'), 0),
		COALESCE((SELECT (sum(amount) * 100)::bigint FROM mpump_entries WHERE shift_id = $1 AND kind = 'net_loading' AND status = 'active'), 0)`, shift).
		Scan(&nozzle, &actual, &cashLoading, &dues, &paid, &netLoading); err != nil {
		return nil, err
	}
	m := func(n int64) string { return tax.FormatFixed(n, tax.ScaleMoney) }
	collection := actual + cashLoading + dues
	return map[string]string{"nozzleSale": m(actual), "billedSale": m(nozzle), "rateDifference": m(actual - nozzle), "cashLoading": m(cashLoading), "duesReceipt": m(dues), "paymentMade": m(paid),
		"collection": m(collection), "grandTotal": m(collection - paid), "netLoading": m(netLoading)}, nil
}

// shiftEntries answers GET /mpump/shifts/{shiftID}/entries: every money voucher of the shift (cancelled
// ones kept) with the monetary summary and each voucher's total.
func (h *Handler) shiftEntries(w http.ResponseWriter, r *http.Request) {
	shift, err := uuid.Parse(chi.URLParam(r, "shiftID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	q := begin(r)
	out := map[string]any{}
	err = h.tx(q, ResShift, authz.View, func(tx pgx.Tx) error {
		if _, _, _, _, err := shiftOf(q, tx, shift, authz.View, false); err != nil {
			return err
		}
		entries, err := loadEntries(q, tx, shift)
		if err != nil {
			return err
		}
		totals := map[string]int64{}
		for _, e := range entries {
			if e.Status == "active" {
				n, _ := tax.ParseFixed(e.Amount, tax.ScaleMoney)
				totals[e.Kind] += n
			}
		}
		byKind := map[string]string{}
		for k := range entryKinds {
			byKind[k] = tax.FormatFixed(totals[k], tax.ScaleMoney)
		}
		money, err := moneyTotals(q, tx, shift)
		if err != nil {
			return err
		}
		lines, err := loadLines(q, tx, shift, nil)
		if err != nil {
			return err
		}
		deliveries := []lineView{}
		for _, l := range lines {
			if l.Kind == "delivery" && l.Status == "active" {
				deliveries = append(deliveries, l)
			}
		}
		out["entries"], out["totals"], out["money"], out["deliveries"] = entries, byKind, money, deliveries
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	out["kinds"], out["categories"], out["categoriesFor"] = entryKinds, entryCategories, categoriesFor
	httpx.JSON(w, http.StatusOK, out)
}
