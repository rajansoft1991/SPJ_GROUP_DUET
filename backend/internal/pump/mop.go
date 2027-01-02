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
	Source    *string `json:"source"`  // an allocation mode: the screen its amount comes from
	Receipt   bool    `json:"receipt"` // may take a receipt (Credit Receipt, Cash Loading, Net Loading)
	Payment   bool    `json:"payment"` // may make a payment (Payment Made)
	Class     string  `json:"class"`   // tender, allocation or adjustment
}

// Transaction mode kinds (Correction Mode rework, 31 Dec 2026): the tender kinds money is received
// by; adjustment, a difference posted to an income or expense account (Rounding Off, Reliance System
// Invoice Difference, Meter Variance, Fueling In DG, Inv. Rate Difference); allocation, a share of the
// nozzle value that its own screen holds (Credit Sales Party, Fleet Sale Customer, Fleet Sale Own
// Party, DSM Shortage, Pump Expenses, Expenses/Payment Payable, Cash Loading).
var mopKinds = map[string]string{"cash": "Cash", "upi": "UPI", "card": "Card", "fleet": "Fleet card", "account": "Account",
	"adjustment": "Adjustment", "allocation": "Allocation"}

var mopSources = map[string]string{"credit": "Credit Customer", "fleet_customer": "Fleet Sale Customer", "fleet_own": "Fleet Sale Own Party",
	"shortage": "DSM Shortage", "expense": "Shift Expenses", "payable": "Payment Made", "cash_loading": "Cash Loading"}

func mopClass(kind string) string {
	switch kind {
	case "adjustment", "allocation":
		return kind
	}
	return "tender"
}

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
		rows, err := tx.Query(q.ctx, `SELECT m.id::text, m.name, m.kind, m.account_id::text, a.code || ' ' || a.name, m.active, m.source, m.receipt, m.payment
			FROM pump_mops m LEFT JOIN accounts a ON a.id = m.account_id WHERE m.branch_id = $1 ORDER BY m.sort, m.name`, branch)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (mopRow, error) {
			var x mopRow
			err := r.Scan(&x.ID, &x.Name, &x.Kind, &x.AccountID, &x.Account, &x.Active, &x.Source, &x.Receipt, &x.Payment)
			x.Class = mopClass(x.Kind)
			return x, err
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
			Source    string `json:"source"`
			Receipt   *bool  `json:"receipt"`
			Payment   *bool  `json:"payment"`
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
				f[key] = "Choose cash, UPI, card, fleet card, account, adjustment or allocation."
				continue
			}
			var src *string
			if m.Kind == "allocation" {
				if _, ok := mopSources[m.Source]; !ok {
					f[key] = "An allocation mode names the screen its amount comes from: Credit Customer, Fleet Sale Customer, Fleet Sale Own Party, DSM Shortage, Shift Expenses, Payment Made or Cash Loading."
					continue
				}
				s := m.Source
				src = &s
			}
			var acc *uuid.UUID
			if s := strings.TrimSpace(m.AccountID); s != "" && m.Kind != "allocation" {
				a, err := uuid.Parse(s)
				if err != nil {
					f[key] = "Choose an account of this company."
					continue
				}
				// A tender is received into a cash, bank or clearing account; an adjustment goes to an
				// income or expense account.
				cond := `group_code = 'cash_bank' AND (owner_branch_id IS NULL OR owner_branch_id = $3)`
				msg := "Choose an active cash, bank or clearing account that this branch may use; a MOP posts as a receipt into it."
				if m.Kind == "adjustment" {
					cond, msg = `nature IN ('income', 'expense') AND $3::uuid IS NOT NULL`, "Choose an active income or expense account for this adjustment."
				}
				var ok bool
				if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM accounts WHERE id = $1 AND company_id = $2 AND is_active AND `+cond+`)`, a, q.company, branch).Scan(&ok); err != nil {
					return err
				}
				if !ok {
					f[key] = msg
					continue
				}
				acc = &a
			}
			if (m.Kind == "account" || m.Kind == "adjustment") && acc == nil {
				f[key] = "An " + strings.ToLower(mopKinds[m.Kind]) + " mode names the account it posts to."
				continue
			}
			tender := mopClass(m.Kind) == "tender"
			receipt := tender && (m.Receipt == nil || *m.Receipt)
			payment := tender && m.Payment != nil && *m.Payment && m.Kind != "fleet" && m.Kind != "card"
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
				if err := tx.QueryRow(q.ctx, `SELECT kind, (EXISTS (SELECT 1 FROM pump_tenders WHERE mop_id = $1) OR EXISTS (SELECT 1 FROM pump_adjustments WHERE mop_id = $1) OR EXISTS (SELECT 1 FROM pump_cash_lines WHERE mop_id = $1) OR EXISTS (SELECT 1 FROM pump_fleet_lines WHERE mop_id = $1)) FROM pump_mops WHERE id = $1 AND branch_id = $2`, id, branch).Scan(&kind, &used); err != nil {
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
				if _, err := tx.Exec(q.ctx, `UPDATE pump_mops SET name = $2, kind = $3, account_id = $4, active = $5, sort = $6, updated_by = $7, updated_at = now(),
					source = $8, receipt = $9, payment = $10 WHERE id = $1`,
					id, name, m.Kind, acc, active, i, q.p.UserID, src, receipt, payment); err != nil {
					return err
				}
				kept = append(kept, id)
				continue
			}
			var taken bool
			if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM pump_mops WHERE branch_id = $1 AND lower(btrim(name)) = lower($2))`, branch, name).Scan(&taken); err != nil {
				return err
			}
			if taken {
				f[key] = "This branch already has a MOP of this name."
				continue
			}
			var id uuid.UUID
			if err := tx.QueryRow(q.ctx, `INSERT INTO pump_mops (company_id, branch_id, name, kind, account_id, active, sort, updated_by, source, receipt, payment)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) RETURNING id`,
				q.company, branch, name, m.Kind, acc, active, i, q.p.UserID, src, receipt, payment).Scan(&id); err != nil {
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
		t := shiftTotals(v)
		nozzle := t.nozzle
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
			case "own":
				add(fleetOwn, card, fmt.Sprintf("%s L at ₹%s · challan %s", str(l.Litres), str(l.Rate), str(l.ChallanNo)), l.Amount)
			case "reconcile":
				add(rec, str(l.Particular), fmt.Sprintf("%s L at ₹%s", str(l.Litres), str(l.Rate)), l.Amount)
			case "netload":
				d := "Net Loading"
				if l.Source != nil {
					s := v.FleetLines[*l.Source]
					d = fmt.Sprintf("fleet sale ₹%s, challan %s; %s", s.Amount, str(s.ChallanNo), str(l.Mop))
				}
				add(net, card, d, l.Amount)
			case "loading":
				loading += amt(l.Amount)
			}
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
		loading, dues, paid = t.loading, t.dues, t.paid
		collection := nozzle + loading + dues
		out["nozzleSale"], out["cashLoading"], out["duesReceipt"] = tax.Money(nozzle), tax.Money(loading), tax.Money(dues)
		out["collectionTotal"], out["paymentMade"], out["grandTotal"] = tax.Money(collection), tax.Money(paid), tax.Money(collection-paid)
		out["overview"] = groups
		// Shift Final Reconciliation (Correction Mode rework): read-only. Product and nozzle totals,
		// the nozzle value split by transaction mode, cash against non-cash, the oil company's figure
		// against the calculated one, what still stops the close, the posted vouchers and the
		// correction history. The ten groups above are shown, never summed blindly into one figure.
		type productRow struct {
			Item, Litres, Amount, CompanyAmount, Difference string
		}
		type nozzleRow struct {
			Nozzle, Item, Dispensed, Testing, NetSale, Amount string
			CompanyAmount, Difference                         *string
		}
		prods := map[string]*[4]int64{}
		order := []string{}
		nozzles := []nozzleRow{}
		var company int64
		for _, rd := range v.Readings {
			if _, ok := prods[rd.Item]; !ok {
				prods[rd.Item] = &[4]int64{}
				order = append(order, rd.Item)
			}
			l, _ := tax.ParseFixed(rd.NetSale, tax.ScaleQty)
			a := amt(rd.Amount)
			c := a
			if rd.CompanyAmount != nil {
				c = amt(*rd.CompanyAmount)
			}
			p := prods[rd.Item]
			p[0], p[1], p[2] = p[0]+l, p[1]+a, p[2]+c
			company += c
			nozzles = append(nozzles, nozzleRow{rd.Nozzle, rd.Item, rd.Dispensed, rd.Testing, rd.NetSale, rd.Amount, rd.CompanyAmount, rd.Difference})
		}
		products := []productRow{}
		for _, it := range order {
			p := prods[it]
			products = append(products, productRow{it, tax.FormatFixed(p[0], tax.ScaleQty), tax.Money(p[1]), tax.Money(p[2]), signedMoney(p[1] - p[2])})
		}
		// Cash against non-cash: what reaches the drawer (cash tenders, cash Cash Loading and receipts,
		// cash given for own-card fuel) against everything settled otherwise.
		var cashIn, nonCash int64
		for _, t := range v.Tenders {
			if t.Mode == "cash" {
				cashIn += amt(t.Amount)
			} else {
				nonCash += amt(t.Amount)
			}
		}
		for _, sl := range v.Slips {
			nonCash += amt(sl.Amount)
		}
		for _, l := range v.FleetLines {
			switch {
			case l.Kind == "fleet" || l.Kind == "own":
				nonCash += amt(l.Amount)
			case (l.Kind == "loading" || l.Kind == "reconcile") && l.Mode != nil && *l.Mode == "cash":
				cashIn += amt(l.Amount)
			}
		}
		out["state"], out["correctionRound"], out["status"] = v.State, v.Round, v.Status
		out["products"], out["nozzles"] = products, nozzles
		out["companyAmount"], out["companyDifference"] = tax.Money(company), signedMoney(nozzle-company)
		out["cashCollected"], out["nonCash"] = tax.Money(cashIn), tax.Money(nonCash)
		out["expectedCash"], out["countedCash"] = v.Check.ExpectedCash, v.CountedCash
		out["problems"] = v.Check.Problems
		if v.Check.Problems == nil {
			out["problems"] = []string{}
		}
		// A shift needing recovery neither closes nor recloses here or on Shift Update, and both show
		// the same reason (FPR-12); v.Recovery comes from the one rule in recovery.go.
		out["recovery"] = v.Recovery
		out["canClose"] = v.editable() && v.Recovery == nil && len(v.Check.Problems) == 0
		out["version"] = v.Version
		out["declared"], out["corrections"] = v.Declared, v.Corrections
		snap, err := shiftSnapshot(q, tx, id)
		if err != nil {
			return err
		}
		out["vouchers"] = map[string]any{"receipts": snap["receipts"], "invoices": snap["invoices"], "journals": snap["journals"]}
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// totals are a shift's four totals as Shift Details shows them: the nozzle sale, Cash Loading, dues
// received (Credit Receipt) and payments made.
type totals struct{ nozzle, loading, dues, paid int64 }

func shiftTotals(v shiftView) totals {
	amt := func(s string) int64 {
		n, _ := tax.ParseFixed(strings.TrimPrefix(s, "-"), 2)
		if strings.HasPrefix(s, "-") {
			return -n
		}
		return n
	}
	var t totals
	for _, rd := range v.Readings {
		t.nozzle += amt(rd.Amount)
	}
	for _, l := range v.FleetLines {
		if l.Kind == "loading" {
			t.loading += amt(l.Amount)
		}
	}
	for _, c := range v.CashLines {
		switch c.Kind {
		case "collection":
			t.dues += amt(c.Amount)
		case "party_payment", "employee_payment", "transfer_out", "return":
			t.paid += amt(c.Amount)
		}
	}
	return t
}
