package finance

import (
	"bytes"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// The GST returns of a month for one state of registration, worked out from the approved sales
// invoices and purchase bills of the company's branches in that state:
//
//   - GSTR-1, outward supplies: B2B invoices, B2C large (inter-state to unregistered buyers above
//     the limit), B2C small (the rest, by place of supply and rate), exports, nil-rated supplies,
//     the HSN summary (B2B and B2C apart) and the documents issued.
//   - GSTR-3B, the summary return: outward supplies and inward supplies under reverse charge
//     (3.1), inter-state supplies to unregistered buyers (3.2), input tax credit (4), exempt
//     inward supplies (5) and the payment of tax (6.1), setting credit off in the order the law
//     sets.
//
// They are prepared to be checked and keyed in (or uploaded through the offline tool), not filed
// from here. Credit notes against invoices go to table 9B (CDNR for registered buyers, CDNUR for
// exports and large inter-state supplies to unregistered buyers) and the rest are netted off
// B2C small and nil-rated supplies, as the return expects; every note comes off the HSN summary
// and off GSTR-3B. Debit notes against bills come off input tax credit. Input tax credit is taken
// in the month a bill is booked, with no check against GSTR-2B; credit brought forward from
// earlier months is not known.

const resGST = "reports.gst"

// b2clLimit is the invoice value above which an inter-state supply to an unregistered buyer is
// reported invoice by invoice: ₹1,00,000 from 1 August 2024, ₹2,50,000 before.
func b2clLimit(d time.Time) int64 {
	if d.Before(time.Date(2024, 8, 1, 0, 0, 0, 0, time.UTC)) {
		return 2_50_000_00
	}
	return 1_00_000_00
}

type amt struct{ taxable, igst, cgst, sgst int64 }

func (a *amt) add(b amt) {
	a.taxable += b.taxable
	a.igst += b.igst
	a.cgst += b.cgst
	a.sgst += b.sgst
}
func (a amt) tax() int64 { return a.igst + a.cgst + a.sgst }

type gstAmounts struct {
	Taxable string `json:"taxable"`
	IGST    string `json:"igst"`
	CGST    string `json:"cgst"`
	SGST    string `json:"sgst"`
	Cess    string `json:"cess"`
}

func (a amt) out() gstAmounts {
	return gstAmounts{tax.Money(a.taxable), tax.Money(a.igst), tax.Money(a.cgst), tax.Money(a.sgst), "0.00"}
}

type gstLine struct {
	docID      uuid.UUID
	number     string
	date       time.Time
	partyGSTIN string
	partyName  string
	partyState string
	pos        string
	inter      bool
	value      int64
	reverse    bool // a bill under reverse charge
	note       bool // a credit note (sales) or debit note (purchases): it takes away from the totals
	origNo     string
	origDate   time.Time
	origValue  int64
	hsn, unit  string
	qty        int64 // thousandths
	rate       int64 // hundredths of a percent
	amt
}

// s is the line's amounts with the sign they add to the totals: a note's are negative.
func (l gstLine) s() amt {
	if l.note {
		return amt{-l.taxable, -l.igst, -l.cgst, -l.sgst}
	}
	return l.amt
}

type rateRow struct {
	Rate string `json:"rate"`
	gstAmounts
}

type gstInvoice struct {
	GSTIN   string    `json:"gstin,omitempty"`
	Name    string    `json:"name,omitempty"`
	Number  string    `json:"number"`
	Date    string    `json:"date"`
	Value   string    `json:"value"`
	POS     string    `json:"pos"`
	POSName string    `json:"posName"`
	Type    string    `json:"type,omitempty"` // exports: WPAY | WOPAY
	Rows    []rateRow `json:"rows"`
}

// gstNote is a credit note in table 9B, with the invoice it reduces.
type gstNote struct {
	gstInvoice
	NoteType   string `json:"noteType"` // C: credit note
	OrigNumber string `json:"origNumber"`
	OrigDate   string `json:"origDate"`
	URType     string `json:"urType,omitempty"` // CDNUR: B2CL | EXPWP | EXPWOP
}

type b2csRow struct {
	POS     string `json:"pos"`
	POSName string `json:"posName"`
	Inter   bool   `json:"inter"`
	Rate    string `json:"rate"`
	gstAmounts
}

type nilRow struct {
	Description string `json:"description"`
	NilRated    string `json:"nilRated"`
	Exempted    string `json:"exempted"`
	NonGST      string `json:"nonGst"`
}

type hsnRow struct {
	HSN      string `json:"hsn"`
	Unit     string `json:"unit"`
	Rate     string `json:"rate"`
	Quantity string `json:"quantity"`
	Value    string `json:"value"`
	gstAmounts
}

type docRow struct {
	Nature    string `json:"nature"`
	Series    string `json:"series"`
	From      string `json:"from"`
	To        string `json:"to"`
	Total     int    `json:"total"`
	Cancelled int    `json:"cancelled"`
	Net       int    `json:"net"`
}

type gstr1 struct {
	B2B     []gstInvoice               `json:"b2b"`
	B2CL    []gstInvoice               `json:"b2cl"`
	B2CS    []b2csRow                  `json:"b2cs"`
	Exports []gstInvoice               `json:"exports"`
	CDNR    []gstNote                  `json:"cdnr"`
	CDNUR   []gstNote                  `json:"cdnur"`
	Nil     []nilRow                   `json:"nil"`
	HSN     map[string][]hsnRow        `json:"hsn"`
	Docs    []docRow                   `json:"docs"`
	Summary map[string]gstAmountsCount `json:"summary"`
}

type gstAmountsCount struct {
	Count int `json:"count"`
	gstAmounts
}

type gstr3bRow struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	gstAmounts
}

type posRow struct {
	POS     string `json:"pos"`
	POSName string `json:"posName"`
	Taxable string `json:"taxable"`
	IGST    string `json:"igst"`
}

type taxPaymentRow struct {
	Head      string `json:"head"`
	Payable   string `json:"payable"`
	ByIGST    string `json:"byIgst"`
	ByCGST    string `json:"byCgst"`
	BySGST    string `json:"bySgst"`
	Cash      string `json:"cash"`
	RCM       string `json:"rcm"` // reverse charge tax, paid in cash
	CashTotal string `json:"cashTotal"`
}

type gstr3b struct {
	Outward       []gstr3bRow `json:"outward"`
	InterStateB2C []posRow    `json:"interStateUnregistered"`
	ITC           []gstr3bRow `json:"itc"`
	ITCReversed   []gstr3bRow `json:"itcReversed"`
	NetITC        gstAmounts  `json:"netItc"`
	InwardExempt  []struct {
		Label string `json:"label"`
		Inter string `json:"inter"`
		Intra string `json:"intra"`
	} `json:"inwardExempt"`
	Payment []taxPaymentRow `json:"payment"`
	// BroughtForward is the credit left in the electronic credit ledger from earlier months: the
	// opening credit set for the state, plus what each earlier month's return left unused.
	BroughtForward gstAmounts `json:"broughtForward"`
	CreditLeft     gstAmounts `json:"creditLeft"`
	CashTotal      string     `json:"cashTotal"`
}

func rateLabel(bps int64) string {
	return strings.TrimSuffix(strings.TrimSuffix(tax.FormatFixed(bps, 2), "0"), ".0")
}

func qtyLabel(v int64) string {
	s := tax.FormatFixed(v, 3)
	s = strings.TrimRight(s, "0")
	return strings.TrimSuffix(s, ".")
}

type gstQuery struct {
	from, to   time.Time
	month      string
	state      string
	branches   []uuid.UUID
	branchName []string
	gstin      string
	company    uuid.UUID
	// DUET-FIX 07: registrations in the state. The state's opening credit is kept per state, so it
	// is used only where the state has one registration.
	stateRegs int
	// stateBranches are the company's branches in the return's state today. A document counts only
	// when its recorded GSTIN is the registration and its branch is in that registration's state;
	// a GSTIN recorded from another state (the company's fallback) is a hold, not a guess.
	stateBranches []uuid.UUID
}

// match is the recorded GSTINs a document of this return carries: the registration's own, never a
// blank one assigned by a guess (Rajan, 26 Dec 2026), even where the state has one registration.
func (g gstQuery) match() []string {
	return []string{g.gstin}
}

// gstState is one GST registration of the company: a GSTIN and its state, with the branches that
// use it today. A state with branches and no GSTIN on record is listed with an empty GSTIN, and a
// GSTIN that only documents of the month carry (a registration no branch uses any more) is listed
// as historical. The name stays gstState so the screen's states list keeps its shape.
type gstState struct {
	Code       string   `json:"code"`
	Name       string   `json:"name"`
	GSTIN      string   `json:"gstin"`
	Branches   []string `json:"branches"`
	Historical bool     `json:"historical"`
}

// gstException is a document of the month and state that carries no GSTIN of its own, so which
// registration it belongs to is not known. It holds the state's final returns until evidence and a
// separate approval give it one registration; it is never counted under a guessed one.
type gstException struct {
	Kind   string `json:"kind"`
	Number string `json:"number"`
	Date   string `json:"date"`
	Branch string `json:"branch"`
	Reason string `json:"reason"`
}

// gstReturnMonth is the month of a GST return. An omitted month is the Indian month before today.
// The first of this month is used, so a 31st does not skip into the current month. An explicit
// month is kept. A month after the current Indian month is refused.
func gstReturnMonth(today time.Time, requested string) (string, time.Time, error) {
	if requested == "" {
		first := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
		start := first.AddDate(0, -1, 0)
		return start.Format("2006-01"), start, nil
	}
	start, err := time.Parse("2006-01", requested)
	if err != nil {
		return "", time.Time{}, invalid(map[string]string{"month": "Use a month like 2026-11."})
	}
	thisMonth := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
	if start.After(thisMonth) {
		return "", time.Time{}, invalid(map[string]string{"month": "The month cannot be in the future."})
	}
	return requested, start, nil
}

// gstScope reads the month and state of registration and the branches in it. A user whose right
// does not cover every branch of the state cannot see its return.
func (h *Handler) gstScope(q *req, r *http.Request, a authz.Action) (gstQuery, []gstState, error) {
	var g gstQuery
	v := r.URL.Query()
	today := tax.Today()
	month, start, err := gstReturnMonth(today, v.Get("month"))
	if err != nil {
		return g, nil, err
	}
	g.month = month
	g.from, g.to = start, start.AddDate(0, 1, -1)
	var companyGSTIN string
	if err := h.pool.QueryRow(q.ctx, `SELECT COALESCE(tax_id, '') FROM companies WHERE id = $1`, q.company).Scan(&companyGSTIN); err != nil {
		return g, nil, err
	}
	g.company = q.company
	rows, err := h.pool.Query(q.ctx, `SELECT id, name, COALESCE(address->>'state', ''), COALESCE(gstin, '') FROM branches WHERE company_id = $1
		ORDER BY (kind = 'head_office') DESC, name`, q.company)
	if err != nil {
		return g, nil, err
	}
	type br struct {
		id                 uuid.UUID
		name, state, gstin string
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (br, error) {
		var b br
		err := row.Scan(&b.id, &b.name, &b.state, &b.gstin)
		b.state = tax.BranchTaxState(b.state, b.gstin, companyGSTIN)
		b.gstin = tax.BranchGSTIN(b.state, b.gstin, companyGSTIN)
		return b, err
	})
	if err != nil {
		return g, nil, err
	}
	// DUET-FIX 07: one entry per registration (state and GSTIN), never one per state, so two GSTINs
	// in one state stay two returns.
	var regs []gstState
	idx := map[string]int{}
	key := func(state, gstin string) string { return state + "|" + gstin }
	for _, b := range list {
		if b.state == "" {
			continue
		}
		k := key(b.state, b.gstin)
		i, ok := idx[k]
		if !ok {
			regs = append(regs, gstState{Code: b.state, Name: tax.StateName(b.state), GSTIN: b.gstin})
			i = len(regs) - 1
			idx[k] = i
		}
		regs[i].Branches = append(regs[i].Branches, b.name)
	}
	// A GSTIN that documents of the month carry and no branch uses today is still a registration.
	hist, err := h.pool.Query(q.ctx, `SELECT DISTINCT gstin FROM (`+gstDocGSTINs+`) x WHERE gstin <> '' ORDER BY 1`, q.company, g.from, g.to)
	if err != nil {
		return g, nil, err
	}
	old, err := pgx.CollectRows(hist, pgx.RowTo[string])
	if err != nil {
		return g, nil, err
	}
	for _, gstin := range old {
		st := gstin[:2]
		if _, ok := idx[key(st, gstin)]; ok || tax.StateName(st) == "" {
			continue
		}
		regs = append(regs, gstState{Code: st, Name: tax.StateName(st), GSTIN: gstin, Branches: []string{}, Historical: true})
		idx[key(st, gstin)] = len(regs) - 1
	}
	// A branch of a state that has a GSTIN registration but no GSTIN of its own is no registration:
	// its documents carry no GSTIN and are listed as exceptions that hold the company's period
	// (gstExceptions), even where the state has only one registration.
	count := map[string]int{}
	for _, x := range regs {
		if x.GSTIN != "" {
			count[x.Code]++
		}
	}
	kept := []gstState{}
	for _, x := range regs {
		if x.GSTIN == "" && count[x.Code] > 0 {
			continue
		}
		kept = append(kept, x)
	}
	regs = kept
	if len(regs) == 0 {
		return g, regs, conflict("no_state", "No branch has a state in its address, so the returns cannot be worked out. Set the branches' addresses first.")
	}
	sel := -1
	if want := strings.ToUpper(strings.TrimSpace(v.Get("gstin"))); want != "" {
		for i, x := range regs {
			if x.GSTIN == want {
				sel = i
			}
		}
		if sel < 0 {
			return g, regs, invalid(map[string]string{"gstin": "Choose one of this company's GST registrations."})
		}
	}
	if sel < 0 {
		for i, x := range regs { // an old address names a state: its first registration
			if x.Code == v.Get("state") {
				sel = i
				break
			}
		}
	}
	if sel < 0 {
		sel = 0
	}
	g.state, g.gstin = regs[sel].Code, regs[sel].GSTIN
	g.stateRegs = count[g.state]
	all, allowed := q.perms.Branches(resGST, a)
	ok := map[uuid.UUID]bool{}
	for _, id := range allowed {
		ok[id] = true
	}
	// Every branch whose documents of the period were issued under this GSTIN is part of its return,
	// also one that uses another GSTIN now, and one whose GSTIN now sits on another branch. A right
	// that misses one of them gets no part of the return, so a part is never taken for the whole.
	if g.gstin != "" {
		drows, err := h.pool.Query(q.ctx, `SELECT DISTINCT branch_id FROM (`+gstDocBranches+`) x`, q.company, g.from, g.to, g.gstin)
		if err != nil {
			return g, regs, err
		}
		used, err := pgx.CollectRows(drows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return g, regs, err
		}
		name := map[uuid.UUID]string{}
		for _, b := range list {
			name[b.id] = b.name
		}
		for _, id := range used {
			if !all && !ok[id] {
				return g, regs, forbidden("The return for " + g.gstin + " covers documents of " + name[id] + ", which your right does not cover.")
			}
		}
	}
	for _, b := range list {
		if b.state == g.state {
			g.stateBranches = append(g.stateBranches, b.id)
		}
		if b.state != g.state || b.gstin != g.gstin {
			continue
		}
		if !all && !ok[b.id] {
			return g, regs, forbidden("The return for " + g.gstin + " covers every branch that uses it, and your right does not cover " + b.name + ".")
		}
		g.branches = append(g.branches, b.id)
		g.branchName = append(g.branchName, b.name)
	}
	if g.branchName == nil {
		g.branchName = []string{}
	}
	return g, regs, nil
}

// gstDocBranches lists the branch of each taxable document of the company and period ($1, $2, $3)
// issued under the GSTIN $4, as recorded when it was posted.
const gstDocBranches = `
	SELECT branch_id FROM sales_invoices WHERE company_id = $1 AND status IN ('posted','cancelled') AND deleted_at IS NULL AND invoice_date BETWEEN $2 AND $3 AND gstin = $4
	UNION ALL SELECT branch_id FROM purchase_bills WHERE company_id = $1 AND status = 'posted' AND deleted_at IS NULL AND bill_date BETWEEN $2 AND $3 AND gstin = $4
	UNION ALL SELECT branch_id FROM pos_sales WHERE company_id = $1 AND sale_date BETWEEN $2 AND $3 AND gstin = $4
	UNION ALL SELECT branch_id FROM pos_returns WHERE company_id = $1 AND return_date BETWEEN $2 AND $3 AND gstin = $4
	UNION ALL SELECT branch_id FROM notes WHERE company_id = $1 AND status IN ('posted','cancelled') AND deleted_at IS NULL AND note_date BETWEEN $2 AND $3 AND gstin = $4
	UNION ALL SELECT branch_id FROM stock_docs WHERE company_id = $1 AND kind = 'transfer' AND supply_type = 'inter'
	          AND status IN ('posted','cancelled') AND deleted_at IS NULL AND doc_date BETWEEN $2 AND $3 AND COALESCE(NULLIF(from_gstin, ''), gstin) = $4
	UNION ALL SELECT to_branch_id FROM stock_docs WHERE company_id = $1 AND kind = 'transfer' AND supply_type = 'inter'
	          AND status = 'posted' AND deleted_at IS NULL AND received_at IS NOT NULL AND received_date BETWEEN $2 AND $3 AND to_gstin = $4`

// gstDocGSTINs lists the registration each taxable document of the company and period was issued
// under ($1 company, $2 and $3 the period), as recorded when it was posted (00058). Rows before
// that record have an empty GSTIN.
const gstDocGSTINs = `
	SELECT COALESCE(gstin, '') AS gstin FROM sales_invoices WHERE company_id = $1 AND status IN ('posted','cancelled') AND deleted_at IS NULL AND invoice_date BETWEEN $2 AND $3
	UNION ALL SELECT COALESCE(gstin, '') FROM purchase_bills WHERE company_id = $1 AND status = 'posted' AND deleted_at IS NULL AND bill_date BETWEEN $2 AND $3
	UNION ALL SELECT COALESCE(gstin, '') FROM pos_sales WHERE company_id = $1 AND sale_date BETWEEN $2 AND $3
	UNION ALL SELECT COALESCE(gstin, '') FROM pos_returns WHERE company_id = $1 AND return_date BETWEEN $2 AND $3
	UNION ALL SELECT COALESCE(gstin, '') FROM notes WHERE company_id = $1 AND status IN ('posted','cancelled') AND deleted_at IS NULL AND note_date BETWEEN $2 AND $3
	UNION ALL SELECT COALESCE(NULLIF(from_gstin, ''), gstin, '') FROM stock_docs WHERE company_id = $1 AND kind = 'transfer' AND supply_type = 'inter'
	          AND status IN ('posted','cancelled') AND deleted_at IS NULL AND doc_date BETWEEN $2 AND $3
	UNION ALL SELECT COALESCE(to_gstin, '') FROM stock_docs WHERE company_id = $1 AND kind = 'transfer' AND supply_type = 'inter'
	          AND status = 'posted' AND deleted_at IS NULL AND received_at IS NOT NULL AND received_date BETWEEN $2 AND $3`

// gstExceptions lists the taxable documents of the company and period whose registration is not
// known (Rajan, 26 Dec 2026): no GSTIN was recorded when they were posted, or the recorded GSTIN is
// of another state than the branch's. None is assigned to a registration by a guess, not even where
// the state has one, and while one is listed the company's final returns for the period wait. Other
// companies and periods are not held.
func gstExceptions(q *req, tx pgx.Tx, g gstQuery) ([]gstException, error) {
	rows, err := tx.Query(q.ctx, `
		SELECT kind, number, to_char(d, 'YYYY-MM-DD'), branch, COALESCE(address->>'state', ''), COALESCE(bg, ''), gst FROM (
		  SELECT 'Sales invoice' kind, COALESCE(i.invoice_no, '') number, i.invoice_date d, b.name branch, b.address, b.gstin bg, COALESCE(i.gstin, '') gst
		    FROM sales_invoices i JOIN branches b ON b.id = i.branch_id
		   WHERE i.company_id = $1 AND i.status IN ('posted','cancelled') AND i.deleted_at IS NULL AND i.invoice_date BETWEEN $2 AND $3
		  UNION ALL SELECT 'Purchase bill', COALESCE(p.bill_no, ''), p.bill_date, b.name, b.address, b.gstin, COALESCE(p.gstin, '')
		    FROM purchase_bills p JOIN branches b ON b.id = p.branch_id
		   WHERE p.company_id = $1 AND p.status = 'posted' AND p.deleted_at IS NULL AND p.bill_date BETWEEN $2 AND $3
		  UNION ALL SELECT 'Counter sale', s.sale_no, s.sale_date, b.name, b.address, b.gstin, COALESCE(s.gstin, '')
		    FROM pos_sales s JOIN branches b ON b.id = s.branch_id
		   WHERE s.company_id = $1 AND s.sale_date BETWEEN $2 AND $3
		  UNION ALL SELECT 'Counter return', r.return_no, r.return_date, b.name, b.address, b.gstin, COALESCE(r.gstin, '')
		    FROM pos_returns r JOIN branches b ON b.id = r.branch_id
		   WHERE r.company_id = $1 AND r.return_date BETWEEN $2 AND $3
		  UNION ALL SELECT CASE n.kind WHEN 'credit_note' THEN 'Credit note' ELSE 'Debit note' END, COALESCE(n.note_no, ''), n.note_date, b.name, b.address, b.gstin, COALESCE(n.gstin, '')
		    FROM notes n JOIN branches b ON b.id = n.branch_id
		   WHERE n.company_id = $1 AND n.status IN ('posted','cancelled') AND n.deleted_at IS NULL AND n.note_date BETWEEN $2 AND $3
		  UNION ALL SELECT 'Stock transfer', COALESCE(t.doc_no, ''), t.doc_date, b.name, b.address, b.gstin, COALESCE(NULLIF(t.from_gstin, ''), t.gstin, '')
		    FROM stock_docs t JOIN branches b ON b.id = t.branch_id
		   WHERE t.company_id = $1 AND t.kind = 'transfer' AND t.supply_type = 'inter' AND t.status IN ('posted','cancelled') AND t.deleted_at IS NULL
		     AND t.doc_date BETWEEN $2 AND $3
		) x ORDER BY d, kind, number`, g.company, g.from, g.to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type found struct {
		e                 gstException
		state, bgstn, gst string
	}
	var all []found
	for rows.Next() {
		var x found
		if err := rows.Scan(&x.e.Kind, &x.e.Number, &x.e.Date, &x.e.Branch, &x.state, &x.bgstn, &x.gst); err != nil {
			return nil, err
		}
		all = append(all, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	var companyGSTIN string
	if err := tx.QueryRow(q.ctx, `SELECT COALESCE(tax_id, '') FROM companies WHERE id = $1`, g.company).Scan(&companyGSTIN); err != nil {
		return nil, err
	}
	out := []gstException{}
	for _, x := range all {
		bs := tax.BranchTaxState(x.state, x.bgstn, companyGSTIN)
		switch {
		case x.gst == "":
			x.e.Reason = "No GSTIN was recorded when it was posted, so its registration is not known. It needs evidence and a separate approval."
		case len(x.gst) >= 2 && bs != "" && x.gst[:2] != bs:
			x.e.Reason = "Recorded under " + x.gst + ", but its branch is in " + tax.StateName(bs) + ", so the GSTIN is not one of that state."
		default:
			continue
		}
		out = append(out, x.e)
	}
	return out, nil
}

func loadGSTLines(q *req, tx pgx.Tx, g gstQuery, sales bool) ([]gstLine, error) {
	sql := `
		SELECT i.id, COALESCE(i.invoice_no, ''), i.invoice_date, COALESCE(i.customer->>'gstin', ''), COALESCE(i.customer->>'name', ''),
		       COALESCE(i.customer->>'stateCode', ''), i.place_of_supply, i.supply_type = 'inter', (i.total * 100)::bigint, false,
		       false, '', i.invoice_date, 0::bigint,
		       l.hsn_code, l.unit, (l.quantity * 1000)::bigint, (l.gst_rate * 100)::bigint,
		       (l.taxable * 100)::bigint, (l.igst * 100)::bigint, (l.cgst * 100)::bigint, (l.sgst * 100)::bigint
		  FROM sales_invoices i JOIN sales_invoice_lines l ON l.invoice_id = i.id
		 WHERE i.status = 'posted' AND i.deleted_at IS NULL AND i.invoice_date BETWEEN $1 AND $2 AND i.invoice_date >= DATE '2017-07-01' AND i.company_id = $4 AND COALESCE(i.gstin, '') = ANY($3) AND i.branch_id = ANY($5)
		UNION ALL
		SELECT p.id, p.sale_no, p.sale_date, p.customer_gstin, p.customer_name, COALESCE(NULLIF(left(p.customer_gstin, 2), ''), p.place_of_supply),
		       p.place_of_supply, p.igst <> 0 OR p.place_of_supply <> $6, (p.total * 100)::bigint, false,
		       false, '', p.sale_date, 0::bigint,
		       l.hsn_code, l.unit, (l.quantity * 1000)::bigint, (l.gst_rate * 100)::bigint,
		       (l.taxable * 100)::bigint, (l.igst * 100)::bigint, (l.cgst * 100)::bigint, (l.sgst * 100)::bigint
		  FROM pos_sales p JOIN pos_sale_lines l ON l.sale_id = p.id
		 WHERE p.status = 'posted' AND p.sale_date BETWEEN $1 AND $2 AND p.sale_date >= DATE '2017-07-01' AND p.company_id = $4 AND COALESCE(p.gstin, '') = ANY($3) AND p.branch_id = ANY($5)
		UNION ALL
		SELECT r.id, r.return_no, r.return_date, r.customer_gstin, r.customer_name, COALESCE(NULLIF(left(r.customer_gstin, 2), ''), r.place_of_supply),
		       r.place_of_supply, r.igst <> 0 OR r.place_of_supply <> $6, (r.total * 100)::bigint, false,
		       true, p.sale_no, p.sale_date, (p.total * 100)::bigint,
		       l.hsn_code, l.unit, (l.quantity * 1000)::bigint, (l.gst_rate * 100)::bigint,
		       (l.taxable * 100)::bigint, (l.igst * 100)::bigint, (l.cgst * 100)::bigint, (l.sgst * 100)::bigint
		  FROM pos_returns r JOIN pos_return_lines l ON l.return_id = r.id JOIN pos_sales p ON p.id = r.sale_id
		 WHERE r.status = 'posted' AND r.return_date BETWEEN $1 AND $2 AND p.sale_date >= DATE '2017-07-01' AND r.company_id = $4 AND COALESCE(r.gstin, '') = ANY($3) AND r.branch_id = ANY($5)
		UNION ALL
		SELECT n.id, COALESCE(n.note_no, ''), n.note_date, COALESCE(n.party->>'gstin', ''), COALESCE(n.party->>'name', ''),
		       COALESCE(n.party->>'stateCode', ''), n.place_of_supply, n.supply_type = 'inter', (n.total * 100)::bigint, false,
		       true, COALESCE(i.invoice_no, ''), i.invoice_date, (i.total * 100)::bigint,
		       l.hsn_code, l.unit, (l.quantity * 1000)::bigint, (l.gst_rate * 100)::bigint,
		       (l.taxable * 100)::bigint, (l.igst * 100)::bigint, (l.cgst * 100)::bigint, (l.sgst * 100)::bigint
		  FROM notes n JOIN note_lines l ON l.note_id = n.id JOIN sales_invoices i ON i.id = n.invoice_id
		 WHERE n.kind = 'credit_note' AND n.status = 'posted' AND n.deleted_at IS NULL AND n.note_date BETWEEN $1 AND $2
		   AND i.invoice_date >= DATE '2017-07-01' AND n.company_id = $4 AND COALESCE(n.gstin, '') = ANY($3) AND n.branch_id = ANY($5)
		UNION ALL
		SELECT d.id, d.doc_no, d.doc_date, COALESCE(d.to_gstin, ''), tb.name,
		       left(COALESCE(d.to_gstin, ''), 2), left(COALESCE(d.to_gstin, ''), 2), true,
		       ((d.igst + (SELECT sum(x.value) FROM stock_doc_lines x WHERE x.doc_id = d.id)) * 100)::bigint, false,
		       false, '', d.doc_date, 0::bigint,
		       COALESCE(l.hsn_code, ''), it.unit, (abs(l.qty) * 1000)::bigint, (COALESCE(l.gst_rate, 0) * 100)::bigint,
		       (l.value * 100)::bigint, (l.igst * 100)::bigint, 0::bigint, 0::bigint
		  FROM stock_docs d JOIN stock_doc_lines l ON l.doc_id = d.id JOIN items it ON it.id = l.item_id
		  JOIN branches tb ON tb.id = d.to_branch_id
		 WHERE d.kind = 'transfer' AND d.supply_type = 'inter' AND d.status = 'posted' AND d.deleted_at IS NULL
		   AND d.doc_date BETWEEN $1 AND $2 AND d.doc_date >= DATE '2017-07-01' AND d.company_id = $4 AND COALESCE(NULLIF(d.from_gstin, ''), d.gstin, '') = ANY($3) AND d.branch_id = ANY($5)
		 ORDER BY 3, 2, 15`
	if !sales {
		sql = `
		SELECT i.id, COALESCE(i.bill_no, ''), i.bill_date, COALESCE(i.supplier->>'gstin', ''), COALESCE(i.supplier->>'name', ''),
		       COALESCE(i.supplier->>'stateCode', ''), i.place_of_supply, i.supply_type = 'inter', (i.total * 100)::bigint, i.reverse_charge,
		       false, '', i.bill_date, 0::bigint,
		       l.hsn_code, l.unit, (l.quantity * 1000)::bigint, (l.gst_rate * 100)::bigint,
		       (l.taxable * 100)::bigint, (l.igst * 100)::bigint, (l.cgst * 100)::bigint, (l.sgst * 100)::bigint
		  FROM purchase_bills i JOIN purchase_bill_lines l ON l.bill_id = i.id
		 WHERE i.status = 'posted' AND i.deleted_at IS NULL AND i.bill_date BETWEEN $1 AND $2 AND i.supplier_invoice_date >= DATE '2017-07-01' AND i.company_id = $4 AND COALESCE(i.gstin, '') = ANY($3) AND i.branch_id = ANY($5)
		UNION ALL
		SELECT n.id, COALESCE(n.note_no, ''), n.note_date, COALESCE(n.party->>'gstin', ''), COALESCE(n.party->>'name', ''),
		       COALESCE(n.party->>'stateCode', ''), n.place_of_supply, n.supply_type = 'inter', (n.total * 100)::bigint, n.reverse_charge,
		       true, COALESCE(i.bill_no, ''), i.bill_date, (i.total * 100)::bigint,
		       l.hsn_code, l.unit, (l.quantity * 1000)::bigint, (l.gst_rate * 100)::bigint,
		       (l.taxable * 100)::bigint, (l.igst * 100)::bigint, (l.cgst * 100)::bigint, (l.sgst * 100)::bigint
		  FROM notes n JOIN note_lines l ON l.note_id = n.id JOIN purchase_bills i ON i.id = n.bill_id
		 WHERE n.kind = 'debit_note' AND n.status = 'posted' AND n.deleted_at IS NULL AND n.note_date BETWEEN $1 AND $2
		   AND i.supplier_invoice_date >= DATE '2017-07-01' AND n.company_id = $4 AND COALESCE(n.gstin, '') = ANY($3) AND n.branch_id = ANY($5)
		UNION ALL
		SELECT d.id, d.doc_no, d.received_date, COALESCE(d.from_gstin, ''), fb.name,
		       left(COALESCE(d.from_gstin, ''), 2), left(COALESCE(d.to_gstin, ''), 2), true,
		       ((d.igst + (SELECT sum(x.value) FROM stock_doc_lines x WHERE x.doc_id = d.id)) * 100)::bigint, false,
		       false, '', d.received_date, 0::bigint,
		       COALESCE(l.hsn_code, ''), it.unit, (abs(l.qty) * 1000)::bigint, (COALESCE(l.gst_rate, 0) * 100)::bigint,
		       (l.value * 100)::bigint, (l.igst * 100)::bigint, 0::bigint, 0::bigint
		  FROM stock_docs d JOIN stock_doc_lines l ON l.doc_id = d.id JOIN items it ON it.id = l.item_id
		  JOIN branches fb ON fb.id = d.branch_id
		 WHERE d.kind = 'transfer' AND d.supply_type = 'inter' AND d.status = 'posted' AND d.deleted_at IS NULL
		   AND d.received_at IS NOT NULL AND d.received_date BETWEEN $1 AND $2 AND d.doc_date >= DATE '2017-07-01' AND d.company_id = $4 AND COALESCE(d.to_gstin, '') = ANY($3) AND d.to_branch_id = ANY($5)
		 ORDER BY 3, 2, 15`
	}
	// DUET-FIX 07: a document counts in the return of the registration it was issued under ($3),
	// recorded when it was posted, never in another registration of the same state.
	args := []any{g.from, g.to, g.match(), g.company, g.stateBranches}
	if sales {
		args = append(args, g.state) // the state of the return: a counter sale supplied elsewhere is inter-state
	}
	rows, err := tx.Query(q.ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (gstLine, error) {
		var l gstLine
		err := row.Scan(&l.docID, &l.number, &l.date, &l.partyGSTIN, &l.partyName, &l.partyState, &l.pos, &l.inter, &l.value, &l.reverse,
			&l.note, &l.origNo, &l.origDate, &l.origValue,
			&l.hsn, &l.unit, &l.qty, &l.rate, &l.taxable, &l.igst, &l.cgst, &l.sgst)
		return l, err
	})
}

// notesByRate is invoicesByRate for credit notes, with the invoice each one reduces.
func notesByRate(lines []gstLine, urType func(gstLine) string) []gstNote {
	invs := invoicesByRate(lines, nil)
	out := make([]gstNote, len(invs))
	first := map[string]gstLine{}
	for _, l := range lines {
		if _, ok := first[l.number]; !ok {
			first[l.number] = l
		}
	}
	for i, inv := range invs {
		l := first[inv.Number]
		out[i] = gstNote{gstInvoice: inv, NoteType: "C", OrigNumber: l.origNo, OrigDate: l.origDate.Format(tax.DateLayout)}
		if urType != nil {
			out[i].URType = urType(l)
		}
	}
	return out
}

// invoicesByRate groups lines into invoices with a row per rate, in the order they came.
func invoicesByRate(lines []gstLine, typ func(gstLine) string) []gstInvoice {
	out := []gstInvoice{}
	pos := map[uuid.UUID]int{}
	rates := map[uuid.UUID]map[int64]*amt{}
	order := map[uuid.UUID][]int64{}
	for _, l := range lines {
		if _, ok := pos[l.docID]; !ok {
			inv := gstInvoice{GSTIN: l.partyGSTIN, Name: l.partyName, Number: l.number, Date: l.date.Format(tax.DateLayout),
				Value: tax.Money(l.value), POS: l.pos, POSName: tax.StateName(l.pos)}
			if typ != nil {
				inv.Type = typ(l)
			}
			out = append(out, inv)
			pos[l.docID] = len(out) - 1
			rates[l.docID] = map[int64]*amt{}
		}
		a, ok := rates[l.docID][l.rate]
		if !ok {
			a = &amt{}
			rates[l.docID][l.rate] = a
			order[l.docID] = append(order[l.docID], l.rate)
		}
		a.add(l.amt)
	}
	for id, i := range pos {
		rs := order[id]
		sort.Slice(rs, func(a, b int) bool { return rs[a] < rs[b] })
		for _, r := range rs {
			out[i].Rows = append(out[i].Rows, rateRow{Rate: rateLabel(r), gstAmounts: rates[id][r].out()})
		}
	}
	return out
}

func buildGSTR1(sales []gstLine, docs []docRow) gstr1 {
	var b2b, b2cl, exports, cdnr, cdnur []gstLine
	type csKey struct {
		pos   string
		inter bool
		rate  int64
	}
	cs := map[csKey]*amt{}
	nilAmt := map[string]int64{}
	type hKey struct {
		b2b       bool
		hsn, unit string
		rate      int64
	}
	hsn := map[hKey]*struct {
		qty, value int64
		amt
	}{}
	summary := map[string]gstAmountsCount{}
	counted := map[string]map[uuid.UUID]bool{}
	sum := map[string]*amt{}
	tally := func(section string, l gstLine) {
		if counted[section] == nil {
			counted[section], sum[section] = map[uuid.UUID]bool{}, &amt{}
		}
		if !l.note || section == "cdnr" || section == "cdnur" {
			counted[section][l.docID] = true
			sum[section].add(l.amt)
		} else {
			sum[section].add(l.s()) // a credit note netted off B2C small or nil rated supplies
		}
	}
	for _, l := range sales {
		registered := l.partyGSTIN != ""
		k := hKey{b2b: registered && l.pos != "96", hsn: l.hsn, unit: l.unit, rate: l.rate}
		hr, ok := hsn[k]
		if !ok {
			hr = &struct {
				qty, value int64
				amt
			}{}
			hsn[k] = hr
		}
		if l.note {
			hr.qty -= l.qty
			hr.value -= l.taxable + l.tax()
		} else {
			hr.qty += l.qty
			hr.value += l.taxable + l.tax()
		}
		hr.add(l.s())
		if l.note {
			switch {
			case registered && l.pos != "96":
				cdnr = append(cdnr, l)
				tally("cdnr", l)
				continue
			case l.pos == "96" || (l.inter && l.origValue > b2clLimit(l.origDate)):
				cdnur = append(cdnur, l)
				tally("cdnur", l)
				continue
			}
		}
		switch {
		case l.pos == "96":
			exports = append(exports, l)
			tally("exports", l)
		case l.rate == 0:
			d := map[[2]bool]string{{true, true}: "inter_reg", {true, false}: "inter_unreg", {false, true}: "intra_reg", {false, false}: "intra_unreg"}[[2]bool{l.inter, registered}]
			nilAmt[d] += l.s().taxable
			tally("nil", l)
		case registered:
			b2b = append(b2b, l)
			tally("b2b", l)
		case l.inter && l.value > b2clLimit(l.date):
			b2cl = append(b2cl, l)
			tally("b2cl", l)
		default:
			k := csKey{l.pos, l.inter, l.rate}
			if cs[k] == nil {
				cs[k] = &amt{}
			}
			cs[k].add(l.s())
			tally("b2cs", l)
		}
	}
	out := gstr1{
		B2B:     invoicesByRate(b2b, nil),
		B2CL:    invoicesByRate(b2cl, nil),
		Exports: invoicesByRate(exports, func(gstLine) string { return "WOPAY" }), // WPAY below when tax was charged
		CDNR:    notesByRate(cdnr, nil),
		CDNUR: notesByRate(cdnur, func(l gstLine) string {
			switch {
			case l.pos != "96":
				return "B2CL"
			case l.igst > 0:
				return "EXPWP"
			}
			return "EXPWOP"
		}),
		B2CS: []b2csRow{}, Docs: docs, HSN: map[string][]hsnRow{"b2b": {}, "b2c": {}}, Summary: summary,
	}
	for i := range out.Exports {
		for _, r := range out.Exports[i].Rows {
			if r.IGST != "0.00" {
				out.Exports[i].Type = "WPAY"
			}
		}
	}
	keys := make([]csKey, 0, len(cs))
	for k := range cs {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].pos != keys[j].pos {
			return keys[i].pos < keys[j].pos
		}
		return keys[i].rate < keys[j].rate
	})
	for _, k := range keys {
		out.B2CS = append(out.B2CS, b2csRow{POS: k.pos, POSName: tax.StateName(k.pos), Inter: k.inter, Rate: rateLabel(k.rate), gstAmounts: cs[k].out()})
	}
	for _, d := range []struct{ key, label string }{
		{"inter_reg", "Inter-state supplies to registered persons"}, {"intra_reg", "Intra-state supplies to registered persons"},
		{"inter_unreg", "Inter-state supplies to unregistered persons"}, {"intra_unreg", "Intra-state supplies to unregistered persons"},
	} {
		out.Nil = append(out.Nil, nilRow{Description: d.label, NilRated: tax.Money(nilAmt[d.key]), Exempted: "0.00", NonGST: "0.00"})
	}
	hk := make([]hKey, 0, len(hsn))
	for k := range hsn {
		hk = append(hk, k)
	}
	sort.Slice(hk, func(i, j int) bool {
		if hk[i].hsn != hk[j].hsn {
			return hk[i].hsn < hk[j].hsn
		}
		if hk[i].rate != hk[j].rate {
			return hk[i].rate < hk[j].rate
		}
		return hk[i].unit < hk[j].unit
	})
	for _, k := range hk {
		v := hsn[k]
		row := hsnRow{HSN: k.hsn, Unit: k.unit, Rate: rateLabel(k.rate), Quantity: qtyLabel(v.qty), Value: tax.Money(v.value), gstAmounts: v.amt.out()}
		if k.b2b {
			out.HSN["b2b"] = append(out.HSN["b2b"], row)
		} else {
			out.HSN["b2c"] = append(out.HSN["b2c"], row)
		}
	}
	for _, s := range []string{"b2b", "b2cl", "b2cs", "exports", "nil", "cdnr", "cdnur"} {
		c := gstAmountsCount{gstAmounts: amt{}.out()}
		if sum[s] != nil {
			c = gstAmountsCount{Count: len(counted[s]), gstAmounts: sum[s].out()}
		}
		summary[s] = c
	}
	return out
}

// setOff uses input tax credit against the tax payable in the order sections 49 and 49A of the
// CGST Act set: integrated tax credit first, against integrated tax and then against central and
// state tax (where their own credit falls short first); then central tax credit against central
// tax and then integrated tax; then state tax credit against state tax and then integrated tax.
// Central and state tax credit are never used for each other. It returns what each credit paid of
// each head, [credit][head] with 0 integrated, 1 central, 2 state.
func setOff(payable, credit [3]int64) (used [3][3]int64, left [3]int64) {
	due, cr := payable, credit
	take := func(c, h int, limit int64) {
		n := min(cr[c], due[h], limit)
		if n <= 0 {
			return
		}
		used[c][h] += n
		cr[c] -= n
		due[h] -= n
	}
	const all = int64(1) << 62
	take(0, 0, all)
	// Integrated tax credit left over goes where central or state tax credit cannot cover, then to the rest.
	take(0, 1, max(due[1]-cr[1], 0))
	take(0, 2, max(due[2]-cr[2], 0))
	take(0, 1, all)
	take(0, 2, all)
	take(1, 1, all)
	take(1, 0, all)
	take(2, 2, all)
	take(2, 0, all)
	return used, cr
}

func buildGSTR3B(sales, purchases []gstLine) gstr3b {
	return buildGSTR3BFrom(sales, purchases, [3]int64{})
}

// buildGSTR3BFrom works out GSTR-3B with credit brought forward from earlier months, [igst, cgst, sgst].
func buildGSTR3BFrom(sales, purchases []gstLine, bf [3]int64) gstr3b {
	var a, b, c, d amt
	type p struct{ taxable, igst int64 }
	inter := map[string]*p{}
	for _, l := range sales {
		l.amt = l.s() // a credit note takes away
		switch {
		case l.pos == "96":
			b.add(l.amt)
		case l.rate == 0:
			c.taxable += l.taxable
		default:
			a.add(l.amt)
			if l.partyGSTIN == "" && l.inter {
				if inter[l.pos] == nil {
					inter[l.pos] = &p{}
				}
				inter[l.pos].taxable += l.taxable
				inter[l.pos].igst += l.igst
			}
		}
	}
	var imports, rcm, other amt
	var exInter, exIntra int64
	for _, l := range purchases {
		l.amt = l.s() // a debit note takes away
		switch {
		case l.reverse:
			d.add(l.amt)
			rcm.add(amt{igst: l.igst, cgst: l.cgst, sgst: l.sgst})
		case l.partyState == "96":
			imports.add(amt{igst: l.igst})
		default:
			other.add(amt{igst: l.igst, cgst: l.cgst, sgst: l.sgst})
		}
		if l.rate == 0 && !l.reverse {
			if l.inter {
				exInter += l.taxable
			} else {
				exIntra += l.taxable
			}
		}
	}
	out := gstr3b{
		Outward: []gstr3bRow{
			{"3.1(a)", "Outward taxable supplies (other than zero rated, nil rated and exempted)", a.out()},
			{"3.1(b)", "Outward taxable supplies (zero rated)", amt{taxable: b.taxable, igst: b.igst}.out()},
			{"3.1(c)", "Other outward supplies (nil rated, exempted)", amt{taxable: c.taxable}.out()},
			{"3.1(d)", "Inward supplies (liable to reverse charge)", d.out()},
			{"3.1(e)", "Non-GST outward supplies", amt{}.out()},
		},
		ITC: []gstr3bRow{
			{"4(A)(1)", "Import of goods", imports.out()},
			{"4(A)(2)", "Import of services", amt{}.out()},
			{"4(A)(3)", "Inward supplies liable to reverse charge (other than 1 and 2 above)", rcm.out()},
			{"4(A)(4)", "Inward supplies from ISD", amt{}.out()},
			{"4(A)(5)", "All other ITC", other.out()},
		},
		ITCReversed: []gstr3bRow{
			{"4(B)(1)", "As per rules 38, 42 and 43 of CGST Rules and section 17(5)", amt{}.out()},
			{"4(B)(2)", "Others", amt{}.out()},
		},
		InterStateB2C: []posRow{},
	}
	var net amt
	net.add(imports)
	net.add(rcm)
	net.add(other)
	net.taxable = 0
	out.NetITC = net.out()
	out.InwardExempt = append(out.InwardExempt, struct {
		Label string `json:"label"`
		Inter string `json:"inter"`
		Intra string `json:"intra"`
	}{"From a supplier under composition scheme, exempt and nil rated supply", tax.Money(exInter), tax.Money(exIntra)}, struct {
		Label string `json:"label"`
		Inter string `json:"inter"`
		Intra string `json:"intra"`
	}{"Non-GST supply", "0.00", "0.00"})
	codes := make([]string, 0, len(inter))
	for k := range inter {
		codes = append(codes, k)
	}
	sort.Strings(codes)
	for _, k := range codes {
		out.InterStateB2C = append(out.InterStateB2C, posRow{POS: k, POSName: tax.StateName(k), Taxable: tax.Money(inter[k].taxable), IGST: tax.Money(inter[k].igst)})
	}
	payable := [3]int64{a.igst + b.igst, a.cgst, a.sgst}
	credit := [3]int64{net.igst + bf[0], net.cgst + bf[1], net.sgst + bf[2]}
	out.BroughtForward = amt{igst: bf[0], cgst: bf[1], sgst: bf[2]}.out()
	used, left := setOff(payable, credit)
	rc := [3]int64{rcm.igst, rcm.cgst, rcm.sgst}
	var cashAll int64
	for h, head := range []string{"Integrated tax", "Central tax", "State/UT tax"} {
		paid := used[0][h] + used[1][h] + used[2][h]
		cash := payable[h] - paid
		cashAll += cash + rc[h]
		out.Payment = append(out.Payment, taxPaymentRow{Head: head, Payable: tax.Money(payable[h]), ByIGST: tax.Money(used[0][h]),
			ByCGST: tax.Money(used[1][h]), BySGST: tax.Money(used[2][h]), Cash: tax.Money(cash), RCM: tax.Money(rc[h]), CashTotal: tax.Money(cash + rc[h])})
	}
	out.Payment = append(out.Payment, taxPaymentRow{Head: "Cess", Payable: "0.00", ByIGST: "0.00", ByCGST: "0.00", BySGST: "0.00", Cash: "0.00", RCM: "0.00", CashTotal: "0.00"})
	out.CreditLeft = amt{igst: left[0], cgst: left[1], sgst: left[2]}.out()
	out.CashTotal = tax.Money(cashAll)
	return out
}

// documentsIssued counts the invoice numbers of the month by series, cancelled ones included.
func documentsIssued(q *req, tx pgx.Tx, g gstQuery) ([]docRow, error) {
	rows, err := tx.Query(q.ctx, `
		SELECT 'Invoices for outward supply', invoice_no, status FROM sales_invoices
		 WHERE status IN ('posted','cancelled') AND invoice_no IS NOT NULL AND deleted_at IS NULL
		   AND invoice_date BETWEEN $1 AND $2 AND company_id = $4 AND COALESCE(gstin, '') = ANY($3) AND branch_id = ANY($5)
		UNION ALL
		SELECT 'Invoices for outward supply', sale_no, status FROM pos_sales
		 WHERE sale_date BETWEEN $1 AND $2 AND company_id = $4 AND COALESCE(gstin, '') = ANY($3) AND branch_id = ANY($5)
		UNION ALL
		SELECT 'Credit note', return_no, status FROM pos_returns
		 WHERE return_date BETWEEN $1 AND $2 AND company_id = $4 AND COALESCE(gstin, '') = ANY($3) AND branch_id = ANY($5)
		UNION ALL
		SELECT 'Credit note', note_no, status FROM notes
		 WHERE kind = 'credit_note' AND status IN ('posted','cancelled') AND note_no IS NOT NULL AND deleted_at IS NULL
		   AND note_date BETWEEN $1 AND $2 AND company_id = $4 AND COALESCE(gstin, '') = ANY($3) AND branch_id = ANY($5)
		UNION ALL
		SELECT 'Invoices for outward supply', doc_no, status FROM stock_docs
		 WHERE kind = 'transfer' AND supply_type = 'inter' AND status IN ('posted','cancelled') AND doc_no IS NOT NULL
		   AND deleted_at IS NULL AND doc_date BETWEEN $1 AND $2 AND company_id = $4 AND COALESCE(NULLIF(from_gstin, ''), gstin, '') = ANY($3) AND branch_id = ANY($5)
		ORDER BY 1 DESC, 2`, g.from, g.to, g.match(), g.company, g.stateBranches)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type acc struct {
		row        docRow
		lo, hi     int
		loNo, hiNo string
	}
	series := map[string]*acc{}
	var order []string
	for rows.Next() {
		var nature, no, status string
		if err := rows.Scan(&nature, &no, &status); err != nil {
			return nil, err
		}
		i := strings.LastIndex(no, "/")
		prefix, n := no[:i+1], 0
		if v, err := strconv.Atoi(no[i+1:]); err == nil {
			n = v
		}
		a, ok := series[prefix]
		if !ok {
			a = &acc{row: docRow{Nature: nature, Series: prefix}, lo: n, hi: n, loNo: no, hiNo: no}
			series[prefix] = a
			order = append(order, prefix)
		}
		if n < a.lo {
			a.lo, a.loNo = n, no
		}
		if n > a.hi {
			a.hi, a.hiNo = n, no
		}
		a.row.Total++
		if status == "cancelled" {
			a.row.Cancelled++
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []docRow{}
	for _, p := range order {
		a := series[p]
		a.row.From, a.row.To, a.row.Net = a.loNo, a.hiNo, a.row.Total-a.row.Cancelled
		out = append(out, a.row)
	}
	return out, nil
}

func (h *Handler) gstReturns(q *req, g gstQuery, a authz.Action) (gstr1, gstr3b, error) {
	var r1 gstr1
	var r3 gstr3b
	err := h.tx(q, resGST, a, func(tx pgx.Tx) error {
		sales, err := loadGSTLines(q, tx, g, true)
		if err != nil {
			return err
		}
		purchases, err := loadGSTLines(q, tx, g, false)
		if err != nil {
			return err
		}
		docs, err := documentsIssued(q, tx, g)
		if err != nil {
			return err
		}
		bf, err := creditBroughtForward(q, tx, g)
		if err != nil {
			return err
		}
		r1, r3 = buildGSTR1(sales, docs), buildGSTR3BFrom(sales, purchases, bf)
		return nil
	})
	return r1, r3, err
}

// gstHolds is what holds a registration's final return (DUET-FIX 07): documents of the company and
// period whose registration is not known, and a state opening credit that cannot be split between
// two registrations.
func (h *Handler) gstHolds(q *req, g gstQuery, a authz.Action) ([]gstException, error) {
	var out []gstException
	err := h.tx(q, resGST, a, func(tx pgx.Tx) error {
		var err error
		if out, err = gstExceptions(q, tx, g); err != nil {
			return err
		}
		if g.stateRegs > 1 {
			opening, _, _, err := loadOpeningCredit(q, tx, g.state)
			if err != nil {
				return err
			}
			if opening != nil {
				out = append(out, gstException{Kind: "Opening credit", Date: opening.Month + "-01", Reason: "The opening credit is set for " +
					tax.StateName(g.state) + ", which has more than one registration, so it is left out until it is set per registration."})
			}
		}
		return nil
	})
	return out, err
}

// heldError refuses a final return while something holds it; the preview still shows the figures.
func heldError(g gstQuery, holds []gstException) error {
	return conflict("attribution_exceptions", fmt.Sprintf("%d item(s) of this company in %s have no known registration, so the final return for %s is held. "+
		"The GST returns page lists them; each needs evidence and a separate approval to give it one registration.",
		len(holds), g.month, g.gstin))
}

func (h *Handler) gst(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	g, states, err := h.gstScope(q, r, authz.View)
	if err != nil {
		fail(w, r, err)
		return
	}
	r1, r3, err := h.gstReturns(q, g, authz.View)
	if err != nil {
		fail(w, r, err)
		return
	}
	var opening *openingCredit
	if err := h.tx(q, resGST, authz.View, func(tx pgx.Tx) error {
		var err error
		opening, _, _, err = loadOpeningCredit(q, tx, g.state)
		return err
	}); err != nil {
		fail(w, r, err)
		return
	}
	holds, err := h.gstHolds(q, g, authz.View)
	if err != nil {
		fail(w, r, err)
		return
	}
	if g.stateRegs > 1 {
		opening = nil // shown as a hold instead, never applied to two registrations
	}
	due1 := g.to.AddDate(0, 0, 11) // GSTR-1 by the 11th of the next month
	due3 := g.to.AddDate(0, 0, 20) // GSTR-3B by the 20th for monthly filers
	httpx.JSON(w, http.StatusOK, map[string]any{
		"month": g.month, "from": g.from.Format(tax.DateLayout), "to": g.to.Format(tax.DateLayout), "state": g.state,
		"gstin": g.gstin, "branches": g.branchName, "states": states, "gstr1": r1, "gstr3b": r3,
		"due":   map[string]string{"gstr1": due1.Format(tax.DateLayout), "gstr3b": due3.Format(tax.DateLayout)},
		"today": tax.Today().Format(tax.DateLayout),
		"can": map[string]bool{"download": anywhere(q.scope, resGST, authz.Download),
			"editOpening": anywhere(q.scope, resGST, authz.Edit)},
		"openingCredit": opening,
		"exceptions":    holds,
		"final":         len(holds) == 0 && g.gstin != "",
	})
}

// exportGST writes one return as CSV, a section after another: ?return=gstr1|gstr3b.
func (h *Handler) exportGST(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	which := r.URL.Query().Get("return")
	if which != "gstr1" && which != "gstr3b" {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", map[string]string{"return": "Use gstr1 or gstr3b."})
		return
	}
	g, _, err := h.gstScope(q, r, authz.Download)
	if err != nil {
		fail(w, r, err)
		return
	}
	holds, err := h.gstHolds(q, g, authz.Download)
	if err != nil {
		fail(w, r, err)
		return
	}
	if len(holds) > 0 {
		fail(w, r, heldError(g, holds))
		return
	}
	r1, r3, err := h.gstReturns(q, g, authz.Download)
	if err != nil {
		fail(w, r, err)
		return
	}
	if r.URL.Query().Get("format") == "json" {
		h.exportGSTR1File(w, r, q, g, which, r1)
		return
	}
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF})
	cw := tax.NewCSVWriter(&buf)
	row := func(cells ...string) { _ = cw.Write(cells) }
	gstin := g.gstin
	if gstin == "" {
		gstin = "(no GSTIN on record for " + tax.StateName(g.state) + ")"
	}
	pos := func(code string) string { return code + "-" + tax.StateName(code) }
	if which == "gstr1" {
		row("GSTR-1", gstin, g.month)
		row()
		row("4A B2B invoices")
		row("GSTIN of recipient", "Receiver name", "Invoice number", "Invoice date", "Invoice value", "Place of supply", "Reverse charge", "Invoice type", "Rate", "Taxable value", "Integrated tax", "Central tax", "State/UT tax", "Cess")
		for _, inv := range r1.B2B {
			for _, x := range inv.Rows {
				row(inv.GSTIN, tax.SafeCell(inv.Name), inv.Number, inv.Date, inv.Value, pos(inv.POS), "N", "Regular B2B", x.Rate, x.Taxable, x.IGST, x.CGST, x.SGST, x.Cess)
			}
		}
		row()
		row("5 B2C large invoices")
		row("Invoice number", "Invoice date", "Invoice value", "Place of supply", "Rate", "Taxable value", "Integrated tax", "Cess")
		for _, inv := range r1.B2CL {
			for _, x := range inv.Rows {
				row(inv.Number, inv.Date, inv.Value, pos(inv.POS), x.Rate, x.Taxable, x.IGST, x.Cess)
			}
		}
		row()
		row("7 B2C small")
		row("Type", "Place of supply", "Rate", "Taxable value", "Integrated tax", "Central tax", "State/UT tax", "Cess")
		for _, x := range r1.B2CS {
			row("OE", pos(x.POS), x.Rate, x.Taxable, x.IGST, x.CGST, x.SGST, x.Cess)
		}
		row()
		row("6A Exports")
		row("Export type", "Invoice number", "Invoice date", "Invoice value", "Port code", "Shipping bill number", "Shipping bill date", "Rate", "Taxable value", "Integrated tax", "Cess")
		for _, inv := range r1.Exports {
			for _, x := range inv.Rows {
				row(inv.Type, inv.Number, inv.Date, inv.Value, "", "", "", x.Rate, x.Taxable, x.IGST, x.Cess)
			}
		}
		row()
		row("9B Credit notes, registered (CDNR)")
		row("GSTIN of recipient", "Receiver name", "Note number", "Note date", "Note type", "Original invoice", "Original invoice date",
			"Place of supply", "Note value", "Rate", "Taxable value", "Integrated tax", "Central tax", "State/UT tax", "Cess")
		for _, n := range r1.CDNR {
			for _, x := range n.Rows {
				row(n.GSTIN, tax.SafeCell(n.Name), n.Number, n.Date, n.NoteType, n.OrigNumber, n.OrigDate, pos(n.POS), n.Value, x.Rate,
					x.Taxable, x.IGST, x.CGST, x.SGST, x.Cess)
			}
		}
		row()
		row("9B Credit notes, unregistered (CDNUR)")
		row("UR type", "Note number", "Note date", "Note type", "Original invoice", "Original invoice date", "Place of supply",
			"Note value", "Rate", "Taxable value", "Integrated tax", "Cess")
		for _, n := range r1.CDNUR {
			for _, x := range n.Rows {
				row(n.URType, n.Number, n.Date, n.NoteType, n.OrigNumber, n.OrigDate, pos(n.POS), n.Value, x.Rate, x.Taxable, x.IGST, x.Cess)
			}
		}
		row()
		row("8 Nil rated, exempted and non-GST supplies")
		row("Description", "Nil rated", "Exempted", "Non-GST")
		for _, x := range r1.Nil {
			row(x.Description, x.NilRated, x.Exempted, x.NonGST)
		}
		for _, k := range []string{"b2b", "b2c"} {
			row()
			row("12 HSN summary, " + strings.ToUpper(k))
			row("HSN", "UQC", "Total quantity", "Total value", "Rate", "Taxable value", "Integrated tax", "Central tax", "State/UT tax", "Cess")
			for _, x := range r1.HSN[k] {
				row(x.HSN, tax.SafeCell(x.Unit), x.Quantity, x.Value, x.Rate, x.Taxable, x.IGST, x.CGST, x.SGST, x.Cess)
			}
		}
		row()
		row("13 Documents issued")
		row("Nature of document", "From", "To", "Total number", "Cancelled", "Net issued")
		for _, x := range r1.Docs {
			row(x.Nature, x.From, x.To, strconv.Itoa(x.Total), strconv.Itoa(x.Cancelled), strconv.Itoa(x.Net))
		}
	} else {
		row("GSTR-3B", gstin, g.month)
		row()
		row("3.1 Outward supplies and inward supplies liable to reverse charge")
		row("Nature of supplies", "Taxable value", "Integrated tax", "Central tax", "State/UT tax", "Cess")
		for _, x := range r3.Outward {
			row(x.Key+" "+x.Label, x.Taxable, x.IGST, x.CGST, x.SGST, x.Cess)
		}
		row()
		row("3.2 Inter-state supplies to unregistered persons")
		row("Place of supply", "Taxable value", "Integrated tax")
		for _, x := range r3.InterStateB2C {
			row(pos(x.POS), x.Taxable, x.IGST)
		}
		row()
		row("4 Eligible ITC")
		row("Details", "Integrated tax", "Central tax", "State/UT tax", "Cess")
		for _, x := range append(append([]gstr3bRow{}, r3.ITC...), r3.ITCReversed...) {
			row(x.Key+" "+x.Label, x.IGST, x.CGST, x.SGST, x.Cess)
		}
		row("4(C) Net ITC available", r3.NetITC.IGST, r3.NetITC.CGST, r3.NetITC.SGST, r3.NetITC.Cess)
		row("Credit brought forward from earlier months", r3.BroughtForward.IGST, r3.BroughtForward.CGST, r3.BroughtForward.SGST, "0.00")
		row()
		row("5 Exempt, nil rated and non-GST inward supplies")
		row("Nature of supplies", "Inter-state", "Intra-state")
		for _, x := range r3.InwardExempt {
			row(x.Label, x.Inter, x.Intra)
		}
		row()
		row("6.1 Payment of tax")
		row("Description", "Tax payable", "Paid through ITC: integrated", "Paid through ITC: central", "Paid through ITC: state/UT", "Tax paid in cash", "Reverse charge paid in cash")
		for _, x := range r3.Payment {
			row(x.Head, x.Payable, x.ByIGST, x.ByCGST, x.BySGST, x.Cash, x.RCM)
		}
		row("Total cash", r3.CashTotal)
		row("Credit carried forward to next month", r3.CreditLeft.IGST, r3.CreditLeft.CGST, r3.CreditLeft.SGST)
	}
	err = h.tx(q, resGST, authz.Download, func(tx pgx.Tx) error {
		q.audit(tx, "reports.gst_exported", "gst_return", "", map[string]any{"return": which, "month": g.month, "state": g.state, "gstin": g.gstin})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	cw.Flush()
	name := g.gstin
	if name == "" {
		name = g.state
	}
	sendCSV(w, fmt.Sprintf("%s-%s-%s.csv", which, name, strings.ReplaceAll(g.month, "-", "")), buf.Bytes())
}
