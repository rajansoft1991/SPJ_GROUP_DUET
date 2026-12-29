package handling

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

// Work on a rake beyond unloading and loading: the receipt of each truck at its destination, other
// services billed to the vendor, other costs billed by their parties, and reopening a closed rake.

// receiveLoad records what reached the destination by a truck's signed challan. Custody counts the
// received quantity; a hired truck paid a tonne or a bag is paid on what arrived. It can be entered
// or corrected until the truck's hire is billed.
func (h *Handler) receiveLoad(w http.ResponseWriter, r *http.Request) {
	id, err1 := uuid.Parse(chi.URLParam(r, "jobID"))
	load, err2 := uuid.Parse(chi.URLParam(r, "loadID"))
	if err1 != nil || err2 != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		ReceivedOn, ReceivedQty, Note, ReceivedBy string
		ReceivedBags                              *int
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	day, err := time.Parse("2006-01-02", in.ReceivedOn)
	if err != nil {
		f["receivedOn"] = "Give the date the truck reached."
	}
	qty := parseQty(in.ReceivedQty, f, "receivedQty")
	if in.ReceivedBags != nil && *in.ReceivedBags < 0 {
		f["receivedBags"] = "Give the bags received, or leave it empty."
	}
	by := optText(in.ReceivedBy)
	if by != nil && (len([]rune(*by)) < 2 || len([]rune(*by)) > 80) {
		f["receivedBy"] = "Give who signed the receipt, 2 to 80 characters."
	}
	note := optText(in.Note)
	if note != nil && len([]rune(*note)) > 200 {
		f["note"] = "Keep the note to 200 characters."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	err = h.tx(q, ResJob, authz.Edit, func(tx pgx.Tx) error {
		var branch uuid.UUID
		var status string
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, status FROM handling_jobs WHERE id = $1 FOR UPDATE`, id).Scan(&branch, &status); err != nil {
			return err
		}
		if !q.branchAllowed(ResJob, authz.Edit, branch) {
			return errNoAccess
		}
		if status == "cancelled" {
			return problem(http.StatusConflict, "job_cancelled", "This rake was cancelled.")
		}
		var loaded time.Time
		var prevDay *time.Time
		var loadedQty int64
		var bags *int
		var basis, toKind, goods string
		var godown *uuid.UUID
		var billed bool
		var rate, km10 *int64
		var eway *string
		if err := tx.QueryRow(q.ctx, `SELECT l.load_date, (l.quantity * 1000)::bigint, l.bags, COALESCE(l.hire_basis, ''), (l.hire_rate * 100)::bigint, l.hire_id IS NOT NULL,
			l.to_kind, l.godown_id, l.goods, l.received_on, l.eway_bill_no, (l.km * 10)::bigint FROM handling_loads l WHERE l.id = $1 AND l.job_id = $2 FOR UPDATE`, load, id).
			Scan(&loaded, &loadedQty, &bags, &basis, &rate, &billed, &toKind, &godown, &goods, &prevDay, &eway, &km10); err != nil {
			return err
		}
		if billed {
			return problem(http.StatusConflict, "hire_billed", "This truck's hire is billed already; cancel that bill before changing its receipt.")
		}
		var claim *string
		if err := tx.QueryRow(q.ctx, `SELECT claim_no FROM handling_claims WHERE load_id = $1 AND status <> 'cancelled'`, load).Scan(&claim); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if claim != nil {
			return problem(http.StatusConflict, "claim_made", "Shortage claim "+*claim+" stands on this receipt; cancel it before changing the receipt.")
		}
		if day.Before(loaded) || day.After(istDate(time.Now())) {
			return fieldErrors{"receivedOn": "Give a date from the loading day to today."}
		}
		// An e-way bill is valid a day for each 200 km or part (Rule 138(10)); a truck reaching later
		// travelled on an extended or new one, which the receipt notes.
		if eway != nil && km10 != nil && *km10 > 0 {
			days := int((*km10 + 1999) / 2000)
			till := loaded.AddDate(0, 0, days)
			if day.After(till) && note == nil {
				return fieldErrors{"note": fmt.Sprintf("The e-way bill for this %s km trip was valid till %s; note its extension or new e-way bill.", tax.FormatFixed(*km10, 1), till.Format("02/01/2006"))}
			}
		}
		if toKind == "godown" {
			// Goods count in custody only from the signed receipt, at what arrived in MT and bags.
			if by == nil {
				return fieldErrors{"receivedBy": "Give who signed the receipt at the godown."}
			}
			if bags != nil && in.ReceivedBags == nil {
				return fieldErrors{"receivedBags": fmt.Sprintf("%d bags were loaded; give the bags received.", *bags)}
			}
			// The earlier of this and any earlier receipt day is the one a storage bill may cover.
			first := day
			if prevDay != nil && prevDay.Before(first) {
				first = *prevDay
			}
			_, cust, err := jobVendor(q, tx, id)
			if err != nil {
				return err
			}
			if err := storageLock(q, tx, branch, cust, first); err != nil {
				return err
			}
		}
		if qty > loadedQty {
			return fieldErrors{"receivedQty": "No more than the " + q3(loadedQty) + " MT loaded can be received."}
		}
		if in.ReceivedBags != nil && bags != nil && *in.ReceivedBags > *bags {
			return fieldErrors{"receivedBags": fmt.Sprintf("No more than the %d bags loaded can be received.", *bags)}
		}
		// A hired truck paid a tonne or a bag earns its hire on what arrived.
		var hire *string
		if rate != nil {
			n := int64(1000)
			switch basis {
			case "MT":
				n = qty
			case "BAG":
				b := bags
				if in.ReceivedBags != nil {
					b = in.ReceivedBags
				}
				if b == nil {
					return fieldErrors{"receivedBags": "Give the bags received: this truck's hire is paid by the bag."}
				}
				n = int64(*b) * 1000
			}
			a := tax.MulDiv(n, *rate, 1, 1000)
			if a <= 0 {
				return fieldErrors{"receivedQty": "Nothing arrived, so the truck earns no hire; take the loss up as a claim."}
			}
			h := tax.Money(a)
			hire = &h
		}
		if _, err := tx.Exec(q.ctx, `UPDATE handling_loads SET received_on = $2, received_qty = $3::numeric, received_bags = $4, receipt_note = $5,
			hire_amount = COALESCE($6::numeric, hire_amount), received_by = $7 WHERE id = $1`, load, day, q3(qty), in.ReceivedBags, note, hire, by); err != nil {
			return err
		}
		// Goods already delivered out of custody cannot be taken back by a lower receipt.
		if toKind == "godown" && godown != nil {
			_, cust, err := jobVendor(q, tx, id)
			if err != nil {
				return err
			}
			neg, err := custodyNegative(q, tx, branch, *godown, cust, goods)
			if err != nil {
				return err
			}
			if neg {
				return fieldErrors{"receivedQty": "More " + goods + " has gone out of that godown than this receipt leaves there."}
			}
		}
		q.audit(tx, "truck_received", "handling_job", id.String(), map[string]any{"load": load, "receivedOn": in.ReceivedOn, "quantity": q3(qty), "short": q3(loadedQty - qty)})
		return touch(q, tx, id)
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// addExtra records another service done for the vendor on an open rake, billed with it.
func (h *Handler) addExtra(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "jobID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct{ ServiceID, Quantity, Note string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	svc, err := uuid.Parse(in.ServiceID)
	if err != nil {
		f["serviceId"] = "Choose the service done."
	}
	qty := parseQty(in.Quantity, f, "quantity")
	note := optText(in.Note)
	if note != nil && len([]rune(*note)) > 120 {
		f["note"] = "Keep the note to 120 characters."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	var xid uuid.UUID
	err = h.tx(q, ResJob, authz.Edit, func(tx pgx.Tx) error {
		if _, _, err := lockJob(q, tx, id, ResJob, authz.Edit); err != nil {
			return err
		}
		var kind string
		var active, rated bool
		if err := tx.QueryRow(q.ctx, `SELECT s.kind, s.is_active, EXISTS (SELECT 1 FROM handling_contract_rates r JOIN handling_jobs j ON j.contract_id = r.contract_id
			WHERE j.id = $2 AND r.service_id = s.id) FROM handling_services s WHERE s.id = $1 AND s.company_id = $3`, svc, id, q.company).Scan(&kind, &active, &rated); err != nil || !active || kind != "other" {
			return fieldErrors{"serviceId": "Choose an active other service (not unloading, transport or storage)."}
		}
		if !rated {
			return fieldErrors{"serviceId": "The vendor's contract has no rate for this service; add it to the contract first."}
		}
		if err := tx.QueryRow(q.ctx, `INSERT INTO handling_job_extras (company_id, job_id, service_id, quantity, note, created_by) VALUES ($1, $2, $3, $4::numeric, $5, $6) RETURNING id`,
			q.company, id, svc, q3(qty), note, q.p.UserID).Scan(&xid); err != nil {
			return err
		}
		q.audit(tx, "extra_service_added", "handling_job", id.String(), map[string]any{"extra": xid, "service": svc, "quantity": q3(qty)})
		return touch(q, tx, id)
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": xid})
}

// deleteExtra removes another service from an open rake.
func (h *Handler) deleteExtra(w http.ResponseWriter, r *http.Request) {
	id, err1 := uuid.Parse(chi.URLParam(r, "jobID"))
	xid, err2 := uuid.Parse(chi.URLParam(r, "entryID"))
	if err1 != nil || err2 != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	q := begin(r)
	err := h.tx(q, ResJob, authz.Edit, func(tx pgx.Tx) error {
		if _, _, err := lockJob(q, tx, id, ResJob, authz.Edit); err != nil {
			return err
		}
		tag, err := tx.Exec(q.ctx, `DELETE FROM handling_job_extras WHERE id = $1 AND job_id = $2`, xid, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		q.audit(tx, "extra_service_removed", "handling_job", id.String(), map[string]any{"extra": xid})
		return touch(q, tx, id)
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// addJobExpense books another cost of a rake (loader hire, tarpaulins, sweeping) as a purchase bill to
// the party's ledger at once.
func (h *Handler) addJobExpense(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "jobID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct{ SupplierID, ItemID, ExpenseDate, Description, Quantity, Rate, PartyRef, LoadID, CostKind string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	// A trip cost of one of our own trucks (diesel, driver, toll, repair): linked to the load it
	// carried, and shown under Own trucks in Rake Profit.
	var load *uuid.UUID
	var costKind *string
	if strings.TrimSpace(in.LoadID) != "" {
		l, err := uuid.Parse(in.LoadID)
		if err != nil {
			f["loadId"] = "Choose the trip (a truck load of this rake)."
		} else {
			load = &l
		}
		switch in.CostKind {
		case "diesel", "driver", "toll", "repair", "other":
			k := in.CostKind
			costKind = &k
		default:
			f["costKind"] = "Choose the trip cost: diesel, driver, toll, repair or other."
		}
	} else if in.CostKind != "" {
		f["loadId"] = "Choose the trip this cost is for."
	}
	sup, err := uuid.Parse(in.SupplierID)
	if err != nil {
		f["supplierId"] = "Choose the party the cost is owed to."
	}
	item, err := uuid.Parse(in.ItemID)
	if err != nil {
		f["itemId"] = "Choose the expense (a service item)."
	}
	day, err := time.Parse("2006-01-02", in.ExpenseDate)
	if err != nil || day.After(istDate(time.Now())) {
		f["expenseDate"] = "Give the date of the cost, today or before."
	}
	desc := strings.TrimSpace(in.Description)
	if desc == "" || len([]rune(desc)) > 120 {
		f["description"] = "Say what the cost is for, up to 120 characters."
	}
	qty := parseQty(in.Quantity, f, "quantity")
	rate := parseMoney(in.Rate, f, "rate", false)
	ref := optText(in.PartyRef)
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	amount := tax.MulDiv(qty, rate, 1, 1000)
	if amount <= 0 {
		reply(w, r, fieldErrors{"rate": "The cost works out to nothing."})
		return
	}
	q := begin(r)
	var out struct {
		ID      uuid.UUID `json:"id"`
		EntryNo string    `json:"entryNo"`
		Amount  string    `json:"amount"`
		BillNo  string    `json:"purchaseBillNo"`
	}
	err = h.tx(q, ResJob, authz.Approve, func(tx pgx.Tx) error {
		var branch uuid.UUID
		var status, branchCode, rr string
		var no int
		if err := tx.QueryRow(q.ctx, `SELECT j.branch_id, j.status, j.job_no, b.code, j.rr_no FROM handling_jobs j JOIN branches b ON b.id = j.branch_id WHERE j.id = $1 FOR UPDATE OF j`, id).
			Scan(&branch, &status, &no, &branchCode, &rr); err != nil {
			return err
		}
		if !q.branchAllowed(ResJob, authz.Approve, branch) {
			return errNoAccess
		}
		if status == "cancelled" {
			return problem(http.StatusConflict, "job_cancelled", "This rake was cancelled.")
		}
		if err := checkSupplier(q, tx, sup, "supplierId"); err != nil {
			return err
		}
		var kind, unit string
		var active bool
		if err := tx.QueryRow(q.ctx, `SELECT kind, is_active, unit FROM items WHERE id = $1 AND company_id = $2`, item, q.company).Scan(&kind, &active, &unit); err != nil || kind != "service" || !active {
			return fieldErrors{"itemId": "Choose an active service item."}
		}
		if load != nil {
			var truck string
			var vkind *string
			var loadDay time.Time
			if err := tx.QueryRow(q.ctx, `SELECT l.truck_no, v.kind, l.load_date FROM handling_loads l LEFT JOIN handling_vehicles v ON v.id = l.vehicle_id
				WHERE l.id = $1 AND l.job_id = $2`, *load, id).Scan(&truck, &vkind, &loadDay); errors.Is(err, pgx.ErrNoRows) {
				return fieldErrors{"loadId": "This trip is not a truck load of this rake."}
			} else if err != nil {
				return err
			}
			if vkind == nil || *vkind != "own" {
				return fieldErrors{"loadId": "Truck " + truck + " is not one of our own trucks; a hired truck's cost is its hire bill."}
			}
			if day.Before(loadDay) {
				return fieldErrors{"expenseDate": "A trip cost cannot be dated before the trip (" + loadDay.Format("02/01/2006") + ")."}
			}
			desc = fmt.Sprintf("%s, truck %s", desc, truck)
			if len([]rune(desc)) > 120 {
				desc = string([]rune(desc)[:120])
			}
		}
		var seq int
		if err := tx.QueryRow(q.ctx, `SELECT count(*) + 1 FROM handling_job_expenses WHERE job_id = $1`, id).Scan(&seq); err != nil {
			return err
		}
		out.ID = uuid.New()
		out.EntryNo = fmt.Sprintf("%s/HOX/R%d-%d", branchCode, no, seq)
		bill, number, total, err := postExpenseBill(q, tx, ResJob, expenseBill{branch: branch, supplier: sup, day: day, key: entryKey("other", out.ID),
			supplierRef: refOr(ref, out.EntryNo), reference: "RR " + rr, notes: fmt.Sprintf("%s for rake %d (RR %s)", desc, no, rr),
			lines: []expenseLine{{item: item, desc: fmt.Sprintf("%s, rake %d", desc, no), qty: qty, rate: rate, unitText: unit}}})
		if err != nil {
			return postErr(err)
		}
		out.Amount, out.BillNo = tax.Money(total), number
		if _, err := tx.Exec(q.ctx, `INSERT INTO handling_job_expenses (id, company_id, branch_id, job_id, supplier_id, item_id, expense_date, description, quantity, rate, amount,
			entry_no, purchase_bill_id, created_by, load_id, cost_kind) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::numeric, $10::numeric, $11::numeric, $12, $13, $14, $15, $16)`,
			out.ID, q.company, branch, id, sup, item, day, desc, q3(qty), tax.Money(rate), out.Amount, out.EntryNo, bill, q.p.UserID, load, costKind); err != nil {
			return err
		}
		q.audit(tx, "rake_expense_posted", "handling_job", id.String(), map[string]any{"amount": out.Amount, "entry": out.EntryNo, "supplier": sup})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
}

// reopenJob opens a closed rake that is not billed yet, to correct it: its gang wage and truck hire
// bills are cancelled (reversed on today's date) and made again when it closes. A bill already paid
// stops the reopening.
func (h *Handler) reopenJob(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "jobID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct{ Reason string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	reason := strings.TrimSpace(in.Reason)
	if len([]rune(reason)) < 3 || len([]rune(reason)) > 180 {
		reply(w, r, fieldErrors{"reason": "Give the reason, 3 to 180 characters."})
		return
	}
	q := begin(r)
	var cancelled []string
	err = h.tx(q, ResJob, authz.Approve, func(tx pgx.Tx) error {
		var branch uuid.UUID
		var status string
		var no int
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, status, job_no FROM handling_jobs WHERE id = $1 FOR UPDATE`, id).Scan(&branch, &status, &no); err != nil {
			return err
		}
		if !q.branchAllowed(ResJob, authz.Approve, branch) || !q.branchAllowed(ResLabour, authz.Approve, branch) {
			return errNoAccess
		}
		switch status {
		case "closed":
		case "billed":
			return problem(http.StatusConflict, "job_billed", "This rake is billed; correct the vendor's bill with a credit note instead.")
		default:
			return problem(http.StatusConflict, "job_not_closed", "Only a closed rake can be reopened.")
		}
		why := "Rake reopened: " + reason
		rows, err := tx.Query(q.ctx, `SELECT 'labour', b.id, b.purchase_bill_id, b.entry_no FROM handling_labour_bills b WHERE b.job_id = $1 AND b.cancelled_at IS NULL
			UNION ALL SELECT 'hire', b.id, b.purchase_bill_id, b.entry_no FROM handling_hire_bills b WHERE b.job_id = $1 AND b.cancelled_at IS NULL`, id)
		if err != nil {
			return err
		}
		type open struct {
			kind     string
			id, bill uuid.UUID
			entry    string
		}
		var bills []open
		for rows.Next() {
			var x open
			if err := rows.Scan(&x.kind, &x.id, &x.bill, &x.entry); err != nil {
				rows.Close()
				return err
			}
			bills = append(bills, x)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, b := range bills {
			if err := cancelExpenseBill(q, tx, b.bill, why); err != nil {
				return postErr(err)
			}
			if b.kind == "labour" {
				if _, err := tx.Exec(q.ctx, `UPDATE handling_labour_bills SET cancelled_at = now(), cancelled_by = $2, cancel_reason = $3 WHERE id = $1`, b.id, q.p.UserID, why); err != nil {
					return err
				}
				if _, err := tx.Exec(q.ctx, `UPDATE handling_unloads SET labour_id = NULL WHERE labour_id = $1`, b.id); err != nil {
					return err
				}
			} else {
				if _, err := tx.Exec(q.ctx, `UPDATE handling_hire_bills SET cancelled_at = now(), cancelled_by = $2, cancel_reason = $3 WHERE id = $1`, b.id, q.p.UserID, why); err != nil {
					return err
				}
				if _, err := tx.Exec(q.ctx, `UPDATE handling_loads SET hire_id = NULL WHERE hire_id = $1`, b.id); err != nil {
					return err
				}
			}
			cancelled = append(cancelled, b.entry)
		}
		if _, err := tx.Exec(q.ctx, `UPDATE handling_jobs SET status = 'open', closed_by = NULL, closed_at = NULL, version = version + 1 WHERE id = $1`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `DELETE FROM handling_job_rates WHERE job_id = $1`, id); err != nil {
			return err
		}
		q.audit(tx, "rake_reopened", "handling_job", id.String(), map[string]any{"no": no, "reason": reason, "cancelledBills": cancelled})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"cancelledBills": cancelled})
}
