package handling

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/ledger"
	"spjerp/internal/tax"
)

// The remaining H&T flows (Rajan, 29 Dec 2026): warehouse billing, shortage claims and gang weekly
// settlement. Own-truck trip costs are rake expenses linked to a load (rakework.go addJobExpense).

// ---------- Warehouse billing ----------

// whKinds are the two warehouse services, each billed on its own invoice.
var whKinds = []string{"wh_loading", "wh_transport"}

var whKindName = map[string]string{"wh_loading": "warehouse loading", "wh_transport": "warehouse-to-party transport"}

// whContract is a contract's rate for one warehouse service.
type whContract struct {
	id, service       uuid.UUID
	code, name, basis string
	rate              int64
	validFrom         time.Time
	validTo           *time.Time
	exempt, rcm       bool
	wo                *string
}

// whIssue is one delivery out of a warehouse still to bill for a service.
type whIssue struct {
	id      uuid.UUID
	day     time.Time
	truck   string
	qty     int64 // x1000
	bags    *int
	km10    *int64
	loading bool
	carried bool
}

// whLine is one line of a warehouse bill: the deliveries of one contract at one rate.
type whLine struct {
	c      whContract
	qty    int64 // what the basis counts, x1000
	amount int64
	issues []uuid.UUID
}

// whPlan is what a warehouse bill of one kind would hold, and what it leaves out and why.
type whPlan struct {
	kind    string
	lines   []*whLine
	amount  int64
	issues  []uuid.UUID
	skipped []string
}

// planWarehouse works out the warehouse bills of a vendor's deliveries in a period: each delivery not
// yet billed for a service we did on it, at the rate of the vendor's contract in force on its day.
// lock: the deliveries are locked for billing.
func planWarehouse(q *req, tx pgx.Tx, branch, vendor uuid.UUID, from, to time.Time, lock bool) (map[string]*whPlan, error) {
	plans := map[string]*whPlan{}
	for _, k := range whKinds {
		plans[k] = &whPlan{kind: k}
	}
	sql := `SELECT g.id, g.issue_date, g.truck_no, (g.quantity * 1000)::bigint, g.bags, (g.km * 10)::bigint,
		g.wh_loading AND g.loading_bill_id IS NULL, g.wh_transport AND g.transport_bill_id IS NULL
		FROM handling_godown_issues g
		WHERE g.branch_id = $1 AND g.customer_id = $2 AND g.issue_date BETWEEN $3 AND $4 AND g.cancelled_at IS NULL
		  AND ((g.wh_loading AND g.loading_bill_id IS NULL) OR (g.wh_transport AND g.transport_bill_id IS NULL))
		ORDER BY g.issue_date, g.created_at`
	if lock {
		sql += ` FOR UPDATE OF g`
	}
	rows, err := tx.Query(q.ctx, sql, branch, vendor, from, to)
	if err != nil {
		return nil, err
	}
	issues, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (whIssue, error) {
		var x whIssue
		return x, r.Scan(&x.id, &x.day, &x.truck, &x.qty, &x.bags, &x.km10, &x.loading, &x.carried)
	})
	if err != nil {
		return nil, err
	}
	rows, err = tx.Query(q.ctx, `SELECT hc.id, s.id, hc.code, s.name, s.kind, r.basis, (r.client_rate * 100)::bigint, hc.valid_from, hc.valid_to,
		CASE WHEN s.kind = 'wh_loading' THEN hc.handling_exempt ELSE hc.transport_exempt END, s.kind = 'wh_transport' AND hc.transport_gst = 'rcm', hc.work_order_no
		FROM handling_contracts hc JOIN handling_contract_rates r ON r.contract_id = hc.id JOIN handling_services s ON s.id = r.service_id AND s.kind IN ('wh_loading', 'wh_transport')
		WHERE hc.branch_id = $1 AND hc.customer_id = $2 AND hc.valid_from <= $4 AND (hc.valid_to IS NULL OR hc.valid_to >= $3)
		ORDER BY hc.is_active DESC, hc.valid_from DESC`, branch, vendor, from, to)
	if err != nil {
		return nil, err
	}
	contracts := map[string][]whContract{}
	for rows.Next() {
		var c whContract
		var kind string
		if err := rows.Scan(&c.id, &c.service, &c.code, &c.name, &kind, &c.basis, &c.rate, &c.validFrom, &c.validTo, &c.exempt, &c.rcm, &c.wo); err != nil {
			rows.Close()
			return nil, err
		}
		contracts[kind] = append(contracts[kind], c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, g := range issues {
		for _, kind := range whKinds {
			if (kind == "wh_loading" && !g.loading) || (kind == "wh_transport" && !g.carried) {
				continue
			}
			p := plans[kind]
			label := g.day.Format("02/01/2006") + " truck " + g.truck
			var pick *whContract
			for i, c := range contracts[kind] {
				if !c.validFrom.After(g.day) && (c.validTo == nil || !c.validTo.Before(g.day)) {
					pick = &contracts[kind][i]
					break
				}
			}
			if pick == nil {
				p.skipped = append(p.skipped, label+": the contract of that day has no "+whKindName[kind]+" rate, so it is not billed.")
				continue
			}
			var n int64
			switch pick.basis {
			case "MT":
				n = g.qty
			case "BAG":
				if g.bags == nil {
					p.skipped = append(p.skipped, label+": the contract bills "+whKindName[kind]+" a bag; the delivery has no bags.")
					continue
				}
				n = int64(*g.bags) * 1000
			case "MTKM":
				if g.km10 == nil {
					p.skipped = append(p.skipped, label+": no km given for the transport.")
					continue
				}
				n = tax.MulDiv(g.qty, *g.km10, 1, 10)
			case "TRIP":
				n = 1000
			}
			var line *whLine
			for _, l := range p.lines {
				if l.c.id == pick.id && l.c.service == pick.service {
					line = l
				}
			}
			if line == nil {
				line = &whLine{c: *pick}
				p.lines = append(p.lines, line)
			}
			line.qty += n
			line.issues = append(line.issues, g.id)
			p.issues = append(p.issues, g.id)
		}
	}
	for _, p := range plans {
		for _, l := range p.lines {
			l.amount = tax.MulDiv(l.qty, l.c.rate, 1, 1000)
			p.amount += l.amount
		}
	}
	return plans, nil
}

type whPlanOut struct {
	Kind       string     `json:"kind"`
	Name       string     `json:"name"`
	Lines      []billLine `json:"lines"`
	Deliveries int        `json:"deliveries"`
	Amount     string     `json:"amount"`
	Skipped    []string   `json:"skipped"`
	InvoiceID  *uuid.UUID `json:"invoiceId,omitempty"`
	InvoiceNo  string     `json:"invoiceNo,omitempty"`
	Total      string     `json:"total,omitempty"`
}

func (p *whPlan) out() whPlanOut {
	o := whPlanOut{Kind: p.kind, Name: whKindName[p.kind], Deliveries: len(p.issues), Amount: tax.Money(p.amount), Skipped: p.skipped, Lines: []billLine{}}
	if o.Skipped == nil {
		o.Skipped = []string{}
	}
	for _, l := range p.lines {
		o.Lines = append(o.Lines, l.bill(p.kind))
	}
	return o
}

func (l *whLine) bill(kind string) billLine {
	return billLine{Kind: kind, Service: l.c.name + " (" + l.c.code + ")", Basis: l.c.basis, Quantity: q3(l.qty), Rate: tax.Money(l.c.rate), Amount: tax.Money(l.amount),
		RCM: l.c.rcm, Exempt: l.c.exempt, svc: l.c.service, rate: l.c.rate}
}

// warehousePreview shows the warehouse bills a vendor's deliveries in a period would make.
func (h *Handler) warehousePreview(w http.ResponseWriter, r *http.Request) {
	qs := r.URL.Query()
	branch, vendor, from, to, f := storageArgs(qs.Get("branch"), qs.Get("customer"), qs.Get("from"), qs.Get("to"))
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	var out []whPlanOut
	err := h.tx(q, ResBill, authz.View, func(tx pgx.Tx) error {
		if !q.branchAllowed(ResBill, authz.View, branch) {
			return errNoAccess
		}
		plans, err := planWarehouse(q, tx, branch, vendor, from, to, false)
		if err != nil {
			return err
		}
		for _, k := range whKinds {
			out = append(out, plans[k].out())
		}
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"bills": out})
}

// billWarehouse makes the warehouse bills of a vendor's deliveries in a period: one GST invoice for
// warehouse loading and another for warehouse-to-party transport, each line at the contract rate of
// the delivery's day. Each delivery is marked with its bill, so a second run finds it billed.
func (h *Handler) billWarehouse(w http.ResponseWriter, r *http.Request) {
	var in struct{ BranchID, CustomerID, From, To string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	branch, vendor, from, to, f := storageArgs(in.BranchID, in.CustomerID, in.From, in.To)
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	var out []whPlanOut
	err := h.tx(q, ResBill, authz.Approve, func(tx pgx.Tx) error {
		if !q.branchAllowed(ResBill, authz.Approve, branch) {
			return errNoAccess
		}
		// The vendor's custody lock: one bill at a time, and no delivery changes meanwhile.
		if err := custodyLock(q, tx, branch, vendor); err != nil {
			return err
		}
		plans, err := planWarehouse(q, tx, branch, vendor, from, to, true)
		if err != nil {
			return err
		}
		if plans["wh_loading"].amount <= 0 && plans["wh_transport"].amount <= 0 {
			var billed int
			if err := tx.QueryRow(q.ctx, `SELECT count(*) FROM handling_godown_issues WHERE branch_id = $1 AND customer_id = $2 AND issue_date BETWEEN $3 AND $4
				AND cancelled_at IS NULL AND (loading_bill_id IS NOT NULL OR transport_bill_id IS NOT NULL)`, branch, vendor, from, to).Scan(&billed); err != nil {
				return err
			}
			if billed > 0 {
				return problem(http.StatusConflict, "wh_billed", fmt.Sprintf("Nothing is left to bill in these dates: %d deliveries are billed already.", billed))
			}
			return fieldErrors{"from": "No delivery in these dates had warehouse loading or transport rated in the vendor's contract."}
		}
		period := from.Format("02/01/2006") + " to " + to.Format("02/01/2006")
		day := istDate(time.Now())
		for _, kind := range whKinds {
			p := plans[kind]
			if p.amount <= 0 {
				out = append(out, p.out())
				continue
			}
			id := uuid.New()
			var bill []billLine
			rcm := false
			for _, l := range p.lines {
				bill = append(bill, l.bill(kind))
				rcm = rcm || l.c.rcm
			}
			last := p.lines[len(p.lines)-1].c
			ref := "Warehouse " + period
			if last.wo != nil {
				ref += ", WO " + *last.wo
			}
			notes := fmt.Sprintf("%s of %d deliveries out of the warehouse, %s", strings.ToUpper(whKindName[kind][:1])+whKindName[kind][1:], len(p.issues), period)
			if rcm {
				notes += ". GST on this goods transport is payable by the recipient under reverse charge."
			}
			inv, num, total, err := postJobInvoice(q, tx, jobInvoice{job: id, part: kind, branch: branch, contract: last.id, customer: vendor, day: day,
				reference: ref, notes: notes + exemptNote(bill), bill: bill, rcm: rcm})
			if err != nil {
				return postErr(err)
			}
			if _, err := tx.Exec(q.ctx, `INSERT INTO handling_wh_bills (id, company_id, branch_id, customer_id, kind, period_from, period_to, deliveries, amount, invoice_id, created_by)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::numeric, $10, $11)`, id, q.company, branch, vendor, kind, from, to, len(p.issues), tax.Money(p.amount), inv, q.p.UserID); err != nil {
				return err
			}
			col := "loading_bill_id"
			if kind == "wh_transport" {
				col = "transport_bill_id"
			}
			tag, err := tx.Exec(q.ctx, `UPDATE handling_godown_issues SET `+col+` = $2 WHERE id = ANY ($1) AND `+col+` IS NULL`, p.issues, id)
			if err != nil {
				return err
			}
			if int(tag.RowsAffected()) != len(p.issues) {
				return problem(http.StatusConflict, "wh_billed", "Another bill took some of these deliveries just now; nothing was billed. Look again.")
			}
			o := p.out()
			o.InvoiceID, o.InvoiceNo, o.Total = &inv, num, total
			out = append(out, o)
			q.audit(tx, "warehouse_billed", "handling_wh_bill", id.String(), map[string]any{"vendor": vendor, "kind": kind, "from": from, "to": to, "invoice": num, "deliveries": len(p.issues)})
		}
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"bills": out})
}

// warehouseBills lists a branch's warehouse bills, newest first.
func (h *Handler) warehouseBills(w http.ResponseWriter, r *http.Request) {
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil {
		reply(w, r, fieldErrors{"branch": "Choose a branch."})
		return
	}
	type row struct {
		ID         uuid.UUID `json:"id"`
		Vendor     string    `json:"vendor"`
		Kind       string    `json:"kind"`
		From       string    `json:"from"`
		To         string    `json:"to"`
		Deliveries int       `json:"deliveries"`
		Amount     string    `json:"amount"`
		InvoiceID  uuid.UUID `json:"invoiceId"`
		InvoiceNo  *string   `json:"invoiceNo"`
		Total      string    `json:"total"`
	}
	q := begin(r)
	out := []row{}
	err = h.tx(q, ResBill, authz.View, func(tx pgx.Tx) error {
		if !q.branchAllowed(ResBill, authz.View, branch) {
			return errNoAccess
		}
		rows, err := tx.Query(q.ctx, `SELECT b.id, cu.name, b.kind, b.period_from::text, b.period_to::text, b.deliveries, b.amount::text, b.invoice_id, i.invoice_no, i.total::text
			FROM handling_wh_bills b JOIN customers cu ON cu.id = b.customer_id JOIN sales_invoices i ON i.id = b.invoice_id
			WHERE b.branch_id = $1 ORDER BY b.created_at DESC`, branch)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
			var x row
			return x, r.Scan(&x.ID, &x.Vendor, &x.Kind, &x.From, &x.To, &x.Deliveries, &x.Amount, &x.InvoiceID, &x.InvoiceNo, &x.Total)
		})
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	if out == nil {
		out = []row{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"bills": out})
}

// ---------- Shortage claims ----------

// SourceClaim is an approved H&T shortage claim's journal.
const SourceClaim = "handling.claim"

func init() { ledger.RegisterSource(SourceClaim, "H&T shortage claim") }

// Claim accounts: until the plug-in journal can name a party (Cursor handoff C-CLAIM-1), the vendor's
// claim waits in Expenses payable and the transporter's recovery in Advances and deposits, each
// line naming the party, and is settled from there.
const (
	claimPayableCode     = "2300"
	claimRecoverableCode = "1500"
)

// createClaim records a shortage claim, in draft: goods short in transit on a received truck, or a
// shortage found in our custody. Evidence is required; nothing posts until it is approved.
func (h *Handler) createClaim(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BranchID, Kind, LoadID, MoveID, ClaimDate, Quantity, ValueRate, VendorAmount, RecoveryAmount, Evidence string
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	f := fieldErrors{}
	branch, err := uuid.Parse(in.BranchID)
	if err != nil {
		f["branchId"] = "Choose the branch."
	}
	var source uuid.UUID
	switch in.Kind {
	case "transit":
		if source, err = uuid.Parse(in.LoadID); err != nil {
			f["loadId"] = "Choose the truck that arrived short."
		}
	case "custody":
		if source, err = uuid.Parse(in.MoveID); err != nil {
			f["moveId"] = "Choose the shortage found at the godown."
		}
	default:
		f["kind"] = "Choose where the goods went short: in transit or in our custody."
	}
	day, err := time.Parse("2006-01-02", in.ClaimDate)
	if err != nil || day.After(istDate(time.Now())) {
		f["claimDate"] = "Give the claim date, today or before."
	}
	qty := parseQty(in.Quantity, f, "quantity")
	rate := parseMoney(in.ValueRate, f, "valueRate", false)
	var vendorAmt int64 = -1
	if strings.TrimSpace(in.VendorAmount) != "" {
		vendorAmt = parseMoney(in.VendorAmount, f, "vendorAmount", true)
	}
	var recovery int64
	if strings.TrimSpace(in.RecoveryAmount) != "" {
		recovery = parseMoney(in.RecoveryAmount, f, "recoveryAmount", true)
	}
	evidence := strings.TrimSpace(in.Evidence)
	if n := len([]rune(evidence)); n < 3 || n > 300 {
		f["evidence"] = "Give the evidence: the signed challan, weighbridge slip or godown check that shows the shortage (3 to 300 characters)."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	if vendorAmt < 0 {
		vendorAmt = tax.MulDiv(qty, rate, 1, 1000)
	}
	var out struct {
		ID      uuid.UUID `json:"id"`
		ClaimNo string    `json:"claimNo"`
	}
	err = h.tx(q, ResJob, authz.Create, func(tx pgx.Tx) error {
		if !q.branchAllowed(ResJob, authz.Create, branch) {
			return errNoAccess
		}
		var vendor uuid.UUID
		var goods string
		var job, load, move, transporter *uuid.UUID
		if in.Kind == "transit" {
			var loaded int64
			var received *int64
			var vkind *string
			var jb, lb uuid.UUID
			if err := tx.QueryRow(q.ctx, `SELECT l.job_id, j.branch_id, c.customer_id, l.goods, (l.quantity * 1000)::bigint, (l.received_qty * 1000)::bigint, v.kind, v.transporter_id
				FROM handling_loads l JOIN handling_jobs j ON j.id = l.job_id JOIN handling_contracts c ON c.id = j.contract_id
				LEFT JOIN handling_vehicles v ON v.id = l.vehicle_id WHERE l.id = $1`, source).
				Scan(&jb, &lb, &vendor, &goods, &loaded, &received, &vkind, &transporter); errors.Is(err, pgx.ErrNoRows) {
				return fieldErrors{"loadId": "Choose a truck load of a rake."}
			} else if err != nil {
				return err
			}
			if lb != branch {
				return fieldErrors{"loadId": "This truck belongs to a rake of another branch."}
			}
			if received == nil {
				return fieldErrors{"loadId": "Record the truck's signed receipt first; the shortage is what it shows."}
			}
			short := loaded - *received
			if short <= 0 {
				return fieldErrors{"loadId": "This truck arrived in full; there is nothing short."}
			}
			if qty > short {
				return fieldErrors{"quantity": "The receipt shows " + q3(short) + " MT short; claim no more."}
			}
			if recovery > 0 && (vkind == nil || *vkind != "transporter" || transporter == nil) {
				return fieldErrors{"recoveryAmount": "Recovery is from the truck's transporter; this truck was not a transporter's."}
			}
			if recovery == 0 {
				transporter = nil
			}
			job, load = &jb, &source
		} else {
			var kind string
			var mb uuid.UUID
			var mq int64
			var cancelled bool
			if err := tx.QueryRow(q.ctx, `SELECT branch_id, customer_id, goods, kind, (quantity * 1000)::bigint, cancelled_at IS NOT NULL FROM handling_custody_moves WHERE id = $1`, source).
				Scan(&mb, &vendor, &goods, &kind, &mq, &cancelled); errors.Is(err, pgx.ErrNoRows) || (err == nil && (mb != branch || kind != "shortage" || cancelled)) {
				return fieldErrors{"moveId": "Choose a live shortage found at a godown of this branch."}
			} else if err != nil {
				return err
			}
			if qty > mq {
				return fieldErrors{"quantity": "The shortage found was " + q3(mq) + " MT; claim no more."}
			}
			if recovery > 0 {
				return fieldErrors{"recoveryAmount": "Goods short in our own custody are ours to make good; there is no transporter to recover from."}
			}
			move = &source
		}
		if vendorAmt+recovery <= 0 {
			return fieldErrors{"vendorAmount": "The claim works out to nothing."}
		}
		if _, err := tx.Exec(q.ctx, `SELECT pg_advisory_xact_lock(hashtextextended('handling.claim:' || $1::text, 0))`, branch); err != nil {
			return err
		}
		var code string
		var n int
		if err := tx.QueryRow(q.ctx, `SELECT b.code, (SELECT count(*) + 1 FROM handling_claims WHERE branch_id = b.id) FROM branches b WHERE b.id = $1`, branch).Scan(&code, &n); err != nil {
			return err
		}
		out.ID, out.ClaimNo = uuid.New(), fmt.Sprintf("%s/HCL/%d", code, n)
		if _, err := tx.Exec(q.ctx, `INSERT INTO handling_claims (id, company_id, branch_id, claim_no, kind, customer_id, job_id, load_id, move_id, goods, claim_date,
			quantity, value_rate, vendor_amount, transporter_id, recovery_amount, evidence, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12::numeric, $13::numeric, $14::numeric, $15, $16::numeric, $17, $18)`,
			out.ID, q.company, branch, out.ClaimNo, in.Kind, vendor, job, load, move, goods, day, q3(qty), tax.Money(rate), tax.Money(vendorAmt), transporter, tax.Money(recovery), evidence, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "claim_made", "handling_claim", out.ID.String(), map[string]any{"claim": out.ClaimNo, "kind": in.Kind, "vendorAmount": tax.Money(vendorAmt), "recovery": tax.Money(recovery)})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
}

// lockClaim reads a claim for a change, with the user's right at its branch.
func lockClaim(q *req, tx pgx.Tx, id uuid.UUID) (branch uuid.UUID, status string, err error) {
	if err = tx.QueryRow(q.ctx, `SELECT branch_id, status FROM handling_claims WHERE id = $1 FOR UPDATE`, id).Scan(&branch, &status); err != nil {
		return
	}
	if !q.branchAllowed(ResJob, authz.Approve, branch) {
		err = errNoAccess
	}
	return
}

// approveClaim approves a draft claim and posts it, dated the approval day, against the entry the
// shortage came from: the vendor's claim to Stock losses and Expenses payable, the transporter's
// recovery from Stock losses to Advances and deposits.
func (h *Handler) approveClaim(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "claimID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	q := begin(r)
	err = h.tx(q, ResJob, authz.Approve, func(tx pgx.Tx) error {
		branch, status, err := lockClaim(q, tx, id)
		if err != nil {
			return err
		}
		if status != "draft" {
			return problem(http.StatusConflict, "claim_not_draft", "This claim is "+status+" already.")
		}
		var e ledger.Journal
		var vendorAmt, recovery int64
		var vendor, kind, goods, ref string
		var transporter *string
		if err := tx.QueryRow(q.ctx, `SELECT c.claim_no, cu.name, c.kind, c.goods, (c.vendor_amount * 100)::bigint, (c.recovery_amount * 100)::bigint, t.name,
			COALESCE((SELECT 'rake ' || j.job_no || ' truck ' || l.truck_no FROM handling_loads l JOIN handling_jobs j ON j.id = l.job_id WHERE l.id = c.load_id),
			         (SELECT 'godown shortage of ' || to_char(m.move_date, 'DD/MM/YYYY') FROM handling_custody_moves m WHERE m.id = c.move_id), '')
			FROM handling_claims c JOIN customers cu ON cu.id = c.customer_id LEFT JOIN handling_transporters t ON t.id = c.transporter_id WHERE c.id = $1`, id).
			Scan(&e.Number, &vendor, &kind, &goods, &vendorAmt, &recovery, &transporter, &ref); err != nil {
			return err
		}
		accounts := map[string]uuid.UUID{}
		rows, err := tx.Query(q.ctx, `SELECT code, id FROM accounts WHERE company_id = $1 AND code IN ($2, $3)`, q.company, claimPayableCode, claimRecoverableCode)
		if err != nil {
			return err
		}
		for rows.Next() {
			var c string
			var a uuid.UUID
			if err := rows.Scan(&c, &a); err != nil {
				rows.Close()
				return err
			}
			accounts[c] = a
		}
		rows.Close()
		if accounts[claimPayableCode] == uuid.Nil || (recovery > 0 && accounts[claimRecoverableCode] == uuid.Nil) {
			return problem(http.StatusConflict, "claim_accounts", "The chart of accounts has no Expenses payable (2300) or Advances and deposits (1500) account for the claim.")
		}
		e.Company, e.Branch, e.Source, e.SourceID, e.Date = q.company, branch, SourceClaim, id, istDate(time.Now())
		e.Narration = fmt.Sprintf("Shortage claim %s: %s short in %s, %s", e.Number, goods, kind, ref)
		if vendorAmt > 0 {
			e.Lines = append(e.Lines,
				ledger.JournalLine{Key: ledger.KeyStockLosses, Branch: branch, Debit: vendorAmt, Narration: "Vendor goods short, claim " + e.Number},
				ledger.JournalLine{Account: accounts[claimPayableCode], Branch: branch, Credit: vendorAmt, Narration: "Claim payable to " + vendor})
		}
		if recovery > 0 {
			e.Lines = append(e.Lines,
				ledger.JournalLine{Account: accounts[claimRecoverableCode], Branch: branch, Debit: recovery, Narration: "Recoverable from " + *transporter},
				ledger.JournalLine{Key: ledger.KeyStockLosses, Branch: branch, Credit: recovery, Narration: "Shortage recovered from transporter, claim " + e.Number})
		}
		if err := ledger.PostJournal(q.ctx, tx, e, q.p.UserID); err != nil {
			return postErr(err)
		}
		if _, err := tx.Exec(q.ctx, `UPDATE handling_claims SET status = 'approved', approved_by = $2, approved_at = now() WHERE id = $1`, id, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "claim_approved", "handling_claim", id.String(), map[string]any{"claim": e.Number})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// cancelClaim cancels a claim with a reason; an approved one is reversed on the cancel date.
func (h *Handler) cancelClaim(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "claimID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct{ Reason string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	reason := strings.TrimSpace(in.Reason)
	if n := len([]rune(reason)); n < 3 || n > 200 {
		reply(w, r, fieldErrors{"reason": "Say why the claim is cancelled (3 to 200 characters)."})
		return
	}
	q := begin(r)
	err = h.tx(q, ResJob, authz.Approve, func(tx pgx.Tx) error {
		_, status, err := lockClaim(q, tx, id)
		if err != nil {
			return err
		}
		if status == "cancelled" {
			return problem(http.StatusConflict, "claim_cancelled", "This claim is cancelled already.")
		}
		var recovered bool
		if err := tx.QueryRow(q.ctx, `SELECT recovered_on IS NOT NULL FROM handling_claims WHERE id = $1`, id).Scan(&recovered); err != nil {
			return err
		}
		if recovered {
			return problem(http.StatusConflict, "claim_recovered", "The transporter has paid this claim's recovery; it cannot be cancelled.")
		}
		if status == "approved" {
			day := istDate(time.Now())
			if err := ledger.ReverseOn(q.ctx, tx, SourceClaim, id, q.p.UserID, reason, &day); err != nil {
				return postErr(err)
			}
		}
		if _, err := tx.Exec(q.ctx, `UPDATE handling_claims SET status = 'cancelled', cancelled_at = now(), cancelled_by = $2, cancel_reason = $3 WHERE id = $1`, id, q.p.UserID, reason); err != nil {
			return err
		}
		q.audit(tx, "claim_cancelled", "handling_claim", id.String(), map[string]any{"reason": reason, "was": status})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// recoverClaim notes the day the transporter made good an approved claim's recovery (paid, or set off
// against its hire in Purchase): the recovery is tracked apart from the vendor's claim.
func (h *Handler) recoverClaim(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "claimID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct{ RecoveredOn, Note string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	day, err := time.Parse("2006-01-02", in.RecoveredOn)
	if err != nil || day.After(istDate(time.Now())) {
		f["recoveredOn"] = "Give the day it was recovered, today or before."
	}
	note := strings.TrimSpace(in.Note)
	if n := len([]rune(note)); n < 3 || n > 200 {
		f["note"] = "Say how it was recovered: the payment or debit note (3 to 200 characters)."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	err = h.tx(q, ResJob, authz.Approve, func(tx pgx.Tx) error {
		_, status, err := lockClaim(q, tx, id)
		if err != nil {
			return err
		}
		var recovery int64
		var done bool
		var approved time.Time
		if err := tx.QueryRow(q.ctx, `SELECT (recovery_amount * 100)::bigint, recovered_on IS NOT NULL, COALESCE(approved_at, now()) FROM handling_claims WHERE id = $1`, id).
			Scan(&recovery, &done, &approved); err != nil {
			return err
		}
		switch {
		case status != "approved":
			return problem(http.StatusConflict, "claim_not_approved", "Only an approved claim's recovery is recorded.")
		case recovery == 0:
			return problem(http.StatusConflict, "no_recovery", "This claim has nothing to recover from a transporter.")
		case done:
			return problem(http.StatusConflict, "claim_recovered", "This recovery is recorded already.")
		case day.Before(istDate(approved)):
			return fieldErrors{"recoveredOn": "The recovery cannot be before the claim was approved."}
		}
		if _, err := tx.Exec(q.ctx, `UPDATE handling_claims SET recovered_on = $2, recovered_note = $3 WHERE id = $1`, id, day, note); err != nil {
			return err
		}
		q.audit(tx, "claim_recovered", "handling_claim", id.String(), map[string]any{"on": in.RecoveredOn})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// listClaims lists a branch's shortage claims, the vendor's claim and the transporter's recovery apart.
func (h *Handler) listClaims(w http.ResponseWriter, r *http.Request) {
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil {
		reply(w, r, fieldErrors{"branch": "Choose a branch."})
		return
	}
	type row struct {
		ID           uuid.UUID `json:"id"`
		ClaimNo      string    `json:"claimNo"`
		Kind         string    `json:"kind"`
		Date         string    `json:"date"`
		Vendor       string    `json:"vendor"`
		Source       string    `json:"source"`
		Goods        string    `json:"goods"`
		Quantity     string    `json:"quantity"`
		ValueRate    string    `json:"valueRate"`
		VendorAmount string    `json:"vendorAmount"`
		Transporter  *string   `json:"transporter"`
		Recovery     string    `json:"recoveryAmount"`
		RecoveredOn  *string   `json:"recoveredOn"`
		Evidence     string    `json:"evidence"`
		Status       string    `json:"status"`
		ApprovedBy   *string   `json:"approvedBy"`
		JournalNo    *string   `json:"journalNo"`
		CancelReason *string   `json:"cancelReason"`
	}
	q := begin(r)
	out := []row{}
	err = h.tx(q, ResJob, authz.View, func(tx pgx.Tx) error {
		if !q.branchAllowed(ResJob, authz.View, branch) {
			return errNoAccess
		}
		rows, err := tx.Query(q.ctx, `SELECT c.id, c.claim_no, c.kind, c.claim_date::text, cu.name,
			COALESCE((SELECT 'Rake ' || j.job_no || ', truck ' || l.truck_no || ' (' || trim_scale(l.quantity) || ' MT loaded, ' || trim_scale(l.received_qty) || ' received)'
			            FROM handling_loads l JOIN handling_jobs j ON j.id = l.job_id WHERE l.id = c.load_id),
			         (SELECT 'Godown check ' || to_char(m.move_date, 'DD/MM/YYYY') || ', ' || s.name FROM handling_custody_moves m JOIN handling_sites s ON s.id = m.from_godown_id WHERE m.id = c.move_id), ''),
			c.goods, trim_scale(c.quantity)::text, c.value_rate::text, c.vendor_amount::text, t.name, c.recovery_amount::text, c.recovered_on::text, c.evidence, c.status,
			u.full_name, (SELECT entry_no FROM journal_entries WHERE source = $2 AND source_id = c.id AND reversal_of IS NULL ORDER BY created_at LIMIT 1), c.cancel_reason
			FROM handling_claims c JOIN customers cu ON cu.id = c.customer_id LEFT JOIN handling_transporters t ON t.id = c.transporter_id LEFT JOIN users u ON u.id = c.approved_by
			WHERE c.branch_id = $1 ORDER BY c.claim_date DESC, c.created_at DESC LIMIT 200`, branch, SourceClaim)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
			var x row
			return x, r.Scan(&x.ID, &x.ClaimNo, &x.Kind, &x.Date, &x.Vendor, &x.Source, &x.Goods, &x.Quantity, &x.ValueRate, &x.VendorAmount, &x.Transporter, &x.Recovery,
				&x.RecoveredOn, &x.Evidence, &x.Status, &x.ApprovedBy, &x.JournalNo, &x.CancelReason)
		})
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	if out == nil {
		out = []row{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"claims": out})
}

// ---------- Gang weekly settlement ----------

// gangSettlement lists a gang's wage bills (one a rake) dated in a period, with what is paid and
// due on each and the payments that settled them. The week's due bills are paid together as one
// payment in Finance, allocated to each bill (Common's own payment, no H&T copy of it).
func (h *Handler) gangSettlement(w http.ResponseWriter, r *http.Request) {
	qs := r.URL.Query()
	f := fieldErrors{}
	branch, err := uuid.Parse(qs.Get("branch"))
	if err != nil {
		f["branch"] = "Choose a branch."
	}
	gang, err := uuid.Parse(qs.Get("gang"))
	if err != nil {
		f["gang"] = "Choose the gang."
	}
	from, to, pf := periodArgs(r)
	for k, v := range pf {
		f[k] = v
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	type bill struct {
		ID       uuid.UUID `json:"id"`
		BillID   uuid.UUID `json:"purchaseBillId"`
		EntryNo  string    `json:"entryNo"`
		RakeNo   int       `json:"rakeNo"`
		RRNo     string    `json:"rrNo"`
		BillNo   *string   `json:"purchaseBillNo"`
		Date     string    `json:"date"`
		Total    string    `json:"total"`
		Paid     string    `json:"paid"`
		Due      string    `json:"due"`
		Payments []string  `json:"payments"`
	}
	var out struct {
		Gang       string    `json:"gang"`
		SupplierID uuid.UUID `json:"supplierId"`
		Bills      []bill    `json:"bills"`
		Total      string    `json:"total"`
		Paid       string    `json:"paid"`
		Due        string    `json:"due"`
	}
	q := begin(r)
	err = h.tx(q, ResLabour, authz.View, func(tx pgx.Tx) error {
		if !q.branchAllowed(ResLabour, authz.View, branch) {
			return errNoAccess
		}
		var gb uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, code || ' ' || name, supplier_id FROM handling_gangs WHERE id = $1`, gang).Scan(&gb, &out.Gang, &out.SupplierID); err != nil || gb != branch {
			return fieldErrors{"gang": "Choose a gang of this branch."}
		}
		rows, err := tx.Query(q.ctx, `SELECT lb.id, p.id, lb.entry_no, j.job_no, j.rr_no, p.bill_no, p.bill_date::text, (p.total * 100)::bigint, (p.amount_paid * 100)::bigint,
			COALESCE((SELECT array_agg(COALESCE(pm.payment_no, 'draft') || ' ' || to_char(pm.payment_date, 'DD/MM/YYYY') || ' Rs ' || a.amount ORDER BY pm.payment_date)
			            FROM payment_allocations a JOIN payments pm ON pm.id = a.payment_id WHERE a.doc_id = p.id AND pm.status <> 'cancelled' AND pm.deleted_at IS NULL), '{}')
			FROM handling_labour_bills lb JOIN purchase_bills p ON p.id = lb.purchase_bill_id JOIN handling_jobs j ON j.id = lb.job_id
			WHERE lb.branch_id = $1 AND lb.gang_id = $2 AND lb.cancelled_at IS NULL AND p.status = 'posted' AND p.bill_date BETWEEN $3 AND $4
			ORDER BY p.bill_date, j.job_no`, branch, gang, from, to)
		if err != nil {
			return err
		}
		var total, paid int64
		out.Bills, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (bill, error) {
			var x bill
			var t, p int64
			if err := r.Scan(&x.ID, &x.BillID, &x.EntryNo, &x.RakeNo, &x.RRNo, &x.BillNo, &x.Date, &t, &p, &x.Payments); err != nil {
				return x, err
			}
			total, paid = total+t, paid+p
			x.Total, x.Paid, x.Due = tax.Money(t), tax.Money(p), tax.Money(t-p)
			return x, nil
		})
		out.Total, out.Paid, out.Due = tax.Money(total), tax.Money(paid), tax.Money(total-paid)
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	if out.Bills == nil {
		out.Bills = []bill{}
	}
	sort.SliceStable(out.Bills, func(i, j int) bool { return out.Bills[i].Date < out.Bills[j].Date })
	httpx.JSON(w, http.StatusOK, out)
}
