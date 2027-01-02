package finance

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/authz"
	"spjerp/internal/codes"
	"spjerp/internal/httpx"
	"spjerp/internal/idem"
	"spjerp/internal/ledger"
	"spjerp/internal/modguard"
	"spjerp/internal/tax"
	"spjerp/internal/taxref"
)

// A receipt (money from a customer) or a payment (money to a supplier) is booked at one branch,
// through one cash or bank account. It is a draft until approved; approval numbers it from the
// branch's series for the financial year (HO/RV/2627/0001 for receipts, HO/PV/2627/0001 for
// payments), posts it to the ledger and settles the invoices or bills it is allocated to. What is
// not allocated stays on the party's account as an advance, and can be allocated later. An
// approved receipt or payment can only be cancelled, which reverses its entry and unsettles its
// invoices or bills.
//
// It settles only invoices or bills of its own branch, so each branch's receivables and payables
// stay right on their own.

const resPayment = "finance.payment"

var paymentModes = map[string]string{
	"transfer": "Bank transfer (NEFT, RTGS, IMPS)", "upi": "UPI", "cheque": "Cheque", "cash": "Cash", "card": "Card",
}

var paymentModeOrder = []string{"transfer", "upi", "cheque", "cash", "card"}

type allocationInput struct {
	DocID  uuid.UUID `json:"docId"`
	Amount tax.Dec   `json:"amount"`
}

type paymentInput struct {
	Kind           string            `json:"kind"`
	BranchID       uuid.UUID         `json:"branchId"`
	PartyID        uuid.UUID         `json:"partyId"`
	AccountID      uuid.UUID         `json:"accountId"`
	Date           string            `json:"date"`
	Amount         tax.Dec           `json:"amount"`
	Mode           string            `json:"mode"`
	InstrumentNo   string            `json:"instrumentNo"`
	InstrumentDate string            `json:"instrumentDate"`
	Reference      string            `json:"reference"`
	Narration      string            `json:"narration"`
	Allocations    []allocationInput `json:"allocations"`
	Version        int               `json:"version"`
	TDSSection     string            `json:"tdsSection"`
	TDSRate        tax.Dec           `json:"tdsRate"`
	TDSBase        tax.Dec           `json:"tdsBase"`
	TDSAmount      tax.Dec           `json:"tdsAmount"`
	TDSCertificate string            `json:"tdsCertificate"`
}

type allocation struct {
	docID  uuid.UUID
	amount int64
}

type parsedPayment struct {
	in             paymentInput
	kind           string
	date           time.Time
	instDate       *time.Time
	amount         int64
	allocs         []allocation
	allocated      int64
	mode           string
	instNo, ref    string
	narration      string
	branch         branchInfo
	partyName      string
	accountName    string
	docType        string // sales.invoice | purchase.bill
	partyType      string // customer | supplier
	numberPrefix   string // RV | PV
	seriesDocType  string // finance.receipt | finance.payment
	kindLabel      string // receipt | payment
	documentPlural string // invoices | bills
	tdsSection     string
	tdsRate        int64 // hundredths of a percent
	tdsBase        int64
	tdsAmount      int64
	partyPAN       string
}

const maxAllocations = 200

func kindInfo(p *parsedPayment) {
	if p.kind == "receipt" {
		p.docType, p.partyType, p.numberPrefix, p.seriesDocType, p.kindLabel, p.documentPlural =
			ledger.SourceSales, "customer", "RV", "finance.receipt", "receipt", "invoices"
	} else {
		p.docType, p.partyType, p.numberPrefix, p.seriesDocType, p.kindLabel, p.documentPlural =
			ledger.SourcePurchase, "supplier", "PV", "finance.payment", "payment", "bills"
	}
}

// parsePayment checks what can be checked without the database.
func parsePayment(in *paymentInput) (*parsedPayment, map[string]string) {
	p := &parsedPayment{in: *in, kind: in.Kind}
	f := map[string]string{}
	if p.kind != "receipt" && p.kind != "payment" {
		f["kind"] = "Choose receipt or payment."
		p.kind = "receipt"
	}
	kindInfo(p)
	if in.BranchID == uuid.Nil {
		f["branchId"] = "Choose the branch that received or paid the money."
	}
	if in.PartyID == uuid.Nil {
		f["partyId"] = map[string]string{"receipt": "Choose the customer who paid.", "payment": "Choose the supplier paid."}[p.kind]
	}
	if in.AccountID == uuid.Nil {
		f["accountId"] = "Choose the cash or bank account the money went through."
	}
	today := tax.Today()
	d, err := time.Parse(tax.DateLayout, strings.TrimSpace(in.Date))
	switch {
	case err != nil:
		f["date"] = "Enter the date the money was received or paid."
	case tax.BeforeBooksStart(d):
		f["date"] = "Use a date on or after 1 January 2008."
	case d.After(today.AddDate(1, 0, 0)):
		f["date"] = "Use a date within the next year."
	}
	p.date = d
	amount, err := parseAmount(in.Amount)
	switch {
	case err != nil:
		f["amount"] = "Enter an amount in rupees, with up to two decimals."
	case amount <= 0:
		f["amount"] = "Enter the amount received or paid."
	case amount > 1_000_000_000_000_00:
		f["amount"] = "That amount is too large."
	}
	p.amount = amount
	p.mode = strings.TrimSpace(in.Mode)
	if _, ok := paymentModes[p.mode]; !ok {
		f["mode"] = "Choose how the money was paid."
	}
	p.instNo = strings.TrimSpace(in.InstrumentNo)
	switch {
	case httpx.CharCount(p.instNo) > 40:
		f["instrumentNo"] = "Use at most 40 characters."
	case p.mode == "cheque" && p.instNo == "":
		f["instrumentNo"] = "Enter the cheque number."
	}
	if s := strings.TrimSpace(in.InstrumentDate); s != "" {
		if t, err := time.Parse(tax.DateLayout, s); err != nil {
			f["instrumentDate"] = "Use a date like 2026-04-01."
		} else {
			p.instDate = &t
		}
	}
	if p.mode == "cash" {
		p.instNo, p.instDate = "", nil
	}
	p.ref = strings.TrimSpace(in.Reference)
	if httpx.CharCount(p.ref) > 40 {
		f["reference"] = "Use at most 40 characters."
	}
	p.narration = strings.TrimSpace(in.Narration)
	if httpx.CharCount(p.narration) > 300 {
		f["narration"] = "Use at most 300 characters."
	}
	if httpx.CharCount(strings.TrimSpace(in.TDSCertificate)) > 40 {
		f["tdsCertificate"] = "Use at most 40 characters."
	}
	if len(in.Allocations) > maxAllocations {
		f["allocations"] = fmt.Sprintf("Settle at most %d %s at a time.", maxAllocations, p.documentPlural)
	}
	seen := map[uuid.UUID]bool{}
	for i, a := range in.Allocations {
		key := fmt.Sprintf("allocations.%d.amount", i)
		v, err := parseAmount(a.Amount)
		switch {
		case a.DocID == uuid.Nil:
			f[fmt.Sprintf("allocations.%d.docId", i)] = "Choose the document to settle."
			continue
		case seen[a.DocID]:
			f[key] = "This document is listed twice."
			continue
		case err != nil:
			f[key] = "Use rupees with up to two decimals."
			continue
		case v < 0:
			f[key] = "Use a positive amount."
			continue
		case v == 0:
			continue // a document left at zero is not settled
		}
		seen[a.DocID] = true
		p.allocs = append(p.allocs, allocation{docID: a.DocID, amount: v})
		p.allocated += v
	}
	if p.amount > 0 && p.allocated > p.amount {
		f["allocations"] = fmt.Sprintf("You have allocated %s, more than the %s %s.", tax.Rupees(p.allocated), tax.Rupees(p.amount), p.kindLabel)
	}
	p.parseTDS(in, f)
	return p, f
}

type openDoc struct {
	ID          uuid.UUID `json:"id"`
	Number      string    `json:"number"`
	Date        string    `json:"date"`
	DueDate     string    `json:"dueDate"`
	PartyRef    string    `json:"partyRef"` // a bill's supplier invoice number
	Total       string    `json:"total"`
	Paid        string    `json:"paid"`
	Outstanding string    `json:"outstanding"`
	total, paid int64
	partyID     uuid.UUID
	branchID    uuid.UUID
	status      string
}

// docsQuery reads invoices or bills by id, with what has been paid against them.
func docsQuery(docType string) string {
	if docType == ledger.SourceSales {
		return `SELECT id, COALESCE(invoice_no, ''), to_char(invoice_date, 'YYYY-MM-DD'), to_char(due_date, 'YYYY-MM-DD'), '',
		               total::text, amount_paid::text, (total * 100)::bigint, ((amount_paid + amount_credited) * 100)::bigint, customer_id, branch_id, status
		          FROM sales_invoices WHERE deleted_at IS NULL`
	}
	return `SELECT id, COALESCE(bill_no, ''), to_char(bill_date, 'YYYY-MM-DD'), to_char(due_date, 'YYYY-MM-DD'), supplier_invoice_no,
	               total::text, amount_paid::text, (total * 100)::bigint, ((amount_paid + amount_credited + tds_amount) * 100)::bigint, supplier_id, branch_id, status
	          FROM purchase_bills WHERE deleted_at IS NULL`
}

func scanOpenDoc(row pgx.CollectableRow) (openDoc, error) {
	var d openDoc
	err := row.Scan(&d.ID, &d.Number, &d.Date, &d.DueDate, &d.PartyRef, &d.Total, &d.Paid, &d.total, &d.paid, &d.partyID, &d.branchID, &d.status)
	d.Outstanding = tax.Money(max(d.total-d.paid, 0))
	return d, err
}

// lockDocs reads the documents a payment settles; lock takes row locks, so settling is serial.
func lockDocs(q *req, tx pgx.Tx, docType string, ids []uuid.UUID, lock bool) (map[uuid.UUID]openDoc, error) {
	out := map[uuid.UUID]openDoc{}
	if len(ids) == 0 {
		return out, nil
	}
	sql := docsQuery(docType) + ` AND id = ANY($1)`
	if lock {
		sql += ` FOR UPDATE`
	}
	rows, err := tx.Query(q.ctx, sql, ids)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanOpenDoc)
	if err != nil {
		return nil, err
	}
	for _, d := range list {
		out[d.ID] = d
	}
	return out, nil
}

// checkAllocations checks each allocation against its document: approved, the same party and
// branch, and not more than what is still owed on it. already holds what this payment has settled
// on each document so far (for re-allocating an approved payment).
func checkAllocations(p *parsedPayment, docs map[uuid.UUID]openDoc, already map[uuid.UUID]int64) map[string]string {
	bad := map[string]string{}
	pos := map[uuid.UUID]int{}
	for i, a := range p.in.Allocations {
		pos[a.DocID] = i
	}
	noun := map[string]string{ledger.SourceSales: "invoice", ledger.SourcePurchase: "bill"}[p.docType]
	for _, a := range p.allocs {
		key := fmt.Sprintf("allocations.%d.amount", pos[a.docID])
		d, ok := docs[a.docID]
		switch {
		case !ok:
			bad[key] = "This " + noun + " was not found."
		case d.status != "posted":
			bad[key] = fmt.Sprintf("%s is no longer approved.", strings.TrimSpace(noun+" "+d.Number))
		case d.partyID != p.in.PartyID:
			bad[key] = fmt.Sprintf("%s is for another %s.", d.Number, p.partyType)
		case d.branchID != p.branch.ID:
			bad[key] = fmt.Sprintf("%s belongs to another branch; settle it from that branch.", d.Number)
		default:
			owed := d.total - d.paid + already[a.docID]
			if a.amount > owed {
				bad[key] = fmt.Sprintf("Only %s is still owed on %s.", tax.Rupees(owed), d.Number)
			}
		}
	}
	return bad
}

// resolvePayment checks the parsed payment against the database.
func (h *Handler) resolvePayment(q *req, tx pgx.Tx, p *parsedPayment, action authz.Action) error {
	branches, err := h.companyBranchesOn(q, tx)
	if err != nil {
		return err
	}
	found := false
	for _, b := range branches {
		if b.ID == p.in.BranchID {
			p.branch, found = b, true
		}
	}
	if !found {
		return invalid(map[string]string{"branchId": "Choose a branch of this company."})
	}
	if !p.branch.Active {
		return invalid(map[string]string{"branchId": p.branch.Name + " is closed."})
	}
	if !q.perms.CanAt(resPayment, action, p.branch.ID) {
		return forbidden(fmt.Sprintf("You cannot %s payments and receipts at %s.", verb(action), p.branch.Name))
	}
	bad := map[string]string{}
	var partyActive bool
	if p.partyType == "supplier" {
		err = tx.QueryRow(q.ctx, `SELECT name, COALESCE(pan, ''), is_active FROM suppliers WHERE id = $1`, p.in.PartyID).Scan(&p.partyName, &p.partyPAN, &partyActive)
	} else {
		err = tx.QueryRow(q.ctx, `SELECT name, is_active FROM customers WHERE id = $1`, p.in.PartyID).Scan(&p.partyName, &partyActive)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		bad["partyId"] = "Choose a " + p.partyType + " of this company."
	} else if err != nil {
		return err
	} else if !partyActive {
		bad["partyId"] = p.partyName + " is marked inactive."
	}
	var group string
	var active bool
	err = tx.QueryRow(q.ctx, `SELECT code || ' ' || name, group_code, is_active FROM accounts WHERE id = $1`, p.in.AccountID).
		Scan(&p.accountName, &group, &active)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		bad["accountId"] = "Choose an account from this company's chart."
	case err != nil:
		return err
	case group != "cash_bank":
		bad["accountId"] = p.accountName + " is not a cash or bank account."
	case !active:
		bad["accountId"] = p.accountName + " is closed."
	}
	if p.tdsSection != "" {
		book, err := taxref.Load(q.ctx, tx, q.company)
		if err != nil {
			return err
		}
		if _, err := book.TDS(p.tdsSection, p.date); err != nil {
			bad["tdsSection"] = err.Error()
		}
	}
	if len(bad) == 0 {
		if err := h.checkBankUse(q, tx, p.in.AccountID, p.branch.ID); err != nil {
			return err
		}
	}
	if len(bad) == 0 {
		ids := make([]uuid.UUID, len(p.allocs))
		for i, a := range p.allocs {
			ids[i] = a.docID
		}
		docs, err := lockDocs(q, tx, p.docType, ids, false)
		if err != nil {
			return err
		}
		for k, v := range checkAllocations(p, docs, nil) {
			bad[k] = v
		}
	}
	if len(bad) > 0 {
		return invalid(bad)
	}
	return nil
}

func (p *parsedPayment) details() map[string]any {
	return map[string]any{"kind": p.kind, "branch": p.branch.Name, "party": p.partyName, "amount": tax.Money(p.amount),
		"account": p.accountName, "mode": p.mode, "documents": len(p.allocs), "allocated": tax.Money(p.allocated),
		"tdsSection": p.tdsSection, "tds": tax.Money(p.tdsAmount)}
}

func (h *Handler) writeAllocations(q *req, tx pgx.Tx, id uuid.UUID, docType string, allocs []allocation) error {
	if _, err := tx.Exec(q.ctx, `DELETE FROM payment_allocations WHERE payment_id = $1`, id); err != nil {
		return err
	}
	for _, a := range allocs {
		if _, err := tx.Exec(q.ctx, `INSERT INTO payment_allocations (payment_id, company_id, doc_type, doc_id, amount)
			VALUES ($1, $2, $3, $4, $5::numeric)`, id, q.company, docType, a.docID, tax.Money(a.amount)); err != nil {
			return err
		}
	}
	return nil
}

func (h *Handler) createPayment(w http.ResponseWriter, r *http.Request) {
	var in paymentInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	if !h.datedTDSRate(w, r, &in, authz.Create) {
		return
	}
	p, fields := parsePayment(&in)
	if len(fields) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", fields)
		return
	}
	k, keyMsg := idem.CreateKey(r)
	if keyMsg != "" {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{
			"idempotencyKey": "This receipt or payment needs a safe request identity. Reload the page and try again.",
		})
		return
	}
	key := &k
	q := begin(r)
	id, err := uuid.NewV7()
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	status := http.StatusCreated
	version := 1
	find := func(tx pgx.Tx) error {
		if err := tx.QueryRow(q.ctx, `SELECT id, version FROM payments WHERE idempotency_key = $1`, *key).Scan(&id, &version); err != nil {
			return err
		}
		var branch uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT branch_id FROM payments WHERE id = $1`, id).Scan(&branch); err != nil {
			return err
		}
		if !q.perms.CanSeeSaved(resPayment, branch, nil) {
			return forbidden("You cannot read this payment.")
		}
		return nil
	}
	err = h.tx(q, resPayment, authz.Create, func(tx pgx.Tx) error {
		if key != nil { // a repeated submit returns what the first one made
			replay := func() (bool, error) {
				err := find(tx)
				if errors.Is(err, pgx.ErrNoRows) {
					return false, nil
				}
				if err != nil {
					return false, err
				}
				status = http.StatusOK
				return true, idem.SameReq(q.ctx, tx, q.company, key, r, httpx.Raw(r))
			}
			if found, err := replay(); err != nil || found {
				return err
			}
			if _, err := idem.HoldReq(q.ctx, tx, q.company, key, r, httpx.Raw(r)); err != nil {
				return err
			}
			if found, err := replay(); err != nil || found {
				return err
			}
		}
		if err := h.resolvePayment(q, tx, p, authz.Create); err != nil {
			return err
		}
		if err := holdAccounting(q, tx, p.branch.ID); err != nil {
			return err
		}
		if err := holdGroupLedgers(q, tx, p.branch.ID, []uuid.UUID{p.in.AccountID}); err != nil {
			return err
		}
		if err := ledger.CheckOpen(q.ctx, tx, q.company, p.date); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO payments (id, company_id, branch_id, kind, party_type, party_id, party_name, account_id, payment_date, amount,
			                      mode, instrument_no, instrument_date, reference, narration, idempotency_key, created_by,
			                      tds_section, tds_rate, tds_base, tds_amount, party_pan, tds_certificate)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10::numeric, $11, NULLIF($12, ''), $13, NULLIF($14, ''), $15, $16, $17,
			        NULLIF($18, ''), $19::numeric, $20::numeric, $21::numeric, NULLIF($22, ''), NULLIF($23, ''))`,
			id, q.company, p.branch.ID, p.kind, p.partyType, p.in.PartyID, p.partyName, p.in.AccountID, p.date, tax.Money(p.amount),
			p.mode, p.instNo, p.instDate, p.ref, p.narration, key, q.p.UserID,
			p.tdsSection, tax.FormatFixed(p.tdsRate, 2), tax.Money(p.tdsBase), tax.Money(p.tdsAmount), p.partyPAN, strings.TrimSpace(p.in.TDSCertificate)); err != nil {
			return err
		}
		if err := h.writeAllocations(q, tx, id, p.docType, p.allocs); err != nil {
			return err
		}
		q.audit(tx, "finance.payment_created", "payment", id.String(), p.details())
		return nil
	})
	var pgErr *pgconn.PgError
	if key != nil && errors.As(err, &pgErr) && pgErr.Code == "23505" && strings.Contains(pgErr.ConstraintName, "idempotency") {
		status = http.StatusOK
		err = h.tx(q, resPayment, authz.Create, func(tx pgx.Tx) error {
			if err := idem.SameReq(q.ctx, tx, q.company, key, r, httpx.Raw(r)); err != nil {
				return err
			}
			return find(tx)
		})
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, status, map[string]any{"id": id, "version": version})
}

// paymentState is what a change needs to know about a payment, read under a row lock.
type paymentState struct {
	kind, status   string
	version        int
	branch         uuid.UUID
	branchNm       string
	branchCode     string
	partyID        uuid.UUID
	partyName      string
	accountID      uuid.UUID
	number         *string
	date           time.Time
	amount         int64
	mode           string
	label          string // Receipt | Payment
	docType        string
	numberPrefix   string
	seriesDocType  string
	documentPlural string
}

func (h *Handler) lockPayment(q *req, tx pgx.Tx, id uuid.UUID) (paymentState, error) {
	var s paymentState
	err := tx.QueryRow(q.ctx, `
		SELECT p.kind, p.status, p.version, p.branch_id, b.name, b.code, p.party_id, p.party_name, p.account_id, p.payment_no,
		       p.payment_date, (p.amount * 100)::bigint, p.mode
		  FROM payments p JOIN branches b ON b.id = p.branch_id
		 WHERE p.id = $1 AND p.deleted_at IS NULL FOR UPDATE OF p`, id).
		Scan(&s.kind, &s.status, &s.version, &s.branch, &s.branchNm, &s.branchCode, &s.partyID, &s.partyName, &s.accountID, &s.number,
			&s.date, &s.amount, &s.mode)
	pp := parsedPayment{kind: s.kind}
	kindInfo(&pp)
	s.docType, s.numberPrefix, s.seriesDocType, s.documentPlural = pp.docType, pp.numberPrefix, pp.seriesDocType, pp.documentPlural
	s.label = map[string]string{"receipt": "Receipt", "payment": "Payment"}[s.kind]
	return s, err
}

func (s paymentState) num() string {
	if s.number == nil {
		return ""
	}
	return *s.number
}

func (h *Handler) updatePayment(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "paymentID")
	if !ok {
		return
	}
	var in paymentInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	if !h.datedTDSRate(w, r, &in, authz.Edit) {
		return
	}
	p, fields := parsePayment(&in)
	if len(fields) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", fields)
		return
	}
	q := begin(r)
	var version int
	err := h.tx(q, resPayment, authz.Edit, func(tx pgx.Tx) error {
		s, err := h.lockPayment(q, tx, id)
		if err != nil {
			return err
		}
		if !q.perms.CanAt(resPayment, authz.Edit, s.branch) {
			return forbidden(fmt.Sprintf("You cannot edit payments and receipts at %s.", s.branchNm))
		}
		if s.status != "draft" {
			return conflict("not_draft", "Only drafts can be edited. To settle other documents with an approved one, use Allocate.")
		}
		if in.Version != s.version {
			return conflict("stale", "Someone else saved this after you opened it. Reload it to see their changes.")
		}
		if p.kind != s.kind {
			return invalid(map[string]string{"kind": "A draft cannot change between receipt and payment. Delete it and make a new one."})
		}
		if err := h.resolvePayment(q, tx, p, authz.Edit); err != nil {
			return err
		}
		if err := holdAccounting(q, tx, p.branch.ID); err != nil {
			return err
		}
		if err := holdGroupLedgers(q, tx, p.branch.ID, []uuid.UUID{p.in.AccountID}); err != nil {
			return err
		}
		if err := ledger.CheckOpen(q.ctx, tx, q.company, p.date); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `
			UPDATE payments SET branch_id = $2, party_id = $3, party_name = $4, account_id = $5, payment_date = $6, amount = $7::numeric,
			       mode = $8, instrument_no = NULLIF($9, ''), instrument_date = $10, reference = NULLIF($11, ''), narration = $12,
			       version = version + 1, updated_by = $13, updated_at = now(),
			       tds_section = NULLIF($14, ''), tds_rate = $15::numeric, tds_base = $16::numeric, tds_amount = $17::numeric, party_pan = NULLIF($18, ''),
			       tds_certificate = NULLIF($19, ''),
			       party_snapshot = document_account_party(company_id, party_type, $3, $6)
			 WHERE id = $1`, id, p.branch.ID, p.in.PartyID, p.partyName, p.in.AccountID, p.date, tax.Money(p.amount),
			p.mode, p.instNo, p.instDate, p.ref, p.narration, q.p.UserID,
			p.tdsSection, tax.FormatFixed(p.tdsRate, 2), tax.Money(p.tdsBase), tax.Money(p.tdsAmount), p.partyPAN, strings.TrimSpace(p.in.TDSCertificate)); err != nil {
			return err
		}
		if err := h.writeAllocations(q, tx, id, p.docType, p.allocs); err != nil {
			return err
		}
		version = s.version + 1
		q.audit(tx, "finance.payment_updated", "payment", id.String(), p.details())
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"id": id, "version": version})
}

// readAllocations reads a payment's allocations.
func readAllocations(q *req, tx pgx.Tx, id uuid.UUID) ([]allocation, error) {
	rows, err := tx.Query(q.ctx, `SELECT doc_id, (amount * 100)::bigint FROM payment_allocations WHERE payment_id = $1 ORDER BY doc_id`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (allocation, error) {
		var a allocation
		err := r.Scan(&a.docID, &a.amount)
		return a, err
	})
}

// settle adds (sign 1) or takes back (sign -1) a payment's allocations on its documents.
func settle(q *req, tx pgx.Tx, docType string, allocs []allocation, sign int64) error {
	table := map[string]string{ledger.SourceSales: "sales_invoices", ledger.SourcePurchase: "purchase_bills"}[docType]
	for _, a := range allocs {
		tag, err := tx.Exec(q.ctx, `UPDATE `+table+` SET amount_paid = amount_paid + $2::numeric WHERE id = $1`, a.docID, tax.Money(sign*a.amount))
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return fmt.Errorf("finance: settling %s %s touched %d rows", docType, a.docID, tag.RowsAffected())
		}
	}
	return nil
}

func (h *Handler) approvePayment(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "paymentID")
	if !ok {
		return
	}
	var in struct {
		Version int `json:"version"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.Version < 1 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{
			"version": "Send the version you reviewed.",
		})
		return
	}
	q := begin(r)
	var number string
	err := h.tx(q, resPayment, authz.Approve, func(tx pgx.Tx) error {
		s, err := h.lockPayment(q, tx, id)
		if err != nil {
			return err
		}
		if !q.perms.CanAt(resPayment, authz.Approve, s.branch) {
			return forbidden(fmt.Sprintf("You cannot approve payments and receipts at %s.", s.branchNm))
		}
		if s.status != "draft" {
			return conflict("not_draft", "This "+strings.ToLower(s.label)+" is already approved.")
		}
		if in.Version != s.version {
			return conflict("stale", "Someone else saved this after you opened it. Reload it and review the new amount before approving.")
		}
		if err := holdAccounting(q, tx, s.branch); err != nil {
			return err
		}
		if err := holdGroupLedgers(q, tx, s.branch, []uuid.UUID{s.accountID}); err != nil {
			return err
		}
		partyTable, who := "customers", "customer"
		if s.kind != "receipt" {
			partyTable, who = "suppliers", "supplier"
		}
		var partyActive bool
		if err := tx.QueryRow(q.ctx, `SELECT is_active FROM `+partyTable+` WHERE id = $1`, s.partyID).Scan(&partyActive); err != nil {
			return err
		}
		if !partyActive {
			return conflict("party_inactive", s.partyName+" is marked inactive. Make the "+who+" active again before approving.")
		}
		if err := q.perms.CheckLimit(resPayment, s.branch, s.amount); err != nil {
			return err
		}
		if s.date.After(tax.Today()) {
			return conflict("future_date", "A "+strings.ToLower(s.label)+" dated in the future cannot be approved yet. Change its date or approve it on that day.")
		}
		if err := ledger.CheckOpen(q.ctx, tx, q.company, s.date); err != nil {
			return err
		}
		var section string
		if err := tx.QueryRow(q.ctx, `SELECT COALESCE(tds_section, '') FROM payments WHERE id = $1`, id).Scan(&section); err != nil {
			return err
		}
		if section != "" {
			book, err := taxref.Load(q.ctx, tx, q.company)
			if err != nil {
				return err
			}
			if _, err := book.TDS(section, s.date); err != nil {
				return conflict("tax_reference", err.Error())
			}
			if err := refuseBillWithholdingAgain(q, tx, id); err != nil {
				return err
			}
		}
		var accName string
		var accActive, branchActive bool
		var startMonth int
		if err := tx.QueryRow(q.ctx, `
			SELECT a.code || ' ' || a.name, a.is_active AND a.group_code = 'cash_bank', b.is_active, c.fiscal_year_start
			  FROM accounts a, branches b JOIN companies c ON c.id = b.company_id
			 WHERE a.id = $1 AND b.id = $2`, s.accountID, s.branch).Scan(&accName, &accActive, &branchActive, &startMonth); err != nil {
			return err
		}
		if !accActive {
			return conflict("account_closed", accName+" can no longer take payments. Edit the draft and choose another account.")
		}
		if err := h.checkBankUse(q, tx, s.accountID, s.branch); err != nil {
			return err
		}
		if !branchActive {
			return conflict("branch_closed", s.branchNm+" is closed.")
		}
		allocs, err := readAllocations(q, tx, id)
		if err != nil {
			return err
		}
		ids := make([]uuid.UUID, len(allocs))
		var allocated int64
		for i, a := range allocs {
			ids[i] = a.docID
			allocated += a.amount
		}
		docs, err := lockDocs(q, tx, s.docType, ids, true)
		if err != nil {
			return err
		}
		p := &parsedPayment{kind: s.kind, allocs: allocs, in: paymentInput{PartyID: s.partyID}, branch: branchInfo{ID: s.branch}}
		kindInfo(p)
		for _, a := range allocs {
			p.in.Allocations = append(p.in.Allocations, allocationInput{DocID: a.docID})
		}
		if bad := checkAllocations(p, docs, nil); len(bad) > 0 || allocated > s.amount {
			msgs := []string{}
			for _, m := range bad {
				msgs = append(msgs, m)
			}
			if allocated > s.amount {
				msgs = append(msgs, "More is allocated than the amount.")
			}
			return conflict("allocation_changed", "The "+s.documentPlural+" this settles have changed since it was saved: "+strings.Join(msgs, " ")+" Edit the draft first.")
		}
		fy := tax.FiscalYear(s.date, startMonth)
		if _, err := tx.Exec(q.ctx, `INSERT INTO number_series (company_id, branch_id, doc_type, fiscal_year) VALUES ($1, $2, $3, $4)
			ON CONFLICT DO NOTHING`, q.company, s.branch, s.seriesDocType, fy); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(q.ctx, `UPDATE number_series SET next_no = next_no + 1
			WHERE company_id = $1 AND branch_id = $2 AND doc_type = $3 AND fiscal_year = $4 RETURNING next_no - 1`,
			q.company, s.branch, s.seriesDocType, fy).Scan(&n); err != nil {
			return err
		}
		vtype := "PY"
		if s.numberPrefix == "RV" {
			vtype = "RC"
		}
		issued, nerr := codes.IssueNumber(s.branchCode, vtype, fy, n, s.date, fmt.Sprintf("%s/%s/%s/%04d", s.branchCode, s.numberPrefix, fy, n))
		if nerr != nil {
			return conflict("number_refused", nerr.Error())
		}
		number = issued
		if _, err := tx.Exec(q.ctx, `UPDATE payments SET status = 'posted', payment_no = $2, posted_by = $3, posted_at = now(),
			version = version + 1 WHERE id = $1`, id, number, q.p.UserID); err != nil {
			return err
		}
		if err := settle(q, tx, s.docType, allocs, 1); err != nil {
			return err
		}
		if err := recordAllocationEvents(q.ctx, tx, q.company, id, q.p.UserID, s.docType, s.date, 1, allocs); err != nil {
			return err
		}
		if err := ledger.Payment(q.ctx, tx, id, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "finance.payment_approved", "payment", id.String(), map[string]any{"kind": s.kind, "number": number,
			"branch": s.branchNm, "party": s.partyName, "amount": tax.Money(s.amount), "allocated": tax.Money(allocated)})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"number": number})
}

func (h *Handler) cancelPayment(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "paymentID")
	if !ok {
		return
	}
	// Date is the day the cancellation takes effect: the reversal posts on it, so reports for
	// earlier days do not change (OD6, Rajan 22 Dec 2026: a bounced cheque is reversed on the
	// bounce date). Blank means today. Bounced records that the cheque came back unpaid.
	var in struct {
		Reason  string `json:"reason"`
		Date    string `json:"date"`
		Bounced bool   `json:"bounced"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	bad := map[string]string{}
	if httpx.CharCount(in.Reason) < 3 || httpx.CharCount(in.Reason) > 200 {
		bad["reason"] = "Give a reason of 3 to 200 characters."
	}
	today := tax.Today()
	effective := today
	if d := strings.TrimSpace(in.Date); d != "" {
		t, err := time.Parse(tax.DateLayout, d)
		switch {
		case err != nil:
			bad["date"] = "Give the date as YYYY-MM-DD."
		case t.After(today):
			bad["date"] = "The cancellation cannot take effect after today."
		default:
			effective = t
		}
	}
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", bad)
		return
	}
	q := begin(r)
	err := h.tx(q, resPayment, authz.Delete, func(tx pgx.Tx) error {
		s, err := h.lockPayment(q, tx, id)
		if err != nil {
			return err
		}
		if !q.perms.CanAt(resPayment, authz.Delete, s.branch) {
			return forbidden(fmt.Sprintf("You cannot cancel payments and receipts at %s.", s.branchNm))
		}
		if s.status != "posted" {
			return conflict("not_posted", "Only approved receipts and payments can be cancelled. A draft can be deleted.")
		}
		if msg, err := modguard.CheckCancel(q.ctx, tx, modguard.Payment, id); err != nil {
			return err
		} else if msg != "" {
			return conflict("module_owned", msg)
		}
		if effective.Before(s.date) {
			return invalid(map[string]string{"date": fmt.Sprintf("The cancellation cannot take effect before the %s's own date, %s.",
				strings.ToLower(s.label), s.date.Format("2 Jan 2006"))})
		}
		// An advance that approved refunds paid back cannot be cancelled until they are (DUET-FIX 03).
		// Every refund counts, also one at a branch the user cannot open; only the ones the user can
		// see are named.
		var refundCount int
		if err := tx.QueryRow(q.ctx, `SELECT `+ledger.RefundsOf("$1::uuid"), id).Scan(&refundCount); err != nil {
			return err
		}
		if refundCount > 0 {
			rrows, err := tx.Query(q.ctx, `SELECT COALESCE(entry_no, '') FROM journal_entries
				WHERE refund_payment_id = $1 AND status = 'posted' AND deleted_at IS NULL ORDER BY entry_no`, id)
			if err != nil {
				return err
			}
			seen, err := pgx.CollectRows(rrows, pgx.RowTo[string])
			if err != nil {
				return err
			}
			names := strings.Join(seen, ", ")
			if hidden := refundCount - len(seen); hidden > 0 {
				if names != "" {
					names += ", and "
				}
				names += fmt.Sprintf("%d at a branch you cannot open", hidden)
			}
			return conflict("has_refunds", "Refund vouchers pay back part of this "+strings.ToLower(s.label)+" ("+names+
				"). Cancel them before cancelling it.")
		}
		// Only a cheque can bounce. Other modes are cancelled without the mark.
		if in.Bounced && s.mode != "cheque" {
			return invalid(map[string]string{"bounced": fmt.Sprintf("Only a cheque can bounce. This %s was paid by %s; cancel it without the bounce mark.",
				strings.ToLower(s.label), paymentModes[s.mode])})
		}
		allocs, err := readAllocations(q, tx, id)
		if err != nil {
			return err
		}
		ids := make([]uuid.UUID, len(allocs))
		for i, a := range allocs {
			ids[i] = a.docID
		}
		if _, err := lockDocs(q, tx, s.docType, ids, true); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE payments SET status = 'cancelled', cancelled_by = $2, cancelled_at = now(),
			cancel_reason = $3, cancel_effective_on = $4, bounced = $5, version = version + 1 WHERE id = $1`,
			id, q.p.UserID, in.Reason, effective, in.Bounced); err != nil {
			return err
		}
		if err := settle(q, tx, s.docType, allocs, -1); err != nil {
			return err
		}
		if err := recordAllocationEvents(q.ctx, tx, q.company, id, q.p.UserID, s.docType, effective, -1, allocs); err != nil {
			return err
		}
		if err := ledger.ReverseOn(q.ctx, tx, ledger.SourcePayment, id, q.p.UserID, in.Reason, &effective); err != nil {
			return err
		}
		q.audit(tx, "finance.payment_cancelled", "payment", id.String(), map[string]any{"kind": s.kind, "number": s.num(),
			"branch": s.branchNm, "party": s.partyName, "amount": tax.Money(s.amount), "reason": in.Reason,
			"effectiveDate": effective.Format(tax.DateLayout), "bounced": in.Bounced})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) deletePayment(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "paymentID")
	if !ok {
		return
	}
	q := begin(r)
	err := h.tx(q, resPayment, authz.Delete, func(tx pgx.Tx) error {
		s, err := h.lockPayment(q, tx, id)
		if err != nil {
			return err
		}
		if !q.perms.CanAt(resPayment, authz.Delete, s.branch) {
			return forbidden(fmt.Sprintf("You cannot delete payments and receipts at %s.", s.branchNm))
		}
		if s.status != "draft" {
			return conflict("not_draft", "A numbered "+strings.ToLower(s.label)+" cannot be deleted. Cancel it instead.")
		}
		if _, err := tx.Exec(q.ctx, `UPDATE payments SET deleted_at = now(), deleted_by = $2, updated_by = $2, updated_at = now() WHERE id = $1`,
			id, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "finance.payment_deleted", "payment", id.String(), map[string]any{"kind": s.kind, "branch": s.branchNm,
			"party": s.partyName, "amount": tax.Money(s.amount)})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// allocatePayment changes which invoices or bills an approved receipt or payment settles, for
// example to use an advance against a later invoice. The ledger does not change: the party's
// balance already includes the whole amount.
func (h *Handler) allocatePayment(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "paymentID")
	if !ok {
		return
	}
	var in struct {
		Allocations []allocationInput `json:"allocations"`
		Version     int               `json:"version"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	var version int
	err := h.tx(q, resPayment, authz.Edit, func(tx pgx.Tx) error {
		s, err := h.lockPayment(q, tx, id)
		if err != nil {
			return err
		}
		if !q.perms.CanAt(resPayment, authz.Edit, s.branch) {
			return forbidden(fmt.Sprintf("You cannot change payments and receipts at %s.", s.branchNm))
		}
		if s.status != "posted" {
			return conflict("not_posted", "Only approved receipts and payments are allocated this way. Edit a draft instead.")
		}
		if in.Version != s.version {
			return conflict("stale", "Someone else changed this after you opened it. Reload it to see their changes.")
		}
		pin := paymentInput{Kind: s.kind, PartyID: s.partyID, Allocations: in.Allocations}
		p, _ := parsePayment(&pin)
		p.amount, p.branch = s.amount, branchInfo{ID: s.branch, Name: s.branchNm}
		bad := map[string]string{}
		for k, v := range p.allocErrors(in.Allocations) {
			bad[k] = v
		}
		// The payment's row is locked (lockPayment), so approved refunds read here stay true; the new
		// allocations replace the old ones, so only the refunds are added to them.
		_, refunded, err := advanceUse(q, tx, id)
		if err != nil {
			return err
		}
		if advanceLeft(s.amount, p.allocated, refunded) < 0 {
			bad["allocations"] = fmt.Sprintf("You have allocated %s, more than the %s %s", tax.Rupees(p.allocated), tax.Rupees(s.amount), p.kindLabel)
			if refunded > 0 {
				bad["allocations"] += fmt.Sprintf(" less the %s refunded", tax.Rupees(refunded))
			}
			bad["allocations"] += "."
		}
		if len(bad) > 0 {
			return invalid(bad)
		}
		old, err := readAllocations(q, tx, id)
		if err != nil {
			return err
		}
		already := map[uuid.UUID]int64{}
		idSet := map[uuid.UUID]bool{}
		for _, a := range old {
			already[a.docID] = a.amount
			idSet[a.docID] = true
		}
		for _, a := range p.allocs {
			idSet[a.docID] = true
		}
		ids := make([]uuid.UUID, 0, len(idSet))
		for k := range idSet {
			ids = append(ids, k)
		}
		docs, err := lockDocs(q, tx, s.docType, ids, true)
		if err != nil {
			return err
		}
		if bad := checkAllocations(p, docs, already); len(bad) > 0 {
			return invalid(bad)
		}
		if s.kind == "payment" {
			var section string
			if err := tx.QueryRow(q.ctx, `SELECT COALESCE(tds_section, '') FROM payments WHERE id = $1`, id).Scan(&section); err != nil {
				return err
			}
			if section != "" {
				if err := refuseBillWithholdingAgain(q, tx, id); err != nil {
					return err
				}
			}
		}
		if err := settle(q, tx, s.docType, old, -1); err != nil {
			return err
		}
		if err := recordAllocationEvents(q.ctx, tx, q.company, id, q.p.UserID, s.docType, tax.Today(), -1, old); err != nil {
			return err
		}
		if err := h.writeAllocations(q, tx, id, s.docType, p.allocs); err != nil {
			return err
		}
		if err := settle(q, tx, s.docType, p.allocs, 1); err != nil {
			return err
		}
		if err := recordAllocationEvents(q.ctx, tx, q.company, id, q.p.UserID, s.docType, tax.Today(), 1, p.allocs); err != nil {
			return err
		}
		if err := tx.QueryRow(q.ctx, `UPDATE payments SET version = version + 1, updated_by = $2, updated_at = now() WHERE id = $1
			RETURNING version`, id, q.p.UserID).Scan(&version); err != nil {
			return err
		}
		q.audit(tx, "finance.payment_allocated", "payment", id.String(), map[string]any{"kind": s.kind, "number": s.num(),
			"party": s.partyName, "documents": len(p.allocs), "allocated": tax.Money(p.allocated), "amount": tax.Money(s.amount)})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"id": id, "version": version})
}

// allocErrors picks out the allocation errors parsePayment found, for a request that has only
// allocations.
func (p *parsedPayment) allocErrors(list []allocationInput) map[string]string {
	pin := paymentInput{Kind: p.kind, Allocations: list}
	_, f := parsePayment(&pin)
	out := map[string]string{}
	for k, v := range f {
		if strings.HasPrefix(k, "allocations.") {
			out[k] = v
		}
	}
	return out
}
