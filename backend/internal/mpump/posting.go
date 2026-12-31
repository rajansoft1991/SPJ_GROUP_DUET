package mpump

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// Moving Pump posting, by the six rules Rajan approved on 31 Dec 2026:
//  1. A Net Sale is invoiced at its billed quantity and billed rate; the unit's stock leaves by the actual
//     litres (the litres apart from the invoice as a stock adjustment at cost), and the actual less billed
//     amount goes to the Invoice Rate Difference account against the summary party.
//  2. A tanker shortage or excess is a stock adjustment at cost: shortage to the shortage (expense)
//     account, excess to the excess (income) account; no person is charged by it.
//  3. A test returned to the unit moves no stock; a flush leaves at cost to the flush (Pump Expenses) account.
//  4. Net Loading as at the Fixed Pump: the oil company credits it the next day less 0.10% TDS, through
//     the fleet card clearing account.
//  5. One shift a day (the branch default).
//  6. The Net Sale is the sale; Sales By MOP and the fleet vouchers only show how its money came in and
//     never make a second sale.
// The vouchers post at shift close (stage 4) through the shared invoice, stock and journal engines; the
// preview here lists them so a shift can be checked before it closes.

var postingAccounts = []struct{ col, field, label string }{
	{"fleet_account_id", "fleetAccountId", "Fleet card clearing"}, {"own_card_account_id", "ownCardAccountId", "Own fleet cards"},
	{"rate_diff_account_id", "rateDiffAccountId", "Invoice Rate Difference"}, {"shortage_account_id", "shortageAccountId", "Tanker shortage (expense)"},
	{"excess_account_id", "excessAccountId", "Tanker excess (income)"}, {"flush_account_id", "flushAccountId", "Pump Expenses (flush)"},
	{"tds_account_id", "tdsAccountId", "TDS receivable (Net Loading)"},
}

// saveAccounts answers PUT /mpump/branches/{branchID}/accounts: the branch's posting accounts, its
// summary party and its cash and bank accounts; a field left out keeps its value.
func (h *Handler) saveAccounts(w http.ResponseWriter, r *http.Request) {
	branch, err := uuid.Parse(chi.URLParam(r, "branchID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	in := map[string]*string{}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	if !q.branchAllowed(ResSetup, authz.Edit, branch) {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	err = h.tx(q, ResSetup, authz.Edit, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM mpump_branches WHERE branch_id = $1)`, branch).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return problem(http.StatusConflict, "branch_not_set", "Save the branch's Moving Pump settings first.")
		}
		f := fieldErrors{}
		set := map[string]*uuid.UUID{}
		for _, a := range postingAccounts {
			v, given := in[a.field]
			if !given {
				continue
			}
			id, ok, err := companyAccount(q, tx, v)
			if err != nil {
				return err
			}
			if !ok {
				f[a.field] = "Choose an account of this company for " + a.label + "."
				continue
			}
			set[a.col] = id
		}
		if len(f) > 0 {
			return f
		}
		for _, a := range []struct{ col, field, label string }{{"cash_account_id", "cashAccountId", "cash"}, {"bank_account_id", "bankAccountId", "bank"}} {
			if v, given := in[a.field]; given {
				id, ok, err := companyAccount(q, tx, v)
				if err != nil {
					return err
				}
				if !ok {
					f[a.field] = "Choose an account of this company for " + a.label + "."
				}
				set[a.col] = id
			}
		}
		if v, given := in["customerId"]; given && v != nil && *v != "" {
			id, err := uuid.Parse(*v)
			ok := false
			if err == nil {
				if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM customers WHERE id = $1 AND company_id = $2 AND is_active)`, id, q.company).Scan(&ok); err != nil {
					return err
				}
			}
			if !ok {
				f["customerId"] = "Choose the summary party, a customer of this company."
			}
			set["customer_id"] = &id
		}
		if len(f) > 0 {
			return f
		}
		for col, id := range set {
			if _, err := tx.Exec(q.ctx, `UPDATE mpump_branches SET `+col+` = $2, updated_by = $3, updated_at = now() WHERE branch_id = $1`, branch, id, q.p.UserID); err != nil {
				return err
			}
		}
		q.audit(tx, "accounts_set", "branch", branch.String(), map[string]any{"accounts": set})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type postLine struct {
	Account   string `json:"account"`
	Debit     string `json:"debit,omitempty"`
	Credit    string `json:"credit,omitempty"`
	Narration string `json:"narration"`
}

type voucher struct {
	Kind    string     `json:"kind"`
	What    string     `json:"what"`
	Qty     string     `json:"qty,omitempty"`
	Amount  string     `json:"amount"`
	Lines   []postLine `json:"lines"`
	Missing []string   `json:"missing"`
}

// postingPreview answers GET /mpump/shifts/{shiftID}/posting-preview: the vouchers the shift posts at
// its close, with any account the branch must still set. Nothing is posted here.
func (h *Handler) postingPreview(w http.ResponseWriter, r *http.Request) {
	shift, err := uuid.Parse(chi.URLParam(r, "shiftID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	q := begin(r)
	var out []voucher
	err = h.tx(q, ResShift, authz.View, func(tx pgx.Tx) error {
		branch, _, _, _, err := shiftOf(q, tx, shift, authz.View, false)
		if err != nil {
			return err
		}
		out, err = preview(q, tx, shift, branch)
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"vouchers": out, "rules": "Approved by Rajan on 31 Dec 2026"})
}

func preview(q *req, tx pgx.Tx, shift, branch uuid.UUID) ([]voucher, error) {
	acc := map[string]*string{}
	var party, cash, bank *string
	cols := []string{}
	for _, a := range postingAccounts {
		cols = append(cols, "(SELECT name FROM accounts WHERE id = b."+a.col+")")
	}
	dest := []any{&party, &cash, &bank}
	vals := make([]*string, len(postingAccounts))
	for i := range vals {
		dest = append(dest, &vals[i])
	}
	if err := tx.QueryRow(q.ctx, `SELECT (SELECT name FROM customers WHERE id = b.customer_id), (SELECT name FROM accounts WHERE id = b.cash_account_id),
		(SELECT name FROM accounts WHERE id = b.bank_account_id), `+strings.Join(cols, ", ")+` FROM mpump_branches b WHERE b.branch_id = $1`, branch).Scan(dest...); err != nil {
		return nil, err
	}
	for i, a := range postingAccounts {
		acc[a.field] = vals[i]
	}
	m := func(n int64) string { return tax.FormatFixed(n, tax.ScaleMoney) }
	out := []voucher{}
	add := func(v voucher, need ...struct {
		name  *string
		label string
	}) {
		for _, n := range need {
			if n.name == nil {
				v.Missing = append(v.Missing, n.label)
			}
		}
		if v.Missing == nil {
			v.Missing = []string{}
		}
		out = append(out, v)
	}
	type nl = struct {
		name  *string
		label string
	}
	name := func(p *string, label string) string {
		if p == nil {
			return "(" + label + ": not set)"
		}
		return *p
	}
	partyName := name(party, "summary party")
	receivable := func(who string) string { return "Receivables: " + who }
	// Rule 1: the Net Sale lines.
	type del struct {
		unit, item, category, customer, employee, vehicle string
		qty, billedQty, amount, billedAmt                 int64
	}
	rows, err := tx.Query(q.ctx, `SELECT u.code, i.name, (l.qty * 1000)::bigint, (l.billed_qty * 1000)::bigint, (l.amount * 100)::bigint, (l.billed_amount * 100)::bigint,
		l.category, COALESCE(c.name, ''), COALESCE(e.code || ' ' || e.name, ''), l.vehicle_no
		FROM mpump_lines l JOIN mpump_units u ON u.id = l.unit_id JOIN items i ON i.id = l.item_id LEFT JOIN customers c ON c.id = l.customer_id LEFT JOIN employees e ON e.id = l.employee_id
		WHERE l.shift_id = $1 AND l.status = 'active' AND l.kind = 'delivery' ORDER BY l.created_at`, shift)
	if err != nil {
		return nil, err
	}
	dels, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (del, error) {
		var x del
		return x, r.Scan(&x.unit, &x.item, &x.qty, &x.billedQty, &x.amount, &x.billedAmt, &x.category, &x.customer, &x.employee, &x.vehicle)
	})
	if err != nil {
		return nil, err
	}
	var rateDiff int64
	for _, d := range dels {
		who := d.customer
		if d.category != "customer" {
			who = partyName
		}
		what := fmt.Sprintf("Net Sale %s, %s, vehicle %s", d.unit, d.item, d.vehicle)
		v := voucher{Kind: "sales_invoice", What: what, Qty: litres(d.billedQty), Amount: m(d.billedAmt),
			Lines: []postLine{{Account: receivable(who), Debit: m(d.billedAmt), Narration: what}, {Account: "Sales: " + d.item, Credit: m(d.billedAmt), Narration: "stock out " + litres(d.billedQty) + " L from " + d.unit}}}
		if d.category != "customer" {
			v.Lines = append(v.Lines, postLine{Account: "Salary advances: " + d.employee, Debit: m(d.billedAmt), Narration: "fuel to staff"}, postLine{Account: receivable(partyName), Credit: m(d.billedAmt), Narration: "fuel to staff"})
		}
		add(v, nl{party, "summary party"})
		if diff := d.qty - d.billedQty; diff != 0 {
			dir := "out"
			if diff < 0 {
				dir, diff = "in", -diff
			}
			add(voucher{Kind: "stock_adjustment", What: fmt.Sprintf("%s litres apart from the invoice, %s", d.unit, d.vehicle), Qty: litres(diff), Amount: "at cost",
				Lines: []postLine{{Account: name(acc["rateDiffAccountId"], "Invoice Rate Difference"), Narration: litres(diff) + " L " + dir + " of " + d.unit + " at cost"}}},
				nl{acc["rateDiffAccountId"], "Invoice Rate Difference"})
		}
		rateDiff += d.amount - d.billedAmt
	}
	if rateDiff != 0 {
		rd := name(acc["rateDiffAccountId"], "Invoice Rate Difference")
		v := voucher{Kind: "journal", What: "Invoice Rate Difference (actual less billed)", Amount: m(rateDiff)}
		if rateDiff > 0 {
			v.Lines = []postLine{{Account: receivable(partyName), Debit: m(rateDiff), Narration: "actual above billed"}, {Account: rd, Credit: m(rateDiff), Narration: "income"}}
		} else {
			v.Lines = []postLine{{Account: rd, Debit: m(-rateDiff), Narration: "expense"}, {Account: receivable(partyName), Credit: m(-rateDiff), Narration: "billed above actual"}}
		}
		add(v, nl{acc["rateDiffAccountId"], "Invoice Rate Difference"}, nl{party, "summary party"})
	}
	// Rules 2 and 3: shortage, excess and flush tests at cost.
	rows, err = tx.Query(q.ctx, `SELECT l.kind, u.code, (l.qty * 1000)::bigint FROM mpump_lines l JOIN mpump_units u ON u.id = l.unit_id
		WHERE l.shift_id = $1 AND l.status = 'active' AND (l.kind IN ('shortage', 'excess') OR l.disposal = 'flush') ORDER BY l.kind, l.created_at`, shift)
	if err != nil {
		return nil, err
	}
	type adj struct {
		kind, unit string
		qty        int64
	}
	adjs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (adj, error) {
		var x adj
		return x, r.Scan(&x.kind, &x.unit, &x.qty)
	})
	if err != nil {
		return nil, err
	}
	for _, a := range adjs {
		key, label, dir := "shortageAccountId", "Tanker shortage (expense)", "out"
		switch a.kind {
		case "excess":
			key, label, dir = "excessAccountId", "Tanker excess (income)", "in"
		case "test":
			key, label = "flushAccountId", "Pump Expenses (flush)"
		}
		add(voucher{Kind: "stock_adjustment", What: map[string]string{"shortage": "Shortage", "excess": "Excess", "test": "Flush test"}[a.kind] + " " + a.unit, Qty: litres(a.qty), Amount: "at cost",
			Lines: []postLine{{Account: name(acc[key], label), Narration: litres(a.qty) + " L " + dir + " of " + a.unit + " at cost"}}}, nl{acc[key], label})
	}
	// Rules 4 and 6: the money vouchers.
	rows, err = tx.Query(q.ctx, `SELECT e.kind, (e.amount * 100)::bigint, COALESCE(m.name, ''), COALESCE(m.source, ''), COALESCE(ma.name, ''), m.kind,
		COALESCE(e.card_name || ' ' || e.card_no, ''), e.category, COALESCE(c.name, ''), COALESCE(em.code || ' ' || em.name, ''), COALESCE(pm.name, ''), pma.name, COALESCE(x.head || ' / ' || x.particular, ''), xa.name
		FROM mpump_entries e LEFT JOIN mpump_mops m ON m.id = e.mop_id LEFT JOIN accounts ma ON ma.id = m.account_id LEFT JOIN customers c ON c.id = e.customer_id
		LEFT JOIN employees em ON em.id = e.employee_id LEFT JOIN mpump_mops pm ON pm.id = e.party_mop_id LEFT JOIN accounts pma ON pma.id = pm.account_id
		LEFT JOIN mpump_expense_items x ON x.id = e.expense_item_id LEFT JOIN accounts xa ON xa.id = x.account_id
		WHERE e.shift_id = $1 AND e.status = 'active' ORDER BY e.kind, e.created_at`, shift)
	if err != nil {
		return nil, err
	}
	type ent struct {
		kind, mop, source, mopAcc, card, customer, employee, partyMop, expense string
		mopKind, category, partyMopAcc, expenseAcc                             *string
		amount                                                                 int64
	}
	ents, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ent, error) {
		var x ent
		return x, r.Scan(&x.kind, &x.amount, &x.mop, &x.source, &x.mopAcc, &x.mopKind, &x.card, &x.category, &x.customer, &x.employee, &x.partyMop, &x.partyMopAcc, &x.expense, &x.expenseAcc)
	})
	if err != nil {
		return nil, err
	}
	modeAcc := func(e ent) (string, nl) {
		if e.mopAcc != "" {
			return e.mopAcc, nl{&e.mopAcc, e.mop}
		}
		k := deref(e.mopKind)
		if k == "cash" {
			return name(cash, "cash account"), nl{cash, "cash account"}
		}
		return name(bank, "bank account"), nl{bank, "bank account for " + e.mop}
	}
	partyOf := func(e ent) string {
		switch deref(e.category) {
		case "customer":
			return receivable(e.customer)
		case "mode":
			return deref(e.partyMopAcc)
		default:
			return "Salary advances: " + e.employee
		}
	}
	fleet, own := acc["fleetAccountId"], acc["ownCardAccountId"]
	for _, e := range ents {
		a := m(e.amount)
		v := voucher{Kind: "receipt", Amount: a}
		var need []nl
		switch e.kind {
		case "mop":
			if e.source == "cash_loading" {
				into, n := modeAcc(ent{mop: e.mop, mopKind: ptr("cash")})
				v.Kind, v.What = "journal", "Cash Loading"
				v.Lines = []postLine{{Account: into, Debit: a, Narration: "money in"}, {Account: name(fleet, "fleet card clearing"), Credit: a, Narration: "oil company takes it next day"}}
				need = append(need, n, nl{fleet, "Fleet card clearing"})
				break
			}
			into, n := modeAcc(e)
			v.What = "Sales By MOP: " + e.mop
			v.Lines = []postLine{{Account: into, Debit: a, Narration: e.mop}, {Account: receivable(partyName), Credit: a, Narration: "how the Net Sale was paid"}}
			need = append(need, n, nl{party, "summary party"})
		case "fleet_customer":
			v.What = "Fleet Sale Customer: " + e.card
			v.Lines = []postLine{{Account: name(fleet, "fleet card clearing"), Debit: a, Narration: e.card}, {Account: receivable(partyName), Credit: a, Narration: "paid by the oil company"}}
			need = append(need, nl{fleet, "Fleet card clearing"}, nl{party, "summary party"})
		case "fleet_own":
			v.Kind, v.What = "journal", "Fleet Sale Own Party: "+e.card
			v.Lines = []postLine{{Account: name(fleet, "fleet card clearing"), Debit: a, Narration: e.card}, {Account: name(own, "own fleet cards"), Credit: a, Narration: "money on own card spent"}}
			need = append(need, nl{fleet, "Fleet card clearing"}, nl{own, "Own fleet cards"})
		case "apna":
			v.Kind, v.What = "journal", "Apna Card Reconcile"
			v.Lines = []postLine{{Account: partyOf(e), Debit: a, Narration: "own-card fuel given out"}, {Account: receivable(partyName), Credit: a, Narration: "settles the Net Sale"}}
			need = append(need, nl{party, "summary party"})
		case "dsm_shortage":
			v.Kind, v.What = "journal", "DSM Shortage: "+e.employee
			v.Lines = []postLine{{Account: "Salary advances: " + e.employee, Debit: a, Narration: "money short"}, {Account: receivable(partyName), Credit: a, Narration: "not collected"}}
			need = append(need, nl{party, "summary party"})
		case "expense":
			v.Kind, v.What = "payment", "Shift Expenses: "+e.expense
			v.Lines = []postLine{{Account: name(e.expenseAcc, "expense account"), Debit: a, Narration: e.expense}, {Account: receivable(partyName), Credit: a, Narration: "paid from the shift's sale"}}
			need = append(need, nl{e.expenseAcc, "account of " + e.expense}, nl{party, "summary party"})
		case "credit_receipt":
			into, n := modeAcc(e)
			v.What = "Credit Receipt by " + e.mop
			v.Lines = []postLine{{Account: into, Debit: a, Narration: e.mop}, {Account: partyOf(e), Credit: a, Narration: "dues received"}}
			need = append(need, n)
		case "payment":
			from, n := modeAcc(e)
			v.Kind, v.What = "payment", "Payment Made by "+e.mop
			v.Lines = []postLine{{Account: partyOf(e), Debit: a, Narration: "paid"}, {Account: from, Credit: a, Narration: e.mop}}
			need = append(need, n)
		case "net_loading":
			tds := e.amount / 1000 // 0.10%
			v.Kind, v.What = "journal", "Net Loading: "+e.card
			v.Lines = []postLine{{Account: name(fleet, "fleet card clearing"), Debit: m(e.amount - tds), Narration: "oil company credits next day"},
				{Account: name(acc["tdsAccountId"], "TDS receivable"), Debit: m(tds), Narration: "0.10% TDS"}, {Account: receivable(partyName), Credit: a, Narration: "settles the Net Sale"}}
			need = append(need, nl{fleet, "Fleet card clearing"}, nl{acc["tdsAccountId"], "TDS receivable (Net Loading)"}, nl{party, "summary party"})
		}
		add(v, need...)
	}
	return out, nil
}

func ptr(s string) *string { return &s }
