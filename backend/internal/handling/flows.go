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

// The remaining H&T flows (Rajan, 29 Dec 2026): transit shortage claims and gang weekly settlement.
// Own-truck trip costs are rake expenses linked to a load (rakework.go addJobExpense). Goods held in a
// warehouse, their deliveries and their shortages are the Warehouse (CNF) module's, not H&T's.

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

// createClaim records a shortage claim, in draft: goods short in transit on a truck the warehouse or
// the party received short. Evidence is required; nothing posts until it is approved.
func (h *Handler) createClaim(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BranchID, LoadID, ClaimDate, Quantity, ValueRate, VendorAmount, RecoveryAmount, Evidence string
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
	source, err := uuid.Parse(in.LoadID)
	if err != nil {
		f["loadId"] = "Choose the truck that arrived short."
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
		f["evidence"] = "Give the evidence: the signed challan or weighbridge slip that shows the shortage (3 to 300 characters)."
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
		var job, load, transporter *uuid.UUID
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
		if _, err := tx.Exec(q.ctx, `INSERT INTO handling_claims (id, company_id, branch_id, claim_no, kind, customer_id, job_id, load_id, goods, claim_date,
			quantity, value_rate, vendor_amount, transporter_id, recovery_amount, evidence, created_by)
			VALUES ($1, $2, $3, $4, 'transit', $5, $6, $7, $8, $9, $10::numeric, $11::numeric, $12::numeric, $13, $14::numeric, $15, $16)`,
			out.ID, q.company, branch, out.ClaimNo, vendor, job, load, goods, day, q3(qty), tax.Money(rate), tax.Money(vendorAmt), transporter, tax.Money(recovery), evidence, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "claim_made", "handling_claim", out.ID.String(), map[string]any{"claim": out.ClaimNo, "vendorAmount": tax.Money(vendorAmt), "recovery": tax.Money(recovery)})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
}

// lockClaim reads a claim for a change, with the user's right at its branch.
// partyKind names a supplier line, or none when there is no party.
func partyKind(id *uuid.UUID) string {
	if id == nil {
		return ""
	}
	return "supplier"
}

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
		// HT-10 / #140 handoff: the claim journal names its parties, the vendor (a customer) on the claim
		// payable and the transporter's party ledger (a supplier) on the recovery, so party ledgers and
		// Common's party checks see them. Past claim journals are not rewritten.
		var vendorID uuid.UUID
		var transporterParty *uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT c.claim_no, cu.name, c.kind, c.goods, (c.vendor_amount * 100)::bigint, (c.recovery_amount * 100)::bigint, t.name, c.customer_id, t.supplier_id,
			COALESCE((SELECT 'rake ' || j.job_no || ' truck ' || l.truck_no FROM handling_loads l JOIN handling_jobs j ON j.id = l.job_id WHERE l.id = c.load_id), '')
			FROM handling_claims c JOIN customers cu ON cu.id = c.customer_id LEFT JOIN handling_transporters t ON t.id = c.transporter_id WHERE c.id = $1`, id).
			Scan(&e.Number, &vendor, &kind, &goods, &vendorAmt, &recovery, &transporter, &vendorID, &transporterParty, &ref); err != nil {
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
				ledger.JournalLine{Account: accounts[claimPayableCode], Branch: branch, Credit: vendorAmt, Narration: "Claim payable to " + vendor, PartyType: "customer", PartyID: &vendorID})
		}
		if recovery > 0 {
			e.Lines = append(e.Lines,
				ledger.JournalLine{Account: accounts[claimRecoverableCode], Branch: branch, Debit: recovery, Narration: "Recoverable from " + *transporter, PartyType: partyKind(transporterParty), PartyID: transporterParty},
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

// listClaims lists a branch's transit shortage claims, the vendor's claim and the transporter's recovery apart.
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
			            FROM handling_loads l JOIN handling_jobs j ON j.id = l.job_id WHERE l.id = c.load_id), ''),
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
// payAllocation is one live allocation of a payment to a gang wage bill, with the payment's state.
type payAllocation struct {
	PaymentID uuid.UUID `json:"paymentId"`
	PaymentNo *string   `json:"paymentNo"`
	Status    string    `json:"status"` // draft (created, not approved: not paid) or posted
	Date      string    `json:"date"`
	Amount    string    `json:"amount"`
}

// draftPayment is a payment created for gang wage bills and not yet approved.
type draftPayment struct {
	PaymentID uuid.UUID   `json:"paymentId"`
	Date      string      `json:"date"`
	Bills     []uuid.UUID `json:"bills"` // the labour bill ids it allocates to
	// HT-05: the whole payment as Finance holds it, so it is shown in full before anyone approves
	// it, and a retry resumes only a payment that matches the intent exactly.
	Version   int       `json:"version"`
	BranchID  uuid.UUID `json:"branchId"`
	PartyID   uuid.UUID `json:"partyId"`
	Party     string    `json:"party"`
	AccountID uuid.UUID `json:"accountId"`
	Account   string    `json:"account"`
	Amount    string    `json:"amount"`
	Mode      string    `json:"mode"`
	// HT-09: the cheque or transfer instrument, so a draft is shown and compared in full.
	InstrumentNo   string `json:"instrumentNo"`
	InstrumentDate string `json:"instrumentDate"`
	Reference      string `json:"reference"`
	CreatedBy      string `json:"createdBy"`
	// HT-11: the draft's request key, answered only to the user who made it, so that user's screen
	// recognises its own payment by identity, never by equal values.
	RequestKey  *string           `json:"requestKey,omitempty"`
	Allocations []draftAllocation `json:"allocations"`
	Complete    bool              `json:"complete"` // every allocation is to a bill listed here
}

type draftAllocation struct {
	DocID  uuid.UUID `json:"docId"`
	BillNo string    `json:"billNo"`
	Amount string    `json:"amount"`
	Listed bool      `json:"listed"`
}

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
		ID      uuid.UUID `json:"id"`
		BillID  uuid.UUID `json:"purchaseBillId"`
		EntryNo string    `json:"entryNo"`
		RakeNo  int       `json:"rakeNo"`
		RRNo    string    `json:"rrNo"`
		BillNo  *string   `json:"purchaseBillNo"`
		Date    string    `json:"date"`
		Total   string    `json:"total"`
		Paid    string    `json:"paid"`
		// HT-12: Finance's own rule for what a bill still owes: its total less what payments settled
		// (TDS withheld on a payment is part of what it settled) and less what debit notes credited.
		Credited string `json:"credited"`
		// HT-13: tax withheld on the bill itself, which Finance also takes off what it owes. On this
		// build a purchase bill carries none (withholding is on the payment, inside Paid); the
		// integration with Common (#140) reads its purchase-of-goods withholding, never set on a
		// labour bill, which is a service.
		Withheld string   `json:"withheld"`
		Due      string   `json:"due"`
		Payments []string `json:"payments"`
		// HT-01: each live allocation with its payment's state, so a draft (created, not yet approved)
		// is never shown or counted as paid, and a retry resumes it instead of making another.
		Allocations []payAllocation `json:"allocations"`
		Pending     string          `json:"pending,omitempty"` // allocated by draft payments: not paid, not due again
		Payable     string          `json:"payable,omitempty"` // due less pending: what a new payment may take
		// Awaiting: a payment for this bill waits for approval (HT-08: all a viewer without the
		// Finance payment right at this branch learns of it).
		Awaiting bool `json:"awaiting"`
	}
	var out struct {
		Gang string `json:"gang"`
		// Drafts: payments created for these bills and not yet approved (a lost answer, a failed
		// approval), which the screen resumes rather than paying again (HT-01).
		Drafts     []draftPayment `json:"drafts"`
		SupplierID uuid.UUID      `json:"supplierId"`
		Bills      []bill         `json:"bills"`
		Total      string         `json:"total"`
		Paid       string         `json:"paid"`
		Due        string         `json:"due"`
		// HT-08: what this user may see and do with Finance's payments at this branch.
		FinanceHidden bool `json:"financeHidden"`
		CanPay        bool `json:"canPay"`
	}
	q := begin(r)
	err = h.tx(q, ResLabour, authz.View, func(tx pgx.Tx) error {
		if !q.branchAllowed(ResLabour, authz.View, branch) {
			return errNoAccess
		}
		// HT-08: payment numbers, drafts, accounts, amounts in drafts and who made them are Finance's;
		// they are answered only to a user with the Finance payment right at this branch. Anyone
		// else sees each bill's amount, paid and due, and whether a payment awaits approval.
		finView := q.branchAllowed("finance.payment", authz.View, branch) || q.branchAllowed("finance.payment", authz.Approve, branch)
		out.CanPay = q.branchAllowed("finance.payment", authz.Approve, branch) && q.branchAllowed("finance.payment", authz.Create, branch)
		out.FinanceHidden = !finView
		var gb uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, code || ' ' || name, supplier_id FROM handling_gangs WHERE id = $1`, gang).Scan(&gb, &out.Gang, &out.SupplierID); err != nil || gb != branch {
			return fieldErrors{"gang": "Choose a gang of this branch."}
		}
		rows, err := tx.Query(q.ctx, `SELECT lb.id, p.id, lb.entry_no, j.job_no, j.rr_no, p.bill_no, p.bill_date::text, (p.total * 100)::bigint, (p.amount_paid * 100)::bigint, (p.amount_credited * 100)::bigint,
			COALESCE((SELECT array_agg(CASE WHEN pm.status = 'draft' THEN 'Draft, not approved' ELSE COALESCE(pm.payment_no, '') END || ' ' || to_char(pm.payment_date, 'DD/MM/YYYY') || ' Rs ' || a.amount ORDER BY pm.payment_date, pm.id)
			            FROM payment_allocations a JOIN payments pm ON pm.id = a.payment_id WHERE a.doc_id = p.id AND pm.status <> 'cancelled' AND pm.deleted_at IS NULL), '{}'),
			COALESCE((SELECT json_agg(json_build_object('paymentId', pm.id, 'paymentNo', pm.payment_no, 'status', pm.status, 'date', pm.payment_date::text, 'amount', a.amount::text) ORDER BY pm.payment_date, pm.id)
			            FROM payment_allocations a JOIN payments pm ON pm.id = a.payment_id WHERE a.doc_id = p.id AND pm.status <> 'cancelled' AND pm.deleted_at IS NULL), '[]'),
			COALESCE((SELECT (sum(a.amount) * 100)::bigint FROM payment_allocations a JOIN payments pm ON pm.id = a.payment_id
			            WHERE a.doc_id = p.id AND pm.status = 'draft' AND pm.deleted_at IS NULL), 0)
			FROM handling_labour_bills lb JOIN purchase_bills p ON p.id = lb.purchase_bill_id JOIN handling_jobs j ON j.id = lb.job_id
			WHERE lb.branch_id = $1 AND lb.gang_id = $2 AND lb.cancelled_at IS NULL AND p.status = 'posted' AND p.bill_date BETWEEN $3 AND $4
			ORDER BY p.bill_date, j.job_no`, branch, gang, from, to)
		if err != nil {
			return err
		}
		var total, paid, credited int64
		out.Bills, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (bill, error) {
			var x bill
			var t, p, cr, pend int64
			if err := r.Scan(&x.ID, &x.BillID, &x.EntryNo, &x.RakeNo, &x.RRNo, &x.BillNo, &x.Date, &t, &p, &cr, &x.Payments, &x.Allocations, &pend); err != nil {
				return x, err
			}
			total, paid, credited = total+t, paid+p, credited+cr
			due := max(t-p-cr, 0)
			x.Total, x.Paid, x.Credited, x.Due, x.Pending = tax.Money(t), tax.Money(p), tax.Money(cr), tax.Money(due), tax.Money(pend)
			x.Withheld = tax.Money(0)
			x.Payable = tax.Money(max(due-pend, 0))
			return x, nil
		})
		if err != nil {
			return err
		}
		out.Total, out.Paid, out.Due = tax.Money(total), tax.Money(paid), tax.Money(max(total-paid-credited, 0))
		for i := range out.Bills {
			out.Bills[i].Awaiting = out.Bills[i].Pending != "0.00"
		}
		if !finView {
			for i := range out.Bills {
				out.Bills[i].Payments, out.Bills[i].Allocations = []string{}, []payAllocation{}
				out.Bills[i].Pending, out.Bills[i].Payable = "", ""
			}
			out.Drafts = []draftPayment{}
			return nil
		}
		// The draft payments of these bills, each once, with the bills it allocates to.
		drafts := map[uuid.UUID]*draftPayment{}
		order := []uuid.UUID{}
		for _, b := range out.Bills {
			for _, a := range b.Allocations {
				if a.Status != "draft" {
					continue
				}
				d := drafts[a.PaymentID]
				if d == nil {
					d = &draftPayment{PaymentID: a.PaymentID, Date: a.Date, Bills: []uuid.UUID{}}
					drafts[a.PaymentID] = d
					order = append(order, a.PaymentID)
				}
				d.Bills = append(d.Bills, b.ID)
			}
		}
		out.Drafts = []draftPayment{}
		listed := map[uuid.UUID]bool{}
		for _, b := range out.Bills {
			listed[b.BillID] = true
		}
		for _, id := range order {
			d := drafts[id]
			if err := tx.QueryRow(q.ctx, `SELECT p.version, p.branch_id, p.party_id, p.party_name, p.account_id, a.code || ' · ' || a.name, p.amount::text, p.mode,
				COALESCE(p.instrument_no, ''), COALESCE(to_char(p.instrument_date, 'YYYY-MM-DD'), ''), COALESCE(p.reference, ''), u.full_name,
				CASE WHEN p.created_by = $2 THEN p.idempotency_key::text END
				FROM payments p JOIN accounts a ON a.id = p.account_id JOIN users u ON u.id = p.created_by WHERE p.id = $1`, id, q.p.UserID).
				Scan(&d.Version, &d.BranchID, &d.PartyID, &d.Party, &d.AccountID, &d.Account, &d.Amount, &d.Mode, &d.InstrumentNo, &d.InstrumentDate, &d.Reference, &d.CreatedBy, &d.RequestKey); err != nil {
				return err
			}
			rows, err := tx.Query(q.ctx, `SELECT a.doc_id, COALESCE(pb.bill_no, pb.id::text), a.amount::text FROM payment_allocations a LEFT JOIN purchase_bills pb ON pb.id = a.doc_id
				WHERE a.payment_id = $1 ORDER BY a.doc_id`, id)
			if err != nil {
				return err
			}
			d.Allocations, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (draftAllocation, error) {
				var x draftAllocation
				err := r.Scan(&x.DocID, &x.BillNo, &x.Amount)
				x.Listed = listed[x.DocID]
				return x, err
			})
			if err != nil {
				return err
			}
			d.Complete = d.BranchID == branch && d.PartyID == out.SupplierID
			for _, a := range d.Allocations {
				d.Complete = d.Complete && a.Listed
			}
			out.Drafts = append(out.Drafts, *d)
		}
		return nil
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
