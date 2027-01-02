package mpump

import (
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/ledger"
	"spjerp/internal/tax"
)

// The posting plan of a shift, by Rajan's six rules (31 Dec 2026): what the preview lists and what the
// close posts, worked out once from the shift's lines and entries.

// acct is a ledger line's account: a chart account, or a key of the company's books (with the party
// for receivables).
type acct struct {
	id    *uuid.UUID
	key   string
	party *uuid.UUID
	label string
}

func (a acct) set() bool { return a.id != nil || a.key != "" }

type planLine struct {
	acct      acct
	debit     int64
	credit    int64
	narration string
}

type planInvoice struct {
	line              uuid.UUID
	customer          uuid.UUID
	customerName      string
	item              uuid.UUID
	itemName, unit    string
	vehicle           string
	billedQty, rate   int64 // thousandths of a litre; paise a litre
	billedAmt, actual int64 // paise
	total             int64 // the invoice's total, to the rupee
	credit            bool  // owed by the customer after the shift (not the branch's summary party)
}

type planAdj struct {
	kind     string // litres (apart from the invoice), shortage, excess, flush
	source   uuid.UUID
	unit     uuid.UUID
	unitCode string
	item     uuid.UUID
	qty      int64 // thousandths, + into stock, − out of it
	acct     acct
	what     string
}

type planVoucher struct {
	kind, what string
	amount     int64
	lines      []planLine
}

type plan struct {
	invoices []planInvoice
	adjs     []planAdj
	vouchers []planVoucher
	missing  []string
	// summary is the summary party's balance from this shift: zero when every rupee billed to it (cash
	// sales and fuel to staff) is accounted for by Sales By MOP, fleet, Apna Card, DSM Shortage, expenses
	// and Net Loading. A credit customer's Net Sale is billed to the customer and is not part of it.
	summary int64
}

func (p *plan) need(a acct, label string) {
	if a.set() {
		return
	}
	for _, m := range p.missing {
		if m == label {
			return
		}
	}
	p.missing = append(p.missing, label)
}

type branchBooks struct {
	party                                            *uuid.UUID
	partyName                                        string
	cash, bank, fleet, own, rateDiff, short, exc, fl *uuid.UUID
	tds                                              *uuid.UUID
}

func loadBooks(q *req, tx pgx.Tx, branch uuid.UUID) (branchBooks, error) {
	var b branchBooks
	err := tx.QueryRow(q.ctx, `SELECT m.customer_id, COALESCE(c.name, ''), m.cash_account_id, m.bank_account_id, m.fleet_account_id, m.own_card_account_id, m.rate_diff_account_id,
		m.shortage_account_id, m.excess_account_id, m.flush_account_id, m.tds_account_id
		FROM mpump_branches m LEFT JOIN customers c ON c.id = m.customer_id WHERE m.branch_id = $1`, branch).
		Scan(&b.party, &b.partyName, &b.cash, &b.bank, &b.fleet, &b.own, &b.rateDiff, &b.short, &b.exc, &b.fl, &b.tds)
	return b, err
}

func accountNames(q *req, tx pgx.Tx) (map[uuid.UUID]string, error) {
	rows, err := tx.Query(q.ctx, `SELECT id, code || ' ' || name FROM accounts WHERE company_id = $1`, q.company)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]string{}
	for rows.Next() {
		var id uuid.UUID
		var n string
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

func buildPlan(q *req, tx pgx.Tx, shift, branch uuid.UUID) (*plan, error) {
	b, err := loadBooks(q, tx, branch)
	if err != nil {
		return nil, err
	}
	names, err := accountNames(q, tx)
	if err != nil {
		return nil, err
	}
	p := &plan{}
	ac := func(id *uuid.UUID, label string) acct {
		a := acct{id: id, label: label}
		if id != nil {
			a.label = names[*id]
		}
		return a
	}
	summary := acct{key: ledger.KeyReceivables, party: b.party, label: "Receivables: " + b.partyName}
	if b.party == nil {
		summary = acct{label: "summary party"}
	}
	onSummary := func(lines []planLine) {
		for _, l := range lines {
			if l.acct.key == ledger.KeyReceivables && b.party != nil && l.acct.party != nil && *l.acct.party == *b.party {
				p.summary += l.debit - l.credit
			}
		}
	}
	addV := func(kind, what string, amount int64, lines ...planLine) {
		p.vouchers = append(p.vouchers, planVoucher{kind: kind, what: what, amount: amount, lines: lines})
		onSummary(lines)
	}
	// Rule 1: the Net Sale lines.
	rows, err := tx.Query(q.ctx, `SELECT l.id, l.unit_id, u.code, l.item_id, i.name, (l.qty * 1000)::bigint, (l.billed_qty * 1000)::bigint, (l.billed_rate * 100)::bigint,
		(l.amount * 100)::bigint, (l.billed_amount * 100)::bigint, l.category, l.customer_id, COALESCE(c.name, ''), COALESCE(e.code || ' ' || e.name, ''), l.vehicle_no
		FROM mpump_lines l JOIN mpump_units u ON u.id = l.unit_id JOIN items i ON i.id = l.item_id LEFT JOIN customers c ON c.id = l.customer_id LEFT JOIN employees e ON e.id = l.employee_id
		WHERE l.shift_id = $1 AND l.status = 'active' AND l.kind = 'delivery' ORDER BY l.created_at, l.id`, shift)
	if err != nil {
		return nil, err
	}
	type del struct {
		id, unit, item                          uuid.UUID
		unitCode, itemName, category            string
		customer                                *uuid.UUID
		customerName, employee, vehicle         string
		qty, billedQty, rate, amount, billedAmt int64
	}
	dels, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (del, error) {
		var x del
		return x, r.Scan(&x.id, &x.unit, &x.unitCode, &x.item, &x.itemName, &x.qty, &x.billedQty, &x.rate, &x.amount, &x.billedAmt, &x.category, &x.customer, &x.customerName, &x.employee, &x.vehicle)
	})
	if err != nil {
		return nil, err
	}
	var rateDiff int64
	for _, d := range dels {
		inv := planInvoice{line: d.id, item: d.item, itemName: d.itemName, unit: d.unitCode, vehicle: d.vehicle, billedQty: d.billedQty, rate: d.rate, billedAmt: d.billedAmt, actual: d.amount}
		if d.category == "customer" {
			inv.customer, inv.customerName = *d.customer, d.customerName
			inv.credit = b.party == nil || *d.customer != *b.party
		} else if b.party != nil {
			inv.customer, inv.customerName = *b.party, b.partyName
		} else {
			p.need(acct{}, "summary party")
		}
		// The invoice's total is to the rupee (Common's INR rule); its round off is the invoice's own.
		inv.total = tax.ComputeTotals([]tax.Line{{Taxable: d.billedAmt, Total: d.billedAmt}}).Total
		p.invoices = append(p.invoices, inv)
		if inv.customer != uuid.Nil && b.party != nil && inv.customer == *b.party {
			p.summary += inv.total
		}
		if d.category != "customer" { // fuel to staff: billed to the summary party, owed by the person
			what := "Fuel to " + d.employee + ", vehicle " + d.vehicle
			addV("journal", what, inv.total, planLine{acct: acct{key: ledger.KeySalaryAdvances, label: "Salary advances: " + d.employee}, debit: inv.total, narration: what},
				planLine{acct: summary, credit: inv.total, narration: what})
			p.need(summary, "summary party")
		}
		if diff := d.qty - d.billedQty; diff != 0 {
			a := ac(b.rateDiff, "Invoice Rate Difference")
			p.need(a, "Invoice Rate Difference")
			p.adjs = append(p.adjs, planAdj{kind: "litres", source: d.id, unit: d.unit, unitCode: d.unitCode, item: d.item, qty: -diff, acct: a,
				what: fmt.Sprintf("%s litres apart from the invoice, vehicle %s", d.unitCode, d.vehicle)})
		}
		rateDiff += d.amount - d.billedAmt
	}
	// The sale stands at its actual amount (Amount As Company): the billed amount's difference from it
	// moves between Sales and Invoice Rate Difference; the invoices' own round off stays theirs.
	if rateDiff != 0 {
		rd := ac(b.rateDiff, "Invoice Rate Difference")
		p.need(rd, "Invoice Rate Difference")
		sales := acct{key: ledger.KeySalesGoods, label: "Sales"}
		what := "Invoice Rate Difference (actual less billed)"
		if rateDiff > 0 { // billed below actual: an expense, and Sales up to the actual amount
			addV("journal", what, rateDiff, planLine{acct: rd, debit: rateDiff, narration: "billed below actual"}, planLine{acct: sales, credit: rateDiff, narration: "sale at actual amount"})
		} else { // billed above actual: an income, and Sales down to the actual amount
			addV("journal", what, -rateDiff, planLine{acct: sales, debit: -rateDiff, narration: "sale at actual amount"}, planLine{acct: rd, credit: -rateDiff, narration: "billed above actual"})
		}
	}
	// Rules 2 and 3: shortage, excess and flush tests at cost.
	rows, err = tx.Query(q.ctx, `SELECT l.id, l.kind, l.unit_id, u.code, l.item_id, (l.qty * 1000)::bigint FROM mpump_lines l JOIN mpump_units u ON u.id = l.unit_id
		WHERE l.shift_id = $1 AND l.status = 'active' AND (l.kind IN ('shortage', 'excess') OR l.disposal = 'flush') ORDER BY l.kind, l.created_at, l.id`, shift)
	if err != nil {
		return nil, err
	}
	type adj struct {
		id, unit, item uuid.UUID
		kind, code     string
		qty            int64
	}
	adjs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (adj, error) {
		var x adj
		return x, r.Scan(&x.id, &x.kind, &x.unit, &x.code, &x.item, &x.qty)
	})
	if err != nil {
		return nil, err
	}
	for _, a := range adjs {
		x := planAdj{source: a.id, unit: a.unit, unitCode: a.code, item: a.item}
		switch a.kind {
		case "shortage":
			x.kind, x.qty, x.acct, x.what = "shortage", -a.qty, ac(b.short, "Tanker shortage (expense)"), "Shortage "+a.code
		case "excess":
			x.kind, x.qty, x.acct, x.what = "excess", a.qty, ac(b.exc, "Tanker excess (income)"), "Excess "+a.code
		default:
			x.kind, x.qty, x.acct, x.what = "flush", -a.qty, ac(b.fl, "Pump Expenses (flush)"), "Flush test "+a.code
		}
		p.need(x.acct, map[string]string{"shortage": "Tanker shortage (expense)", "excess": "Tanker excess (income)", "flush": "Pump Expenses (flush)"}[x.kind])
		p.adjs = append(p.adjs, x)
	}
	// Rules 4 and 6: the money vouchers.
	rows, err = tx.Query(q.ctx, `SELECT e.kind, (e.amount * 100)::bigint, COALESCE(m.name, ''), COALESCE(m.source, ''), m.account_id, COALESCE(m.kind, ''),
		COALESCE(e.card_name || ' ' || e.card_no, ''), COALESCE(e.category, ''), e.customer_id, COALESCE(c.name, ''), COALESCE(em.code || ' ' || em.name, ''),
		COALESCE(pm.name, ''), pm.account_id, COALESCE(pm.kind, ''), COALESCE(x.head || ' / ' || x.particular, ''), x.account_id
		FROM mpump_entries e LEFT JOIN mpump_mops m ON m.id = e.mop_id LEFT JOIN customers c ON c.id = e.customer_id
		LEFT JOIN employees em ON em.id = e.employee_id LEFT JOIN mpump_mops pm ON pm.id = e.party_mop_id
		LEFT JOIN mpump_expense_items x ON x.id = e.expense_item_id
		WHERE e.shift_id = $1 AND e.status = 'active' ORDER BY e.kind, e.created_at, e.id`, shift)
	if err != nil {
		return nil, err
	}
	type ent struct {
		kind, mop, source, mopKind, card, category, customerName, employee, partyMop, partyMopKind, expense string
		mopAcc, customer, partyMopAcc, expenseAcc                                                           *uuid.UUID
		amount                                                                                              int64
	}
	ents, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ent, error) {
		var x ent
		return x, r.Scan(&x.kind, &x.amount, &x.mop, &x.source, &x.mopAcc, &x.mopKind, &x.card, &x.category, &x.customer, &x.customerName, &x.employee,
			&x.partyMop, &x.partyMopAcc, &x.partyMopKind, &x.expense, &x.expenseAcc)
	})
	if err != nil {
		return nil, err
	}
	mode := func(own *uuid.UUID, kind, name string) acct {
		if own != nil {
			return ac(own, name)
		}
		if kind == "cash" {
			return ac(b.cash, "cash account")
		}
		return ac(b.bank, "bank account")
	}
	partyOf := func(e ent) acct {
		switch e.category {
		case "customer":
			return acct{key: ledger.KeyReceivables, party: e.customer, label: "Receivables: " + e.customerName}
		case "mode":
			return mode(e.partyMopAcc, e.partyMopKind, e.partyMop)
		default:
			return acct{key: ledger.KeySalaryAdvances, label: "Salary advances: " + e.employee}
		}
	}
	fleet, own, tds := ac(b.fleet, "Fleet card clearing"), ac(b.own, "Own fleet cards"), ac(b.tds, "TDS receivable (Net Loading)")
	for _, e := range ents {
		a := e.amount
		switch e.kind {
		case "mop":
			if e.source == "cash_loading" {
				into := mode(e.mopAcc, "cash", e.mop)
				p.need(into, "cash account")
				p.need(fleet, "Fleet card clearing")
				addV("journal", "Cash Loading", a, planLine{acct: into, debit: a, narration: "Cash Loading received"}, planLine{acct: fleet, credit: a, narration: "oil company takes it next day"})
				continue
			}
			into := mode(e.mopAcc, e.mopKind, e.mop)
			p.need(into, map[bool]string{true: "cash account", false: "bank account"}[e.mopKind == "cash"])
			p.need(summary, "summary party")
			addV("receipt", "Sales By MOP: "+e.mop, a, planLine{acct: into, debit: a, narration: e.mop}, planLine{acct: summary, credit: a, narration: "how the Net Sale was paid: " + e.mop})
		case "fleet_customer":
			p.need(fleet, "Fleet card clearing")
			p.need(summary, "summary party")
			addV("receipt", "Fleet Sale Customer: "+e.card, a, planLine{acct: fleet, debit: a, narration: e.card}, planLine{acct: summary, credit: a, narration: "paid by the oil company: " + e.card})
		case "fleet_own":
			p.need(fleet, "Fleet card clearing")
			p.need(own, "Own fleet cards")
			addV("journal", "Fleet Sale Own Party: "+e.card, a, planLine{acct: fleet, debit: a, narration: e.card}, planLine{acct: own, credit: a, narration: "money on own card spent: " + e.card})
		case "apna":
			pa := partyOf(e)
			p.need(pa, "account of the Apna Card mode")
			p.need(summary, "summary party")
			addV("journal", "Apna Card Reconcile", a, planLine{acct: pa, debit: a, narration: "own-card fuel given out"}, planLine{acct: summary, credit: a, narration: "Apna Card Reconcile"})
		case "dsm_shortage":
			p.need(summary, "summary party")
			addV("journal", "DSM Shortage: "+e.employee, a, planLine{acct: acct{key: ledger.KeySalaryAdvances, label: "Salary advances: " + e.employee}, debit: a, narration: "money short: " + e.employee},
				planLine{acct: summary, credit: a, narration: "DSM Shortage"})
		case "expense":
			x := ac(e.expenseAcc, "account of "+e.expense)
			p.need(x, "account of "+e.expense)
			p.need(summary, "summary party")
			addV("payment", "Shift Expenses: "+e.expense, a, planLine{acct: x, debit: a, narration: e.expense}, planLine{acct: summary, credit: a, narration: "paid from the shift's sale: " + e.expense})
		case "credit_receipt":
			into := mode(e.mopAcc, e.mopKind, e.mop)
			p.need(into, map[bool]string{true: "cash account", false: "bank account"}[e.mopKind == "cash"])
			addV("receipt", "Credit Receipt by "+e.mop, a, planLine{acct: into, debit: a, narration: e.mop}, planLine{acct: partyOf(e), credit: a, narration: "dues received"})
		case "payment":
			from := mode(e.mopAcc, e.mopKind, e.mop)
			p.need(from, map[bool]string{true: "cash account", false: "bank account"}[e.mopKind == "cash"])
			addV("payment", "Payment Made by "+e.mop, a, planLine{acct: partyOf(e), debit: a, narration: "paid"}, planLine{acct: from, credit: a, narration: e.mop})
		case "net_loading":
			t := e.amount / 1000 // 0.10% TDS, to the paisa below
			p.need(fleet, "Fleet card clearing")
			p.need(tds, "TDS receivable (Net Loading)")
			p.need(summary, "summary party")
			lines := []planLine{{acct: fleet, debit: a - t, narration: "oil company credits next day: " + e.card}}
			if t > 0 {
				lines = append(lines, planLine{acct: tds, debit: t, narration: "0.10% TDS"})
			}
			lines = append(lines, planLine{acct: summary, credit: a, narration: "Net Loading " + e.card})
			addV("journal", "Net Loading: "+e.card, a, lines...)
		}
	}
	return p, nil
}

// journalLines turns the plan's vouchers into ledger lines of the branch.
func (p *plan) journalLines(branch uuid.UUID) []ledger.JournalLine {
	var out []ledger.JournalLine
	for _, v := range p.vouchers {
		for _, l := range v.lines {
			j := ledger.JournalLine{Branch: branch, Debit: l.debit, Credit: l.credit, Narration: trimTo(v.what+": "+l.narration, 250)}
			if l.acct.id != nil {
				j.Account = *l.acct.id
			} else {
				j.Key = l.acct.key
				if l.acct.key == ledger.KeyReceivables {
					j.PartyType, j.PartyID = "customer", l.acct.party
				}
			}
			out = append(out, j)
		}
	}
	return out
}

// view renders the plan for the preview.
func (p *plan) view() []voucher {
	m := func(n int64) string { return tax.FormatFixed(n, tax.ScaleMoney) }
	out := []voucher{}
	label := func(a acct, fallback string) string {
		if !a.set() {
			return "(" + fallback + ": not set)"
		}
		return a.label
	}
	for _, i := range p.invoices {
		what := fmt.Sprintf("Net Sale %s, %s, vehicle %s", i.unit, i.itemName, i.vehicle)
		v := voucher{Kind: "sales_invoice", What: what, Qty: litres(i.billedQty), Amount: m(i.total), Missing: []string{},
			Lines: []postLine{{Account: "Receivables: " + i.customerName, Debit: m(i.total), Narration: what},
				{Account: "Sales: " + i.itemName, Credit: m(i.billedAmt), Narration: "stock out " + litres(i.billedQty) + " L from " + i.unit}}}
		if i.total != i.billedAmt {
			v.Lines = append(v.Lines, postLine{Account: "Round off", Credit: m(i.total - i.billedAmt), Narration: "to the rupee"})
		}
		if i.customer == uuid.Nil {
			v.Missing = append(v.Missing, "summary party")
		}
		out = append(out, v)
	}
	for _, a := range p.adjs {
		dir, q := "in", a.qty
		if q < 0 {
			dir, q = "out", -q
		}
		v := voucher{Kind: "stock_adjustment", What: a.what, Qty: litres(q), Amount: "at cost", Missing: []string{},
			Lines: []postLine{{Account: label(a.acct, a.kind), Narration: litres(q) + " L " + dir + " of " + a.unitCode + " at cost"}}}
		if !a.acct.set() {
			v.Missing = append(v.Missing, a.acct.label)
		}
		out = append(out, v)
	}
	for _, v := range p.vouchers {
		x := voucher{Kind: v.kind, What: v.what, Amount: m(v.amount), Missing: []string{}}
		for _, l := range v.lines {
			pl := postLine{Account: label(l.acct, l.acct.label), Narration: l.narration}
			if l.debit != 0 {
				pl.Debit = m(l.debit)
			}
			if l.credit != 0 {
				pl.Credit = m(l.credit)
			}
			if !l.acct.set() {
				x.Missing = append(x.Missing, l.acct.label)
			}
			x.Lines = append(x.Lines, pl)
		}
		out = append(out, x)
	}
	return out
}

func trimTo(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
