package finance

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/exportcap"
	"spjerp/internal/httpx"
	"spjerp/internal/ledger"
	"spjerp/internal/listcols"
	"spjerp/internal/partysnap"
	"spjerp/internal/tax"
	"spjerp/internal/taxref"
)

type allocationView struct {
	DocID       uuid.UUID `json:"docId"`
	Number      string    `json:"number"`
	Date        string    `json:"date"`
	DueDate     string    `json:"dueDate"`
	PartyRef    string    `json:"partyRef"`
	Total       string    `json:"total"`
	Paid        string    `json:"paid"`
	Outstanding string    `json:"outstanding"`
	Amount      string    `json:"amount"`
	Status      string    `json:"status"`
}

type paymentView struct {
	ID             uuid.UUID        `json:"id"`
	Kind           string           `json:"kind"`
	Number         *string          `json:"number"`
	Status         string           `json:"status"`
	Branch         ref              `json:"branch"`
	Party          ref              `json:"party"`
	PartyType      string           `json:"partyType"`
	Account        ref              `json:"account"`
	Date           string           `json:"date"`
	Amount         string           `json:"amount"`
	Mode           string           `json:"mode"`
	ModeLabel      string           `json:"modeLabel"`
	InstrumentNo   string           `json:"instrumentNo"`
	InstrumentDate string           `json:"instrumentDate"`
	Reference      string           `json:"reference"`
	Narration      string           `json:"narration"`
	TDSSection     string           `json:"tdsSection"`
	TDSLabel       string           `json:"tdsLabel"`
	TDSRate        string           `json:"tdsRate"`
	TDSBase        string           `json:"tdsBase"`
	TDSAmount      string           `json:"tdsAmount"`
	NetPaid        string           `json:"netPaid"` // what went through the cash or bank account
	PartyPAN       string           `json:"partyPan"`
	TDSCertificate string           `json:"tdsCertificate"`
	Allocations    []allocationView `json:"allocations"`
	Allocated      string           `json:"allocated"`
	Unallocated    string           `json:"unallocated"`
	Refunded       string           `json:"refunded"` // paid back by approved refund vouchers (DUET-FIX 03)
	Refunds        []refundView     `json:"refunds"`
	EntryID        *uuid.UUID       `json:"entryId"`
	ReversalID     *uuid.UUID       `json:"reversalId"`
	PrintCount     int              `json:"printCount"`
	Version        int              `json:"version"`
	CreatedBy      string           `json:"createdBy"`
	CreatedAt      time.Time        `json:"createdAt"`
	UpdatedBy      *string          `json:"updatedBy"`
	UpdatedAt      *time.Time       `json:"updatedAt"`
	PostedBy       *string          `json:"postedBy"`
	PostedAt       *time.Time       `json:"postedAt"`
	CancelledBy    *string          `json:"cancelledBy"`
	CancelledAt    *time.Time       `json:"cancelledAt"`
	CancelReason   *string          `json:"cancelReason"`
	// CancelDate is the day a cancellation took effect, when its reversal posts (BOUNCE-01);
	// empty for one cancelled before that change, reversed on the original date.
	CancelDate string          `json:"cancelDate"`
	Bounced    bool            `json:"bounced"`
	Can        map[string]bool `json:"can"`
	// PartySnapshot is the party's details saved with the payment (T50).
	PartySnapshot json.RawMessage `json:"partySnapshot"`
	legacyParty   bool
}

func (h *Handler) loadPayment(q *req, tx pgx.Tx, id uuid.UUID) (*paymentView, error) {
	v := &paymentView{}
	var amount int64
	err := tx.QueryRow(q.ctx, `
		SELECT p.id, p.kind, p.payment_no, p.status, b.id, b.code, b.name, p.party_id, p.party_name, p.party_type,
		       a.id, a.code, a.name, to_char(p.payment_date, 'YYYY-MM-DD'), p.amount::text, (p.amount * 100)::bigint, p.mode,
		       COALESCE(p.instrument_no, ''), COALESCE(to_char(p.instrument_date, 'YYYY-MM-DD'), ''), COALESCE(p.reference, ''), p.narration,
		       p.print_count, p.version, cu.full_name, p.created_at, uu.full_name, p.updated_at, pu.full_name, p.posted_at,
		       xu.full_name, p.cancelled_at, p.cancel_reason, COALESCE(to_char(p.cancel_effective_on, 'YYYY-MM-DD'), ''), p.bounced,
		       COALESCE(p.tds_section, ''), p.tds_rate::text, p.tds_base::text, p.tds_amount::text, (p.amount - p.tds_amount)::text,
		       CASE WHEN p.party_snapshot IS NULL THEN COALESCE(p.party_pan, s.pan, '') ELSE COALESCE(p.party_pan, '') END, COALESCE(p.tds_certificate, ''), p.party_snapshot
		  FROM payments p
		  LEFT JOIN suppliers s ON p.party_type = 'supplier' AND s.id = p.party_id
		  JOIN branches b    ON b.id = p.branch_id
		  JOIN accounts a    ON a.id = p.account_id
		  JOIN users cu      ON cu.id = p.created_by
		  LEFT JOIN users uu ON uu.id = p.updated_by
		  LEFT JOIN users pu ON pu.id = p.posted_by
		  LEFT JOIN users xu ON xu.id = p.cancelled_by
		 WHERE p.id = $1 AND p.deleted_at IS NULL`, id).
		Scan(&v.ID, &v.Kind, &v.Number, &v.Status, &v.Branch.ID, &v.Branch.Code, &v.Branch.Name, &v.Party.ID, &v.Party.Name, &v.PartyType,
			&v.Account.ID, &v.Account.Code, &v.Account.Name, &v.Date, &v.Amount, &amount, &v.Mode,
			&v.InstrumentNo, &v.InstrumentDate, &v.Reference, &v.Narration,
			&v.PrintCount, &v.Version, &v.CreatedBy, &v.CreatedAt, &v.UpdatedBy, &v.UpdatedAt, &v.PostedBy, &v.PostedAt,
			&v.CancelledBy, &v.CancelledAt, &v.CancelReason, &v.CancelDate, &v.Bounced,
			&v.TDSSection, &v.TDSRate, &v.TDSBase, &v.TDSAmount, &v.NetPaid, &v.PartyPAN, &v.TDSCertificate, &v.PartySnapshot)
	if err != nil {
		return nil, err
	}
	v.legacyParty = len(v.PartySnapshot) == 0
	v.PartySnapshot = partysnap.Whole(v.PartySnapshot, q.perms.Can(partysnap.Resource, authz.View))
	v.ModeLabel = paymentModes[v.Mode]
	if sec, ok := tdsSectionByCode(v.TDSSection); ok {
		v.TDSLabel = sec.Label
	}
	docType := map[string]string{"receipt": ledger.SourceSales, "payment": ledger.SourcePurchase}[v.Kind]
	allocs, err := readAllocations(q, tx, id)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(allocs))
	for i, a := range allocs {
		ids[i] = a.docID
	}
	docs, err := lockDocs(q, tx, docType, ids, false)
	if err != nil {
		return nil, err
	}
	var allocated int64
	v.Allocations = []allocationView{}
	for _, a := range allocs {
		d := docs[a.docID]
		allocated += a.amount
		v.Allocations = append(v.Allocations, allocationView{DocID: a.docID, Number: d.Number, Date: d.Date, DueDate: d.DueDate,
			PartyRef: d.PartyRef, Total: d.Total, Paid: d.Paid, Outstanding: d.Outstanding, Amount: tax.Money(a.amount), Status: d.status})
	}
	v.Refunds = []refundView{}
	rrows, err := tx.Query(q.ctx, `SELECT e.id, COALESCE(e.entry_no, ''), to_char(e.entry_date, 'YYYY-MM-DD'), e.status,
		(COALESCE((SELECT sum(l.debit + l.credit) FROM journal_lines l WHERE l.entry_id = e.id AND l.party_type IS NOT NULL), 0) * 100)::bigint
		FROM journal_entries e WHERE e.refund_payment_id = $1 AND e.deleted_at IS NULL AND e.status <> 'draft' ORDER BY e.entry_date, e.entry_no`, id)
	if err != nil {
		return nil, err
	}
	for rrows.Next() {
		var r refundView
		var amt int64
		if err := rrows.Scan(&r.ID, &r.Number, &r.Date, &r.Status, &amt); err != nil {
			rrows.Close()
			return nil, err
		}
		r.Amount = tax.Money(amt)
		v.Refunds = append(v.Refunds, r)
	}
	rrows.Close()
	if err := rrows.Err(); err != nil {
		return nil, err
	}
	// The refunded total counts every approved refund, also one at a branch the user cannot open; the
	// list above shows only the ones they can (DUET-FIX 03 correction).
	var refunded int64
	if err := tx.QueryRow(q.ctx, `SELECT (`+ledger.RefundedOf("$1::uuid")+` * 100)::bigint`, id).Scan(&refunded); err != nil {
		return nil, err
	}
	v.Allocated, v.Refunded, v.Unallocated = tax.Money(allocated), tax.Money(refunded), tax.Money(amount-allocated-refunded)
	rows, err := tx.Query(q.ctx, `SELECT id, reversal_of IS NOT NULL FROM journal_entries WHERE source = $1 AND source_id = $2`, ledger.SourcePayment, id)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var eid uuid.UUID
		var rev bool
		if err := rows.Scan(&eid, &rev); err != nil {
			rows.Close()
			return nil, err
		}
		if rev {
			v.ReversalID = &eid
		} else {
			v.EntryID = &eid
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	at := func(a authz.Action) bool { return q.perms.CanAt(resPayment, a, v.Branch.ID) }
	draft, posted := v.Status == "draft", v.Status == "posted"
	v.Can = map[string]bool{
		"edit": draft && at(authz.Edit), "delete": draft && at(authz.Delete), "approve": draft && at(authz.Approve),
		"cancel": posted && at(authz.Delete), "allocate": posted && at(authz.Edit), "print": at(authz.Print),
		"journal": v.EntryID != nil && q.perms.CanAt(resJournal, authz.Read, v.Branch.ID),
	}
	return v, nil
}

func (h *Handler) getPayment(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "paymentID")
	if !ok {
		return
	}
	q := begin(r)
	var v *paymentView
	err := h.tx(q, resPayment, authz.Read, func(tx pgx.Tx) (err error) {
		v, err = h.loadPayment(q, tx, id)
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, v)
}

func (h *Handler) printPayment(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "paymentID")
	if !ok {
		return
	}
	q := begin(r)
	var v *paymentView
	var company struct {
		LegalName string          `json:"legalName"`
		GSTIN     string          `json:"gstin"`
		Address   json.RawMessage `json:"address"`
	}
	var party struct {
		GSTIN   string          `json:"gstin"`
		Address json.RawMessage `json:"address"`
		State   string          `json:"state"`
	}
	var branchAddress json.RawMessage
	err := h.tx(q, resPayment, authz.Print, func(tx pgx.Tx) (err error) {
		if v, err = h.loadPayment(q, tx, id); err != nil {
			return err
		}
		if !v.Can["print"] {
			return forbidden("You cannot print payments and receipts at " + v.Branch.Name + ".")
		}
		if err := tx.QueryRow(q.ctx, `
			SELECT c.legal_name, COALESCE(c.tax_id, ''),
			       COALESCE((SELECT h.address FROM branches h WHERE h.company_id = c.id AND h.kind = 'head_office' AND h.is_active LIMIT 1), '{}'),
			       COALESCE((SELECT b.address FROM branches b WHERE b.id = $2), '{}')
			  FROM companies c WHERE c.id = $1`, q.company, v.Branch.ID).Scan(&company.LegalName, &company.GSTIN, &company.Address, &branchAddress); err != nil {
			return err
		}
		if !v.legacyParty {
			return json.Unmarshal(v.PartySnapshot, &party)
		}
		// A payment saved before T50 has no snapshot and prints as before.
		table := map[string]string{"customer": "customers", "supplier": "suppliers"}[v.PartyType]
		var state string
		if err := tx.QueryRow(q.ctx, `SELECT COALESCE(gstin, ''), address, state_code FROM `+table+` WHERE id = $1`, v.Party.ID).
			Scan(&party.GSTIN, &party.Address, &state); err != nil {
			return err
		}
		party.State = tax.StateName(state)
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"payment": v, "company": company, "party": party, "branchAddress": branchAddress})
}

// recordPaymentPrint counts a printed copy of an approved receipt or payment.
func (h *Handler) recordPaymentPrint(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "paymentID")
	if !ok {
		return
	}
	q := begin(r)
	var copyNo int
	err := h.tx(q, resPayment, authz.Print, func(tx pgx.Tx) error {
		s, err := h.lockPayment(q, tx, id)
		if err != nil {
			return err
		}
		if !q.perms.CanAt(resPayment, authz.Print, s.branch) {
			return forbidden("You cannot print payments and receipts at " + s.branchNm + ".")
		}
		if s.status != "posted" {
			return nil
		}
		if err := tx.QueryRow(q.ctx, `UPDATE payments SET print_count = print_count + 1 WHERE id = $1 RETURNING print_count`, id).Scan(&copyNo); err != nil {
			return err
		}
		q.audit(tx, "finance.payment_printed", "payment", id.String(), map[string]any{"kind": s.kind, "number": s.num(), "copy": copyNo})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"printCount": copyNo})
}

// ---- List ----

type paymentFilter struct {
	kind, status, search, from, to string
	branch, party                  *uuid.UUID
}

func (h *Handler) readPaymentFilter(r *http.Request, q *req) (paymentFilter, map[string]string) {
	v := r.URL.Query()
	f := paymentFilter{kind: v.Get("kind"), status: v.Get("status"), search: strings.TrimSpace(v.Get("q")), from: v.Get("from"), to: v.Get("to")}
	bad := map[string]string{}
	switch f.status {
	case "", "draft", "posted", "cancelled":
	default:
		bad["status"] = "Unknown status."
	}
	switch f.kind {
	case "", "receipt", "payment":
	default:
		bad["kind"] = "Use receipt or payment."
	}
	for k, dt := range map[string]string{"from": f.from, "to": f.to} {
		if dt != "" {
			if _, err := time.Parse(tax.DateLayout, dt); err != nil {
				bad[k] = "Use a date like 2026-04-01."
			}
		}
	}
	if httpx.CharCount(f.search) > 80 {
		f.search = httpx.ClipChars(f.search, 80)
	}
	if id, err := uuid.Parse(v.Get("party")); err == nil {
		f.party = &id
	}
	branch, err := h.branchFilter(q)
	if err = noteBadBranch(bad, err); err != nil {
		bad["branch"] = "The branch filter could not be checked."
	}
	f.branch = branch
	return f, bad
}

// paymentWhere: $1 kind, $2 search, $3 from, $4 to, $5 branch, $6 party.
const paymentWhere = `p.deleted_at IS NULL
	AND ($1 = '' OR p.kind = $1)
	AND ($2 = '' OR p.payment_no ILIKE '%' || $2 || '%' OR p.party_name ILIKE '%' || $2 || '%'
	     OR p.instrument_no ILIKE '%' || $2 || '%' OR p.reference ILIKE '%' || $2 || '%'
	     OR EXISTS (SELECT 1 FROM voucher_number_rewrites r WHERE r.company_id = p.company_id AND r.new_no = p.payment_no AND r.old_no ILIKE '%' || $2 || '%'))
	AND ($3 = '' OR p.payment_date >= $3::date)
	AND ($4 = '' OR p.payment_date <= $4::date)
	AND ($5::uuid IS NULL OR p.branch_id = $5)
	AND ($6::uuid IS NULL OR p.party_id = $6)`

func (f paymentFilter) args() []any { return []any{f.kind, f.search, f.from, f.to, f.branch, f.party} }

type paymentRow struct {
	ID          uuid.UUID `json:"id"`
	Kind        string    `json:"kind"`
	Number      *string   `json:"number"`
	Status      string    `json:"status"`
	Date        string    `json:"date"`
	Branch      ref       `json:"branch"`
	Party       ref       `json:"party"`
	Account     string    `json:"account"`
	Mode        string    `json:"mode"`
	ModeLabel   string    `json:"modeLabel"`
	Instrument  string    `json:"instrumentNo"`
	Amount      string    `json:"amount"`
	Allocated   string    `json:"allocated"`
	Unallocated string    `json:"unallocated"`
	// DUET-FIX 11: who made it and who last changed it (nil when never changed). No quantity.
	CreatedBy string     `json:"createdBy"`
	CreatedAt time.Time  `json:"createdAt"`
	UpdatedBy *string    `json:"updatedBy"`
	UpdatedAt *time.Time `json:"updatedAt"`
}

var paymentSorts = map[string]string{
	"date": "p.payment_date, p.created_at", "-date": "p.payment_date DESC, p.created_at DESC",
	"number": "p.payment_no NULLS LAST, p.created_at", "-number": "p.payment_no DESC NULLS LAST, p.created_at DESC",
	"amount": "p.amount, p.payment_date DESC", "-amount": "p.amount DESC, p.payment_date DESC",
	"party": "p.party_name, p.payment_date DESC", "-party": "p.party_name DESC, p.payment_date DESC",
}

var paymentRowSelect = `
	SELECT p.id, p.kind, p.payment_no, p.status, to_char(p.payment_date, 'YYYY-MM-DD'), b.id, b.code, b.name, p.party_id, p.party_name,
	       a.code || ' ' || a.name, p.mode, COALESCE(p.instrument_no, ''), p.amount::text,
	       COALESCE((SELECT sum(x.amount) FROM payment_allocations x WHERE x.payment_id = p.id), 0)::text,
	       (p.amount - COALESCE((SELECT sum(x.amount) FROM payment_allocations x WHERE x.payment_id = p.id), 0) - ` + ledger.RefundedOf("p.id") + `)::text,
	       cu.full_name, p.created_at, uu.full_name, p.updated_at
	  FROM payments p
	  JOIN branches b ON b.id = p.branch_id
	  JOIN accounts a ON a.id = p.account_id
	  JOIN users cu ON cu.id = p.created_by
	  LEFT JOIN users uu ON uu.id = p.updated_by`

func scanPaymentRow(row pgx.CollectableRow) (paymentRow, error) {
	var x paymentRow
	err := row.Scan(&x.ID, &x.Kind, &x.Number, &x.Status, &x.Date, &x.Branch.ID, &x.Branch.Code, &x.Branch.Name, &x.Party.ID, &x.Party.Name,
		&x.Account, &x.Mode, &x.Instrument, &x.Amount, &x.Allocated, &x.Unallocated, &x.CreatedBy, &x.CreatedAt, &x.UpdatedBy, &x.UpdatedAt)
	x.ModeLabel = paymentModes[x.Mode]
	return x, err
}

func (h *Handler) listPayments(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	f, bad := h.readPaymentFilter(r, q)
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
		return
	}
	order, ok := paymentSorts[r.URL.Query().Get("sort")]
	if !ok {
		order = paymentSorts["-date"]
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	page = max(page, 1)
	size := httpx.PageSize(r, 25)
	var list []paymentRow
	counts := map[string]int{"all": 0, "draft": 0, "posted": 0, "cancelled": 0}
	totals := map[string]string{}
	var total int
	err := h.tx(q, resPayment, authz.View, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `SELECT p.status, count(*) FROM payments p WHERE `+paymentWhere+` GROUP BY p.status`, f.args()...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var s string
			var n int
			if err := rows.Scan(&s, &n); err != nil {
				rows.Close()
				return err
			}
			counts[s] = n
			counts["all"] += n
		}
		rows.Close()
		total = counts["all"]
		if f.status != "" {
			total = counts[f.status]
		}
		var rec, pay string
		if err := tx.QueryRow(q.ctx, `
			SELECT COALESCE(sum(p.amount) FILTER (WHERE p.kind = 'receipt'), 0)::numeric(18,2)::text,
			       COALESCE(sum(p.amount) FILTER (WHERE p.kind = 'payment'), 0)::numeric(18,2)::text
			  FROM payments p WHERE `+paymentWhere+` AND p.status = 'posted'`, f.args()...).Scan(&rec, &pay); err != nil {
			return err
		}
		totals["receipts"], totals["payments"] = rec, pay
		rows, err = tx.Query(q.ctx, paymentRowSelect+`
			 WHERE `+paymentWhere+` AND ($7 = '' OR p.status = $7)
			 ORDER BY `+order+` LIMIT `+strconv.Itoa(size)+` OFFSET `+strconv.Itoa((page-1)*size), append(f.args(), f.status)...)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, scanPaymentRow)
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	branches, err := h.visibleBranches(q, resPayment, authz.View)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"items": list, "total": total, "page": page, "pageSize": size, "counts": counts, "totals": totals,
		"branches": branches, "today": tax.Today().Format(tax.DateLayout),
		"can": map[string]bool{"create": anywhere(q.scope, resPayment, authz.Create), "download": anywhere(q.scope, resPayment, authz.Download)},
	})
}

func (h *Handler) exportPayments(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	f, bad := h.readPaymentFilter(r, q)
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
		return
	}
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF})
	cw := tax.NewCSVWriter(&buf)
	_ = cw.Write([]string{"Date", "Number", "Type", "Status", "Branch", "Party", "Account", "Mode", "Cheque or UTR", "Amount", "Allocated", "Unallocated",
		"Created by", "Created at", "Updated by", "Updated at"})
	n := 0
	err := h.tx(q, resPayment, authz.Download, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, paymentRowSelect+`
			 WHERE `+paymentWhere+` AND ($7 = '' OR p.status = $7)
			 ORDER BY p.payment_date, p.created_at LIMIT `+strconv.Itoa(exportLimit+1), append(f.args(), f.status)...)
		if err != nil {
			return err
		}
		list, err := pgx.CollectRows(rows, scanPaymentRow)
		if err != nil {
			return err
		}
		if len(list) > exportLimit {
			return exportcap.ErrTooLarge
		}
		for _, x := range list {
			num := ""
			if x.Number != nil {
				num = *x.Number
			}
			_ = cw.Write(append([]string{x.Date, num, map[string]string{"receipt": "Receipt", "payment": "Payment"}[x.Kind],
				map[string]string{"draft": "Draft", "posted": "Approved", "cancelled": "Cancelled"}[x.Status], x.Branch.Name,
				tax.SafeCell(x.Party.Name), tax.SafeCell(x.Account), x.ModeLabel, tax.SafeCell(x.Instrument), x.Amount, x.Allocated, x.Unallocated},
				safeCells(listcols.Cells(x.CreatedBy, x.CreatedAt, x.UpdatedBy, x.UpdatedAt))...))
			n++
		}
		q.audit(tx, "finance.payments_exported", "payment", "", map[string]any{"rows": n})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	cw.Flush()
	sendCSV(w, fmt.Sprintf("payments-and-receipts-%s.csv", tax.Today().Format("20060102")), buf.Bytes())
}

// paymentOptions is what the form needs: branches, cash and bank accounts, and modes.
func (h *Handler) paymentOptions(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	all, err := h.companyBranches(q)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	type branchOpt struct {
		ID        uuid.UUID `json:"id"`
		Code      string    `json:"code"`
		Name      string    `json:"name"`
		CanCreate bool      `json:"canCreate"`
		CanEdit   bool      `json:"canEdit"`
	}
	branches := []branchOpt{}
	for _, b := range all {
		if !b.Active {
			continue
		}
		c, e := q.perms.CanAt(resPayment, authz.Create, b.ID), q.perms.CanAt(resPayment, authz.Edit, b.ID)
		if c || e {
			branches = append(branches, branchOpt{b.ID, b.Code, b.Name, c, e})
		}
	}
	type accountOpt struct {
		ID            uuid.UUID  `json:"id"`
		Code          string     `json:"code"`
		Name          string     `json:"name"`
		Cash          bool       `json:"cash"`
		OwnerBranchID *uuid.UUID `json:"ownerBranchId,omitempty"`
	}
	var accounts []accountOpt
	var taxRules []taxref.Rule
	err = h.companyTx(q, func(tx pgx.Tx) error {
		if err := ensureChart(q, tx); err != nil {
			return err
		}
		book, err := taxref.Load(q.ctx, tx, q.company)
		if err != nil {
			return err
		}
		taxRules = book.Of(taxref.TDSSection)
		rows, err := tx.Query(q.ctx, `SELECT id, code, name, system_key IS NOT DISTINCT FROM 'cash', owner_branch_id FROM accounts
			WHERE group_code = 'cash_bank' AND is_active ORDER BY (system_key IS NOT DISTINCT FROM 'bank') DESC, code`)
		if err != nil {
			return err
		}
		all, err := pgx.CollectRows(rows, pgx.RowToStructByPos[accountOpt])
		if err != nil {
			return err
		}
		accounts = []accountOpt{}
		for _, a := range all {
			ok, err := h.operableAccount(q, tx, a.ID, uuid.Nil)
			if err != nil {
				return err
			}
			if ok {
				accounts = append(accounts, a)
			}
		}
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	modes := []map[string]string{}
	for _, m := range paymentModeOrder {
		modes = append(modes, map[string]string{"value": m, "label": paymentModes[m]})
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"branches": branches, "accounts": accounts, "modes": modes,
		"today": tax.Today().Format(tax.DateLayout), "tdsSections": tdsSections, "taxRules": taxRules})
}

// openDocuments lists a party's approved invoices (or bills) at a branch with money still owed on
// them, oldest due first, and the party's balance there. With ?payment= the documents that payment
// settles are listed too, with what it settles added back, for changing its allocation.
func (h *Handler) openDocuments(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	v := r.URL.Query()
	kind := v.Get("kind")
	party, err1 := uuid.Parse(v.Get("party"))
	branch, err2 := uuid.Parse(v.Get("branch"))
	if (kind != "receipt" && kind != "payment") || err1 != nil || err2 != nil {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.",
			map[string]string{"kind": "Give kind, party and branch."})
		return
	}
	p := &parsedPayment{kind: kind}
	kindInfo(p)
	var payment *uuid.UUID
	if id, err := uuid.Parse(v.Get("payment")); err == nil {
		payment = &id
	}
	type openRow struct {
		openDoc
		Allocated string `json:"allocated"` // what the payment being edited settles on it
	}
	list := []openRow{}
	var balance int64
	err := h.tx(q, resPayment, anyOf(q, resPayment, authz.Create, authz.Edit), func(tx pgx.Tx) error {
		mine := map[uuid.UUID]int64{}
		if payment != nil {
			var st string
			if err := tx.QueryRow(q.ctx, `SELECT status FROM payments WHERE id = $1`, *payment).Scan(&st); err != nil {
				return err
			}
			allocs, err := readAllocations(q, tx, *payment)
			if err != nil {
				return err
			}
			for _, a := range allocs {
				if st == "posted" {
					mine[a.docID] = a.amount // already counted in amount_paid
				} else {
					mine[a.docID] = -a.amount // allocated in the draft, not yet paid
				}
			}
		}
		ids := make([]uuid.UUID, 0, len(mine))
		for id := range mine {
			ids = append(ids, id)
		}
		open := `total > amount_paid + amount_credited`
		if kind == "payment" {
			open = `total > amount_paid + amount_credited + tds_amount`
		}
		rows, err := tx.Query(q.ctx, docsQuery(p.docType)+`
			   AND status = 'posted' AND branch_id = $2 AND `+map[string]string{"receipt": "customer_id", "payment": "supplier_id"}[kind]+` = $1
			   AND (`+open+` OR id = ANY($3))
			 ORDER BY due_date, 2 LIMIT 500`, party, branch, ids)
		if err != nil {
			return err
		}
		docs, err := pgx.CollectRows(rows, scanOpenDoc)
		if err != nil {
			return err
		}
		for _, d := range docs {
			m, ok := mine[d.ID]
			o := openRow{openDoc: d, Allocated: "0.00"}
			switch {
			case ok && m > 0: // an approved payment: give back what it settles
				o.paid -= m
				o.Paid, o.Outstanding, o.Allocated = tax.Money(o.paid), tax.Money(o.total-o.paid), tax.Money(m)
			case ok && m < 0:
				o.Allocated = tax.Money(-m)
			}
			list = append(list, o)
		}
		key := map[string]string{"receipt": ledger.KeyReceivables, "payment": ledger.KeyPayables}[kind]
		return tx.QueryRow(q.ctx, `
			SELECT COALESCE((sum(l.debit - l.credit) * 100)::bigint, 0)
			  FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id JOIN accounts a ON a.id = l.account_id
			 WHERE e.status <> 'draft' AND e.deleted_at IS NULL AND l.party_id = $1 AND l.branch_id = $2 AND a.system_key = $3`,
			party, branch, key).Scan(&balance)
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	// The party's balance in its usual direction: what a customer owes, or what is owed to a supplier.
	if kind == "payment" {
		balance = -balance
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": list, "balance": tax.Money(balance)})
}

// refundView is a refund voucher that pays back part of this receipt or payment.
type refundView struct {
	ID     uuid.UUID `json:"id"`
	Number string    `json:"number"`
	Date   string    `json:"date"`
	Status string    `json:"status"`
	Amount string    `json:"amount"`
}

// safeCells makes people's names safe for a spreadsheet (DUET-FIX 11 audit cells).
func safeCells(c []string) []string {
	for i := range c {
		c[i] = tax.SafeCell(c[i])
	}
	return c
}
