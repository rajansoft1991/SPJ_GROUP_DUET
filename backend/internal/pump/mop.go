package pump

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// Sales MOP (Shift Update B2, Rajan's prompt of 30 Dec 2026). A branch keeps its own list of modes of
// payment: cash, UPI (PhonePe and the like), card, fleet card, or an account (cash deposited at the
// oil company's office, say). Every MOP posts as a receipt, so its account is a cash, bank or
// clearing account; a rounding off or an invoice difference is not a MOP and waits for Rajan's word. A shift's tenders each name one, and the Sales MOP view adds
// them up with the credit slips and bills against the nozzle sale.

type mopRow struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Kind      string  `json:"kind"`      // cash, upi, card, fleet or account
	AccountID *string `json:"accountId"` // where it is received; none: the branch's setup account for its kind
	Account   *string `json:"account"`
	Active    bool    `json:"active"`
}

var mopKinds = map[string]string{"cash": "Cash", "upi": "UPI", "card": "Card", "fleet": "Fleet card", "account": "Account"}

// listMops answers GET /pump/mops?branch=: the branch's modes of payment, in their order.
func (h *Handler) listMops(w http.ResponseWriter, r *http.Request) {
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil {
		reply(w, r, fieldErrors{"branch": "Choose a branch."})
		return
	}
	q := begin(r)
	out := []mopRow{}
	err = h.tx(q, ResShift, authz.View, func(tx pgx.Tx) error {
		if !q.branchAllowed(ResShift, authz.View, branch) {
			return errNoAccess
		}
		rows, err := tx.Query(q.ctx, `SELECT m.id::text, m.name, m.kind, m.account_id::text, a.code || ' ' || a.name, m.active
			FROM pump_mops m LEFT JOIN accounts a ON a.id = m.account_id WHERE m.branch_id = $1 ORDER BY m.sort, m.name`, branch)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (mopRow, error) {
			var x mopRow
			return x, r.Scan(&x.ID, &x.Name, &x.Kind, &x.AccountID, &x.Account, &x.Active)
		})
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"mops": out})
}

// saveMops answers PUT /pump/mops?branch=: the whole list in order. A row with an id changes that
// MOP; one without adds it. A MOP left out is switched off, never deleted, since tenders name it.
func (h *Handler) saveMops(w http.ResponseWriter, r *http.Request) {
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil {
		reply(w, r, fieldErrors{"branch": "Choose a branch."})
		return
	}
	var in struct {
		Mops []struct {
			ID        string `json:"id"`
			Name      string `json:"name"`
			Kind      string `json:"kind"`
			AccountID string `json:"accountId"`
			Active    *bool  `json:"active"`
		} `json:"mops"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	err = h.tx(q, ResSetup, authz.Edit, func(tx pgx.Tx) error {
		if !q.branchAllowed(ResSetup, authz.Edit, branch) {
			return errNoAccess
		}
		f := fieldErrors{}
		kept := []uuid.UUID{}
		seen := map[string]bool{}
		for i, m := range in.Mops {
			key := fmt.Sprintf("mops.%d", i)
			name := strings.TrimSpace(m.Name)
			if name == "" || len([]rune(name)) > 40 {
				f[key] = "Give the MOP a name of up to 40 letters."
				continue
			}
			if seen[strings.ToLower(name)] {
				f[key] = "Give each MOP once."
				continue
			}
			seen[strings.ToLower(name)] = true
			if _, ok := mopKinds[m.Kind]; !ok {
				f[key] = "Choose cash, UPI, card, fleet card or account."
				continue
			}
			var acc *uuid.UUID
			if s := strings.TrimSpace(m.AccountID); s != "" {
				a, err := uuid.Parse(s)
				if err != nil {
					f[key] = "Choose an account of this company."
					continue
				}
				var ok bool
				if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM accounts WHERE id = $1 AND company_id = $2 AND is_active AND group_code = 'cash_bank'
					AND (owner_branch_id IS NULL OR owner_branch_id = $3))`, a, q.company, branch).Scan(&ok); err != nil {
					return err
				}
				if !ok {
					f[key] = "Choose an active cash, bank or clearing account that this branch may use; a MOP posts as a receipt into it."
					continue
				}
				acc = &a
			}
			if m.Kind == "account" && acc == nil {
				f[key] = "An account MOP names the account it is received in."
				continue
			}
			active := m.Active == nil || *m.Active
			if m.ID != "" {
				id, err := uuid.Parse(m.ID)
				if err != nil {
					f[key] = "This MOP is not of this branch."
					continue
				}
				// A MOP that tenders already name keeps its kind: their posting follows it.
				var kind string
				var used bool
				if err := tx.QueryRow(q.ctx, `SELECT kind, EXISTS (SELECT 1 FROM pump_tenders WHERE mop_id = $1) FROM pump_mops WHERE id = $1 AND branch_id = $2`, id, branch).Scan(&kind, &used); err != nil {
					if errors.Is(err, pgx.ErrNoRows) {
						f[key] = "This MOP is not of this branch."
						continue
					}
					return err
				}
				if used && kind != m.Kind {
					f[key] = "Tenders already name this MOP, so its kind stays " + mopKinds[kind] + "; add a new MOP instead."
					continue
				}
				if _, err := tx.Exec(q.ctx, `UPDATE pump_mops SET name = $2, kind = $3, account_id = $4, active = $5, sort = $6, updated_by = $7, updated_at = now() WHERE id = $1`,
					id, name, m.Kind, acc, active, i, q.p.UserID); err != nil {
					return err
				}
				kept = append(kept, id)
				continue
			}
			var id uuid.UUID
			if err := tx.QueryRow(q.ctx, `INSERT INTO pump_mops (company_id, branch_id, name, kind, account_id, active, sort, updated_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id`,
				q.company, branch, name, m.Kind, acc, active, i, q.p.UserID).Scan(&id); err != nil {
				var pe *pgconn.PgError
				if errors.As(err, &pe) && pe.Code == "23505" {
					f[key] = "This branch already has a MOP of this name."
					continue
				}
				return err
			}
			kept = append(kept, id)
		}
		if len(f) > 0 {
			return f
		}
		if _, err := tx.Exec(q.ctx, `UPDATE pump_mops SET active = false, updated_by = $3, updated_at = now() WHERE branch_id = $1 AND active AND NOT (id = ANY ($2))`,
			branch, kept, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "mops_set", "branch", branch.String(), map[string]any{"mops": len(in.Mops)})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type mopLine struct {
	Particular string `json:"particular"`
	Kind       string `json:"kind"` // a tender's kind, or credit, bill
	Amount     string `json:"amount"`
}

// shiftMop answers GET /pump/shifts/{shiftID}/mop: the Sales MOP of a shift. Each MOP's tenders, the
// credit slips (Credit Sales Party) and the bills raised at the nozzle add up to the grand total,
// against the nozzle sale and counter sales. What is out of the drawer besides (DSM shortage, pump
// expenses) is shown under it.
func (h *Handler) shiftMop(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "shiftID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	q := begin(r)
	out := map[string]any{}
	err = h.tx(q, ResShift, authz.View, func(tx pgx.Tx) error {
		v, _, err := loadShift(q, tx, id, false)
		if err != nil {
			return err
		}
		if !q.branchAllowed(ResShift, authz.View, v.BranchID) {
			return errNoAccess
		}
		lines := []mopLine{}
		var total, nozzle, counter int64
		rows, err := tx.Query(q.ctx, `SELECT COALESCE(m.name, CASE t.mode WHEN 'cash' THEN 'Cash' WHEN 'upi' THEN 'UPI' WHEN 'card' THEN 'Card' WHEN 'fleet' THEN 'Fleet card' ELSE t.mode END),
			t.mode, (sum(t.amount) * 100)::bigint FROM pump_tenders t LEFT JOIN pump_mops m ON m.id = t.mop_id
			WHERE t.shift_id = $1 GROUP BY 1, 2, m.sort ORDER BY m.sort NULLS LAST, 1`, id)
		if err != nil {
			return err
		}
		type part struct {
			name, kind string
			amount     int64
		}
		parts, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (part, error) {
			var x part
			return x, r.Scan(&x.name, &x.kind, &x.amount)
		})
		if err != nil {
			return err
		}
		var slips, bills, shortage, expenses int64
		if err := tx.QueryRow(q.ctx, `SELECT COALESCE((SELECT sum(amount) * 100 FROM pump_credit_slips WHERE shift_id = $1), 0)::bigint,
			COALESCE((SELECT sum(l.total * b.litres / NULLIF(l.quantity, 0)) * 100 FROM pump_shift_bills b JOIN sales_invoice_lines l ON l.invoice_id = b.invoice_id AND l.line_no = b.line_no WHERE b.shift_id = $1), 0)::bigint,
			COALESCE((SELECT sum(amount) * 100 FROM pump_cash_lines WHERE shift_id = $1 AND kind = 'shortage'), 0)::bigint,
			COALESCE((SELECT sum(amount) * 100 FROM pump_cash_lines WHERE shift_id = $1 AND kind = 'expense'), 0)::bigint,
			COALESCE((SELECT sum(amount) * 100 FROM pump_counter_sales WHERE shift_id = $1), 0)::bigint`, id).Scan(&slips, &bills, &shortage, &expenses, &counter); err != nil {
			return err
		}
		for _, p := range parts {
			lines = append(lines, mopLine{Particular: p.name, Kind: p.kind, Amount: tax.Money(p.amount)})
			total += p.amount
		}
		if slips != 0 {
			lines = append(lines, mopLine{Particular: "Credit Sales Party", Kind: "credit", Amount: tax.Money(slips)})
			total += slips
		}
		if bills != 0 {
			lines = append(lines, mopLine{Particular: "Bills at the nozzle", Kind: "bill", Amount: tax.Money(bills)})
			total += bills
		}
		// A credit customer's agreed rate is below the pump rate the nozzle sale is valued at.
		rate := map[uuid.UUID]int64{}
		for _, rd := range v.Readings {
			if rd.Rate != nil {
				if n, err := tax.ParseFixed(*rd.Rate, 2); err == nil && n > rate[rd.ItemID] {
					rate[rd.ItemID] = n
				}
			}
		}
		var disc int64
		for _, sl := range v.Slips {
			if sl.RateType != "customer" {
				continue
			}
			l, _ := tax.ParseFixed(sl.Litres, 3)
			r, _ := tax.ParseFixed(sl.Rate, 2)
			if pr := rate[sl.ItemID]; pr > r {
				disc += tax.MulDiv(l, pr-r, 1, 1000)
			}
		}
		if disc != 0 {
			lines = append(lines, mopLine{Particular: "Credit customer discount", Kind: "discount", Amount: tax.Money(disc)})
			total += disc
		}
		for _, a := range v.Adjustments {
			n, _ := tax.ParseFixed(strings.TrimPrefix(a.Amount, "-"), 2)
			if strings.HasPrefix(a.Amount, "-") {
				n = -n
			}
			name := "Rounding Off"
			if a.Kind == "difference" {
				name = "Reliance System Invoice Difference"
			}
			lines = append(lines, mopLine{Particular: name, Kind: a.Kind, Amount: tax.Money(n)})
			total += n
		}
		var company int64 // Amount As Per Company less the litres at the rate, nozzle by nozzle
		for _, rd := range v.Readings {
			n, _ := tax.ParseFixed(rd.Amount, 2)
			nozzle += n
			if rd.Difference != nil {
				d, _ := tax.ParseFixed(strings.TrimPrefix(*rd.Difference, "-"), 2)
				if strings.HasPrefix(*rd.Difference, "-") {
					d = -d
				}
				company += d
			}
		}
		out["companyDifference"] = tax.Money(company)
		out["lines"] = lines
		out["grandTotal"] = tax.Money(total)
		out["nozzleSale"] = tax.Money(nozzle)
		out["counterSales"] = tax.Money(counter)
		out["difference"] = tax.Money(total - nozzle - counter)
		out["dsmShortage"] = tax.Money(shortage)
		out["expenses"] = tax.Money(expenses)
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

type overviewRow struct {
	Particular string `json:"particular"`
	Detail     string `json:"detail"`
	Amount     string `json:"amount"`
}
type overviewGroup struct {
	Title string        `json:"title"`
	Total string        `json:"total"`
	Rows  []overviewRow `json:"rows"`
}

// shiftReconciliation answers GET /pump/shifts/{shiftID}/reconciliation: the shift's final summary
// (Rajan, 30 Dec 2026): Collection Total = Nozzle Sale + Cash Loading + Dues Receipt, and Grand Shift
// Total = Collection Total - Payment Made; and the Sales Overview, each group with its lines.
func (h *Handler) shiftReconciliation(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "shiftID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	q := begin(r)
	out := map[string]any{}
	err = h.tx(q, ResShift, authz.View, func(tx pgx.Tx) error {
		v, _, err := loadShift(q, tx, id, false)
		if err != nil {
			return err
		}
		if !q.branchAllowed(ResShift, authz.View, v.BranchID) {
			return errNoAccess
		}
		amt := func(s string) int64 {
			n, _ := tax.ParseFixed(strings.TrimPrefix(s, "-"), 2)
			if strings.HasPrefix(s, "-") {
				return -n
			}
			return n
		}
		groups := []*overviewGroup{}
		group := func(title string) *overviewGroup {
			g := &overviewGroup{Title: title, Rows: []overviewRow{}}
			groups = append(groups, g)
			return g
		}
		add := func(g *overviewGroup, p, d, a string) {
			g.Rows = append(g.Rows, overviewRow{Particular: p, Detail: d, Amount: a})
		}
		var nozzle int64
		for _, rd := range v.Readings {
			nozzle += amt(rd.Amount)
		}
		mop, credit, fleetC, fleetOwn, rec, dsm, exp, recv, party, net := group("Sale by MOP"), group("Credit Sale"), group("Fleet Sale Customer"), group("Fleet Sale Apna Card"),
			group("Apna Card Reconcile"), group("DSM Shortage"), group("Expenses"), group("Credit Received"), group("Payment Party"), group("Net Loading")
		for _, t := range v.Tenders {
			name := strings.ToUpper(t.Mode)
			if t.Mop != nil {
				name = *t.Mop
			}
			d := ""
			if t.Salesman != nil {
				d = *t.Salesman
			}
			add(mop, name, d, t.Amount)
		}
		for _, sl := range v.Slips {
			add(credit, sl.Customer, fmt.Sprintf("%s · %s L at ₹%s · challan %s", sl.Vehicle, sl.Litres, sl.Rate, sl.SlipNo), sl.Amount)
		}
		perCard := map[string]int64{}
		cardOrder := []string{}
		str := func(p *string) string {
			if p == nil {
				return ""
			}
			return *p
		}
		var loading int64
		for _, l := range v.FleetLines {
			card := strings.TrimSpace(str(l.CardNo) + " " + str(l.CardName))
			switch l.Kind {
			case "fleet":
				add(fleetC, card, fmt.Sprintf("%s · %s L at ₹%s · challan %s", str(l.Vehicle), str(l.Litres), str(l.Rate), str(l.ChallanNo)), l.Amount)
				if _, ok := perCard[card]; !ok {
					cardOrder = append(cardOrder, card)
				}
				perCard[card] += amt(l.Amount)
			case "own":
				add(fleetOwn, card, fmt.Sprintf("%s L at ₹%s · challan %s", str(l.Litres), str(l.Rate), str(l.ChallanNo)), l.Amount)
			case "reconcile":
				add(rec, str(l.Particular), str(l.Mode), l.Amount)
			case "loading":
				loading += amt(l.Amount)
			}
		}
		for _, c := range cardOrder {
			add(net, c, "credited by the oil company next day, less TDS", tax.Money(perCard[c]))
		}
		var dues, paid int64
		for _, c := range v.CashLines {
			switch c.Kind {
			case "shortage":
				add(dsm, c.For, c.Note, c.Amount)
			case "expense":
				add(exp, c.For, c.Note, c.Amount)
			case "collection":
				add(recv, c.For, c.Mode+" · "+c.Note, c.Amount)
				dues += amt(c.Amount)
			case "party_payment", "employee_payment", "transfer_out", "return":
				add(party, c.For, c.Mode+" · "+c.Note, c.Amount)
				paid += amt(c.Amount)
			}
		}
		for _, g := range groups {
			var t int64
			for _, x := range g.Rows {
				t += amt(x.Amount)
			}
			g.Total = tax.Money(t)
		}
		collection := nozzle + loading + dues
		out["nozzleSale"], out["cashLoading"], out["duesReceipt"] = tax.Money(nozzle), tax.Money(loading), tax.Money(dues)
		out["collectionTotal"], out["paymentMade"], out["grandTotal"] = tax.Money(collection), tax.Money(paid), tax.Money(collection-paid)
		out["overview"] = groups
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}
