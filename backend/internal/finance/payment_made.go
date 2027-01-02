package finance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/codes"
	"spjerp/internal/ledger"
	"spjerp/internal/tax"
)

// Payment Made kinds. A supplier payment, a customer refund and an employee advance settle
// different documents. A customer Credit Receipt stays a receipt and is not one of these.
const (
	MadeSupplier = "supplier_payment"
	MadeRefund   = "customer_refund"
	MadeAdvance  = "employee_advance"
	MadeReceipt  = "customer_receipt"
)

// PaymentMadeError is a refusal the module can show. The caller rolls the transaction back.
type PaymentMadeError struct {
	Code string
	Msg  string
}

func (e *PaymentMadeError) Error() string { return e.Msg }

func madeRefuse(code, msg string) error { return &PaymentMadeError{Code: code, Msg: msg} }

// MadeAllocation is one open document a Payment Made settles.
type MadeAllocation struct {
	DocID  uuid.UUID
	Amount int64 // paise
}

// PaymentMade is one pump Payment Made, posted inside the caller's transaction.
type PaymentMade struct {
	Company        uuid.UUID
	Branch         uuid.UUID
	Kind           string
	Party          uuid.UUID
	Account        uuid.UUID
	User           uuid.UUID
	Date           time.Time
	Amount         int64 // paise
	Mode           string
	InstrumentNo   string
	InstrumentDate string
	Reference      string
	Narration      string
	IdempotencyKey uuid.UUID
	Allocations    []MadeAllocation
}

// PostedPaymentMade is the document Payment Made wrote, or the one a repeated key already wrote.
type PostedPaymentMade struct {
	ID        uuid.UUID
	IDs       []uuid.UUID
	Number    string
	Kind      string
	Allocated int64
	OnAccount int64
	Replay    bool
}

// EligibleMadeDoc is one document this Payment Made may settle.
type EligibleMadeDoc struct {
	ID          uuid.UUID
	Number      string
	Date        string
	Outstanding int64
}

// EligiblePaymentMade lists the open documents this kind may settle. An employee advance has
// none: bill-wise settlement of a staff advance is not supported.
func EligiblePaymentMade(ctx context.Context, tx pgx.Tx, company, branch uuid.UUID, kind string, party uuid.UUID) ([]EligibleMadeDoc, error) {
	switch kind {
	case MadeSupplier:
		return openPurchaseBills(ctx, tx, company, branch, party)
	case MadeReceipt:
		return openSalesInvoices(ctx, tx, company, branch, party)
	case MadeRefund:
		return openCustomerAdvances(ctx, tx, company, branch, party)
	case MadeAdvance:
		return nil, nil
	default:
		return nil, madeRefuse("unsupported", "Payment Made is a supplier payment, a customer refund, an employee advance or a customer Credit Receipt.")
	}
}

// PostPaymentMade posts one Payment Made and its allocations in the caller's transaction.
// A repeated idempotency key returns the document already posted and writes nothing more.
func PostPaymentMade(ctx context.Context, tx pgx.Tx, in PaymentMade) (PostedPaymentMade, error) {
	if in.Company == uuid.Nil || in.Branch == uuid.Nil || in.Party == uuid.Nil || in.Account == uuid.Nil || in.User == uuid.Nil || in.IdempotencyKey == uuid.Nil {
		return PostedPaymentMade{}, madeRefuse("validation", "Payment Made needs a company, branch, party, account, user and request identity.")
	}
	if in.Amount <= 0 {
		return PostedPaymentMade{}, madeRefuse("validation", "The amount must be more than zero.")
	}
	if in.Mode == "" {
		in.Mode = "cash"
	}
	if _, ok := paymentModes[in.Mode]; !ok {
		return PostedPaymentMade{}, madeRefuse("validation", "Choose cash, cheque, transfer, UPI or card.")
	}
	in.InstrumentNo = strings.TrimSpace(in.InstrumentNo)
	in.Reference = strings.TrimSpace(in.Reference)
	if len([]rune(in.InstrumentNo)) > 40 {
		return PostedPaymentMade{}, madeRefuse("validation", "Use at most 40 characters.")
	}
	if in.Mode == "cheque" && in.InstrumentNo == "" {
		return PostedPaymentMade{}, madeRefuse("validation", "Enter the cheque number.")
	}
	if in.Mode == "cash" {
		in.InstrumentNo, in.InstrumentDate = "", ""
	}
	if in.InstrumentDate != "" {
		if _, err := time.Parse(tax.DateLayout, in.InstrumentDate); err != nil {
			return PostedPaymentMade{}, madeRefuse("validation", "Use a date like 2026-04-01.")
		}
	}
	if len([]rune(in.Reference)) > 40 {
		return PostedPaymentMade{}, madeRefuse("validation", "Use at most 40 characters.")
	}
	day := in.Date
	if day.IsZero() {
		day = tax.Today()
	}
	if day.After(tax.Today()) {
		return PostedPaymentMade{}, madeRefuse("future_date", "Payment Made dated in the future cannot be approved yet.")
	}
	if err := ledger.CheckOpen(ctx, tx, in.Company, day); err != nil {
		return PostedPaymentMade{}, err
	}
	if prior, ok, err := replayMadeOperation(ctx, tx, in, day); err != nil || ok {
		return prior, err
	}
	switch in.Kind {
	case MadeSupplier:
		return postSupplierPayment(ctx, tx, in, day)
	case MadeReceipt:
		return postCustomerReceipt(ctx, tx, in, day)
	case MadeRefund:
		return postCustomerRefund(ctx, tx, in, day)
	case MadeAdvance:
		return postEmployeeAdvance(ctx, tx, in, day)
	default:
		return PostedPaymentMade{}, madeRefuse("unsupported", "Payment Made is a supplier payment, a customer refund, an employee advance or a customer Credit Receipt.")
	}
}

// CancelPaymentMade reverses a posted Payment Made and takes its allocations back.
// A repeated cancel of the same document writes nothing more.
func CancelPaymentMade(ctx context.Context, tx pgx.Tx, company, id, user uuid.UUID, kind, reason string, on time.Time) error {
	reason = strings.TrimSpace(reason)
	if n := len([]rune(reason)); n < 3 || n > 200 {
		return madeRefuse("validation", "Give a reason of 3 to 200 characters.")
	}
	if on.IsZero() {
		on = tax.Today()
	}
	if on.After(tax.Today()) {
		return madeRefuse("validation", "The cancellation cannot take effect after today.")
	}
	if user == uuid.Nil {
		return madeRefuse("validation", "The cancellation needs the user who asked for it.")
	}
	switch kind {
	case MadeSupplier, MadeReceipt:
		return cancelMadePayment(ctx, tx, company, id, user, kind, reason, on)
	case MadeRefund, MadeAdvance:
		return cancelMadeJournal(ctx, tx, company, id, user, kind, reason, on)
	default:
		return madeRefuse("unsupported", "Payment Made is a supplier payment, a customer refund, an employee advance or a customer Credit Receipt.")
	}
}

func postSupplierPayment(ctx context.Context, tx pgx.Tx, in PaymentMade, day time.Time) (PostedPaymentMade, error) {
	if prior, ok, err := replayPayment(ctx, tx, in, day, MadeSupplier); err != nil || ok {
		return prior, err
	}
	name, err := partyName(ctx, tx, "suppliers", in.Company, in.Party)
	if err != nil {
		return PostedPaymentMade{}, err
	}
	if err := checkCashAccount(ctx, tx, in.Company, in.Account); err != nil {
		return PostedPaymentMade{}, err
	}
	allocs, allocated, err := checkBillAllocations(ctx, tx, in, "purchase.bill")
	if err != nil {
		return PostedPaymentMade{}, err
	}
	id, number, err := insertPostedPayment(ctx, tx, in, day, "payment", "supplier", name)
	if err != nil {
		return PostedPaymentMade{}, err
	}
	if err := writeMadeAllocations(ctx, tx, in.Company, id, "purchase.bill", allocs); err != nil {
		return PostedPaymentMade{}, err
	}
	if err := settleMade(ctx, tx, "purchase.bill", allocs, 1); err != nil {
		return PostedPaymentMade{}, err
	}
	if err := recordAllocationEvents(ctx, tx, in.Company, id, in.User, "purchase.bill", day, 1, allocs); err != nil {
		return PostedPaymentMade{}, err
	}
	if err := ledger.Payment(ctx, tx, id, in.User); err != nil {
		return PostedPaymentMade{}, err
	}
	out := PostedPaymentMade{ID: id, IDs: []uuid.UUID{id}, Number: number, Kind: MadeSupplier, Allocated: allocated, OnAccount: in.Amount - allocated}
	return out, recordMade(ctx, tx, in, day, out)
}

func postCustomerReceipt(ctx context.Context, tx pgx.Tx, in PaymentMade, day time.Time) (PostedPaymentMade, error) {
	if prior, ok, err := replayPayment(ctx, tx, in, day, MadeReceipt); err != nil || ok {
		return prior, err
	}
	name, err := partyName(ctx, tx, "customers", in.Company, in.Party)
	if err != nil {
		return PostedPaymentMade{}, err
	}
	if err := checkCashAccount(ctx, tx, in.Company, in.Account); err != nil {
		return PostedPaymentMade{}, err
	}
	allocs, allocated, err := checkBillAllocations(ctx, tx, in, "sales.invoice")
	if err != nil {
		return PostedPaymentMade{}, err
	}
	id, number, err := insertPostedPayment(ctx, tx, in, day, "receipt", "customer", name)
	if err != nil {
		return PostedPaymentMade{}, err
	}
	if err := writeMadeAllocations(ctx, tx, in.Company, id, "sales.invoice", allocs); err != nil {
		return PostedPaymentMade{}, err
	}
	if err := settleMade(ctx, tx, "sales.invoice", allocs, 1); err != nil {
		return PostedPaymentMade{}, err
	}
	if err := recordAllocationEvents(ctx, tx, in.Company, id, in.User, "sales.invoice", day, 1, allocs); err != nil {
		return PostedPaymentMade{}, err
	}
	if err := ledger.Payment(ctx, tx, id, in.User); err != nil {
		return PostedPaymentMade{}, err
	}
	out := PostedPaymentMade{ID: id, IDs: []uuid.UUID{id}, Number: number, Kind: MadeReceipt, Allocated: allocated, OnAccount: in.Amount - allocated}
	return out, recordMade(ctx, tx, in, day, out)
}

func postCustomerRefund(ctx context.Context, tx pgx.Tx, in PaymentMade, day time.Time) (PostedPaymentMade, error) {
	if prior, ok, err := replayRefund(ctx, tx, in, day); err != nil || ok {
		return prior, err
	}
	name, err := partyName(ctx, tx, "customers", in.Company, in.Party)
	if err != nil {
		return PostedPaymentMade{}, err
	}
	if err := checkCashAccount(ctx, tx, in.Company, in.Account); err != nil {
		return PostedPaymentMade{}, err
	}
	if len(in.Allocations) == 0 {
		id, number, err := postRefundJournal(ctx, tx, in, day, name, uuid.Nil, in.Amount, 0)
		if err != nil {
			return PostedPaymentMade{}, err
		}
		out := PostedPaymentMade{ID: id, IDs: []uuid.UUID{id}, Number: number, Kind: MadeRefund, OnAccount: in.Amount}
		return out, recordMade(ctx, tx, in, day, out)
	}
	var allocated int64
	var first uuid.UUID
	var firstNo string
	var ids []uuid.UUID
	seen := map[uuid.UUID]bool{}
	for i, a := range in.Allocations {
		if a.DocID == uuid.Nil || a.Amount <= 0 || seen[a.DocID] {
			return PostedPaymentMade{}, madeRefuse("validation", "Choose each receipt once, with an amount.")
		}
		seen[a.DocID] = true
		left, party, branch, status, kind, err := lockAdvance(ctx, tx, in.Company, a.DocID)
		if err != nil {
			return PostedPaymentMade{}, err
		}
		if kind != "receipt" || status != "posted" {
			return PostedPaymentMade{}, madeRefuse("validation", "A customer refund settles an approved receipt advance.")
		}
		if party != in.Party {
			return PostedPaymentMade{}, madeRefuse("party_mismatch", "That receipt is for another customer.")
		}
		if branch != in.Branch {
			return PostedPaymentMade{}, madeRefuse("validation", "That receipt belongs to another branch.")
		}
		if a.Amount > left {
			return PostedPaymentMade{}, madeRefuse("overpayment", "Only "+tax.Rupees(left)+" of that receipt is still an advance.")
		}
		allocated += a.Amount
		id, number, err := postRefundJournal(ctx, tx, in, day, name, a.DocID, a.Amount, i)
		if err != nil {
			return PostedPaymentMade{}, err
		}
		ids = append(ids, id)
		if i == 0 {
			first, firstNo = id, number
		}
	}
	if allocated > in.Amount {
		return PostedPaymentMade{}, madeRefuse("overpayment", "More is allocated than the refund.")
	}
	if rest := in.Amount - allocated; rest > 0 {
		id, _, err := postRefundJournal(ctx, tx, in, day, name, uuid.Nil, rest, len(in.Allocations))
		if err != nil {
			return PostedPaymentMade{}, err
		}
		ids = append(ids, id)
	}
	out := PostedPaymentMade{ID: first, IDs: ids, Number: firstNo, Kind: MadeRefund, Allocated: allocated, OnAccount: in.Amount - allocated}
	return out, recordMade(ctx, tx, in, day, out)
}

func postEmployeeAdvance(ctx context.Context, tx pgx.Tx, in PaymentMade, day time.Time) (PostedPaymentMade, error) {
	if len(in.Allocations) > 0 {
		return PostedPaymentMade{}, madeRefuse("unsupported", "An employee advance is not settled against bills. Leave the allocations empty.")
	}
	key := madeSourceID(in.IdempotencyKey, 0)
	if prior, ok, err := replayJournal(ctx, tx, in, day, key); err != nil || ok {
		prior.Kind = MadeAdvance
		return prior, err
	}
	var name string
	var active bool
	err := tx.QueryRow(ctx, `SELECT name, leaving_date IS NULL OR leaving_date >= $3 FROM employees WHERE id = $1 AND company_id = $2`, in.Party, in.Company, day).Scan(&name, &active)
	if errors.Is(err, pgx.ErrNoRows) {
		return PostedPaymentMade{}, madeRefuse("validation", "Choose an employee of this company.")
	}
	if err != nil {
		return PostedPaymentMade{}, err
	}
	if !active {
		return PostedPaymentMade{}, madeRefuse("validation", name+" has left.")
	}
	if err := checkCashAccount(ctx, tx, in.Company, in.Account); err != nil {
		return PostedPaymentMade{}, err
	}
	number, err := nextMadeNumber(ctx, tx, in.Company, in.Branch, day, "finance.journal", "JV")
	if err != nil {
		return PostedPaymentMade{}, err
	}
	note := in.Narration
	if note == "" {
		note = "Advance to " + name
	}
	advances, err := systemAccount(ctx, tx, in.Company, ledger.KeySalaryAdvances)
	if err != nil {
		return PostedPaymentMade{}, err
	}
	id, err := postManualMade(ctx, tx, in, day, number, note, key, "JV", uuid.Nil, []madeLine{
		{account: advances, debit: in.Amount},
		{account: in.Account, credit: in.Amount},
	})
	if err != nil {
		return PostedPaymentMade{}, err
	}
	out := PostedPaymentMade{ID: id, IDs: []uuid.UUID{id}, Number: number, Kind: MadeAdvance, OnAccount: in.Amount}
	return out, recordMade(ctx, tx, in, day, out)
}

func postRefundJournal(ctx context.Context, tx pgx.Tx, in PaymentMade, day time.Time, name string, receipt uuid.UUID, amount int64, n int) (uuid.UUID, string, error) {
	if receipt != uuid.Nil {
		var payDate time.Time
		if err := tx.QueryRow(ctx, `SELECT payment_date FROM payments WHERE id = $1`, receipt).Scan(&payDate); err != nil {
			return uuid.Nil, "", err
		}
		if day.Before(payDate) {
			return uuid.Nil, "", madeRefuse("validation", "A refund cannot be dated before the receipt it pays back.")
		}
	}
	number, err := nextMadeNumber(ctx, tx, in.Company, in.Branch, day, seriesRefund, "RF")
	if err != nil {
		return uuid.Nil, "", err
	}
	note := in.Narration
	if note == "" {
		note = "Refund to " + name
	}
	receivables, err := systemAccount(ctx, tx, in.Company, ledger.KeyReceivables)
	if err != nil {
		return uuid.Nil, "", err
	}
	party := in.Party
	id, err := postManualMade(ctx, tx, in, day, number, note, refundSourceID(in.IdempotencyKey, n), "RF", receipt, []madeLine{
		{account: receivables, debit: amount, partyType: "customer", partyID: &party},
		{account: in.Account, credit: amount},
	})
	if err != nil {
		return uuid.Nil, "", err
	}
	return id, number, nil
}

type madeLine struct {
	account   uuid.UUID
	debit     int64
	credit    int64
	partyType string
	partyID   *uuid.UUID
}

func postManualMade(ctx context.Context, tx pgx.Tx, in PaymentMade, day time.Time, number, note string, key uuid.UUID, vtype string, receipt uuid.UUID, lines []madeLine) (uuid.UUID, error) {
	used := make([]uuid.UUID, 0, len(lines))
	var total int64
	for _, l := range lines {
		used = append(used, l.account)
		total += l.debit
	}
	branch := in.Branch
	if msg, err := ledger.HoldClosedLedgers(ctx, tx, in.Company, &branch, used); err != nil {
		return uuid.Nil, err
	} else if msg != "" {
		return uuid.Nil, madeRefuse("ledger_closed", msg)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, err
	}
	var refundOf any
	if receipt != uuid.Nil {
		refundOf = receipt
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO journal_entries (id, company_id, branch_id, source, entry_no, entry_date, narration, total, status,
		                             idempotency_key, created_by, posted_by, posted_at, voucher_type, refund_payment_id)
		VALUES ($1, $2, $3, 'manual', $4, $5, $6, $7::numeric, 'posted', $8, $9, $9, now(), $10, $11)`,
		id, in.Company, in.Branch, number, day, note, tax.Money(total), key, in.User, vtype, refundOf); err != nil {
		return uuid.Nil, err
	}
	for i, l := range lines {
		if _, err := tx.Exec(ctx, `
			INSERT INTO journal_lines (entry_id, line_no, company_id, branch_id, account_id, party_type, party_id, debit, credit, narration)
			VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''), $7, $8::numeric, $9::numeric, $10)`,
			id, i+1, in.Company, in.Branch, l.account, l.partyType, l.partyID, tax.Money(l.debit), tax.Money(l.credit), note); err != nil {
			return uuid.Nil, err
		}
	}
	return id, nil
}

func systemAccount(ctx context.Context, tx pgx.Tx, company uuid.UUID, key string) (uuid.UUID, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM accounts WHERE company_id = $1 AND system_key = $2`, company, key).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, fmt.Errorf("ledger: the chart of accounts has no %q account", key)
	}
	return id, err
}

func cancelMadePayment(ctx context.Context, tx pgx.Tx, company, id, user uuid.UUID, madeKind, reason string, on time.Time) error {
	var status, kind string
	var date time.Time
	err := tx.QueryRow(ctx, `SELECT status, kind, payment_date FROM payments WHERE id = $1 AND company_id = $2 AND deleted_at IS NULL FOR UPDATE`, id, company).Scan(&status, &kind, &date)
	if err != nil {
		return err
	}
	want := "payment"
	if madeKind == MadeReceipt {
		want = "receipt"
	}
	if kind != want {
		return madeRefuse("validation", "That document is not this Payment Made.")
	}
	if err := requireMadePayment(ctx, tx, company, id, madeKind); err != nil {
		return err
	}
	if status == "cancelled" {
		return nil
	}
	if status != "posted" {
		return madeRefuse("not_posted", "Only an approved Payment Made can be cancelled.")
	}
	if kind == "receipt" {
		var refunds int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM journal_entries WHERE refund_payment_id = $1 AND status = 'posted' AND deleted_at IS NULL`, id).Scan(&refunds); err != nil {
			return err
		}
		if refunds > 0 {
			return madeRefuse("has_refunds", "Refund vouchers pay back part of this receipt. Cancel them first.")
		}
	}
	if on.Before(date) {
		return madeRefuse("validation", "The cancellation cannot take effect before the payment date.")
	}
	if err := ledger.CheckOpen(ctx, tx, company, on); err != nil {
		return err
	}
	docType := "purchase.bill"
	if kind == "receipt" {
		docType = "sales.invoice"
	}
	allocs, err := loadMadeAllocations(ctx, tx, id)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE payments SET status = 'cancelled', cancelled_by = $2, cancelled_at = now(),
		cancel_reason = $3, cancel_effective_on = $4, version = version + 1 WHERE id = $1`, id, user, reason, on); err != nil {
		return err
	}
	if err := settleMade(ctx, tx, docType, allocs, -1); err != nil {
		return err
	}
	if err := recordAllocationEvents(ctx, tx, company, id, user, docType, on, -1, allocs); err != nil {
		return err
	}
	return ledger.ReverseOn(ctx, tx, ledger.SourcePayment, id, user, reason, &on)
}

func cancelMadeJournal(ctx context.Context, tx pgx.Tx, company, id, user uuid.UUID, madeKind, reason string, on time.Time) error {
	ids, err := madeJournalSet(ctx, tx, company, id, madeKind)
	if err != nil {
		return err
	}
	for _, one := range ids {
		if err := requireMadeJournal(ctx, tx, company, one, madeKind); err != nil {
			return err
		}
	}
	for _, one := range ids {
		if err := cancelOneMadeJournal(ctx, tx, company, one, user, madeKind, reason, on); err != nil {
			return err
		}
	}
	return nil
}

func cancelOneMadeJournal(ctx context.Context, tx pgx.Tx, company, id, user uuid.UUID, madeKind, reason string, on time.Time) error {
	var status, source, vtype string
	var date time.Time
	var sourceID *uuid.UUID
	err := tx.QueryRow(ctx, `
		SELECT status, entry_date, source, COALESCE(voucher_type, ''), source_id
		  FROM journal_entries WHERE id = $1 AND company_id = $2 AND deleted_at IS NULL FOR UPDATE`, id, company).
		Scan(&status, &date, &source, &vtype, &sourceID)
	if err != nil {
		return err
	}
	want := "RF"
	if madeKind == MadeAdvance {
		want = "JV"
	}
	if source != "manual" || sourceID != nil || vtype != want {
		return madeRefuse("validation", "That journal is not this Payment Made.")
	}
	if status == "cancelled" {
		return nil
	}
	if status != "posted" {
		return madeRefuse("not_posted", "Only an approved Payment Made can be cancelled.")
	}
	if on.Before(date) {
		return madeRefuse("validation", "The cancellation cannot take effect before the voucher date.")
	}
	if err := ledger.CheckOpen(ctx, tx, company, on); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE journal_entries SET status = 'cancelled', cancelled_by = $2, cancelled_at = now(),
		cancel_reason = $3, version = version + 1 WHERE id = $1`, id, user, reason); err != nil {
		return err
	}
	return ledger.ReverseEntryOn(ctx, tx, id, user, &on)
}

func madeJournalSet(ctx context.Context, tx pgx.Tx, company, id uuid.UUID, madeKind string) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `
		SELECT result FROM operation_keys
		 WHERE company_id = $1 AND operation = $2 AND result->'ids' @> to_jsonb($3::text)`,
		company, "finance.payment_made."+madeKind, id.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var stored struct {
			IDs []uuid.UUID `json:"ids"`
		}
		if err := json.Unmarshal(raw, &stored); err != nil {
			return nil, err
		}
		if len(stored.IDs) > 0 {
			return stored.IDs, nil
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// No operation row: a legacy Payment Made journal was inserted already posted, at version 1.
	// An ordinary voucher is a draft first, and approval raises its version.
	var version int
	var keyPresent bool
	var status string
	if err := tx.QueryRow(ctx, `SELECT version, idempotency_key IS NOT NULL, status FROM journal_entries WHERE id = $1 AND company_id = $2`, id, company).Scan(&version, &keyPresent, &status); err != nil {
		return nil, err
	}
	if !keyPresent || (version != 1 && status != "cancelled") {
		return nil, madeRefuse("validation", "That journal is not this Payment Made.")
	}
	return []uuid.UUID{id}, nil
}

func requireMadePayment(ctx context.Context, tx pgx.Tx, company, id uuid.UUID, madeKind string) error {
	var owned bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM operation_keys
			 WHERE company_id = $1 AND operation = $2 AND (target_id = $3 OR result->'ids' @> to_jsonb($3::text))
		)`, company, "finance.payment_made."+madeKind, id).Scan(&owned); err != nil {
		return err
	}
	if owned {
		return nil
	}
	var version int
	var keyPresent bool
	var status string
	if err := tx.QueryRow(ctx, `SELECT version, idempotency_key IS NOT NULL, status FROM payments WHERE id = $1 AND company_id = $2`, id, company).Scan(&version, &keyPresent, &status); err != nil {
		return err
	}
	// Cancel raises the version. A repeated cancel of that same legacy document stays a no-op.
	if keyPresent && (version == 1 || status == "cancelled") {
		return nil
	}
	return madeRefuse("validation", "That document is not this Payment Made.")
}

func requireMadeJournal(ctx context.Context, tx pgx.Tx, company, id uuid.UUID, madeKind string) error {
	var owned bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM operation_keys
			 WHERE company_id = $1 AND operation = $2 AND (target_id = $3 OR result->'ids' @> to_jsonb($3::text))
		)`, company, "finance.payment_made."+madeKind, id).Scan(&owned); err != nil {
		return err
	}
	if owned {
		return nil
	}
	var version int
	var keyPresent bool
	var status string
	if err := tx.QueryRow(ctx, `SELECT version, idempotency_key IS NOT NULL, status FROM journal_entries WHERE id = $1 AND company_id = $2`, id, company).Scan(&version, &keyPresent, &status); err != nil {
		return err
	}
	if keyPresent && (version == 1 || status == "cancelled") {
		return nil
	}
	return madeRefuse("validation", "That journal is not this Payment Made.")
}

func replayPayment(ctx context.Context, tx pgx.Tx, in PaymentMade, day time.Time, kind string) (PostedPaymentMade, bool, error) {
	var id, branch, party, account uuid.UUID
	var number *string
	var amount, allocated int64
	var storedKind, status string
	var date time.Time
	err := tx.QueryRow(ctx, `
		SELECT p.id, p.payment_no, (p.amount * 100)::bigint,
		       (COALESCE((SELECT sum(a.amount) FROM payment_allocations a WHERE a.payment_id = p.id), 0) * 100)::bigint,
		       p.kind, p.status, p.branch_id, p.party_id, p.account_id, p.payment_date
		  FROM payments p WHERE p.company_id = $1 AND p.idempotency_key = $2 AND p.deleted_at IS NULL`, in.Company, in.IdempotencyKey).
		Scan(&id, &number, &amount, &allocated, &storedKind, &status, &branch, &party, &account, &date)
	if errors.Is(err, pgx.ErrNoRows) {
		var held bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM payments WHERE company_id = $1 AND idempotency_key = $2)`, in.Company, in.IdempotencyKey).Scan(&held); err != nil {
			return PostedPaymentMade{}, false, err
		}
		if held {
			return PostedPaymentMade{}, false, madeRefuse("idempotency_conflict", "This request identity already belongs to a different Payment Made.")
		}
		return PostedPaymentMade{}, false, nil
	}
	if err != nil {
		return PostedPaymentMade{}, false, err
	}
	want := "payment"
	gotKind := MadeSupplier
	if kind == MadeReceipt {
		want = "receipt"
		gotKind = MadeReceipt
	}
	if storedKind != want || branch != in.Branch || party != in.Party || account != in.Account || amount != in.Amount || date.Format("2006-01-02") != day.Format("2006-01-02") {
		return PostedPaymentMade{}, false, madeRefuse("idempotency_conflict", "This request identity already belongs to a different Payment Made.")
	}
	if err := sameMadeAllocations(ctx, tx, id, in.Allocations); err != nil {
		return PostedPaymentMade{}, false, err
	}
	if status == "cancelled" {
		return PostedPaymentMade{}, false, madeRefuse("cancelled", "This request already posted a Payment Made that is now cancelled.")
	}
	if status != "posted" {
		return PostedPaymentMade{}, false, madeRefuse("not_posted", "This request belongs to a Payment Made that is not posted.")
	}
	got := ""
	if number != nil {
		got = *number
	}
	return PostedPaymentMade{ID: id, IDs: []uuid.UUID{id}, Number: got, Kind: gotKind, Allocated: allocated, OnAccount: amount - allocated, Replay: true}, true, nil
}

func replayJournal(ctx context.Context, tx pgx.Tx, in PaymentMade, day time.Time, sourceID uuid.UUID) (PostedPaymentMade, bool, error) {
	var id, branch uuid.UUID
	var number *string
	var amount int64
	var status, vtype string
	var date time.Time
	err := tx.QueryRow(ctx, `
		SELECT id, entry_no, (total * 100)::bigint, status, COALESCE(voucher_type, ''), branch_id, entry_date FROM journal_entries
		 WHERE company_id = $1 AND idempotency_key = $2 AND reversal_of IS NULL AND deleted_at IS NULL`, in.Company, sourceID).
		Scan(&id, &number, &amount, &status, &vtype, &branch, &date)
	if errors.Is(err, pgx.ErrNoRows) {
		var held bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM journal_entries WHERE company_id = $1 AND idempotency_key = $2 AND reversal_of IS NULL)`, in.Company, sourceID).Scan(&held); err != nil {
			return PostedPaymentMade{}, false, err
		}
		if held {
			return PostedPaymentMade{}, false, madeRefuse("idempotency_conflict", "This request identity already belongs to a different Payment Made.")
		}
		return PostedPaymentMade{}, false, nil
	}
	if err != nil {
		return PostedPaymentMade{}, false, err
	}
	if vtype != "JV" || branch != in.Branch || amount != in.Amount || date.Format("2006-01-02") != day.Format("2006-01-02") {
		return PostedPaymentMade{}, false, madeRefuse("idempotency_conflict", "This request identity already belongs to a different Payment Made.")
	}
	var party *uuid.UUID
	var cash uuid.UUID
	if err := tx.QueryRow(ctx, `
		SELECT (SELECT party_id FROM journal_lines WHERE entry_id = $1 AND party_id IS NOT NULL LIMIT 1),
		       (SELECT account_id FROM journal_lines WHERE entry_id = $1 AND credit > 0 LIMIT 1)`, id).Scan(&party, &cash); err != nil {
		return PostedPaymentMade{}, false, err
	}
	if party == nil || *party != in.Party || cash != in.Account {
		return PostedPaymentMade{}, false, madeRefuse("idempotency_conflict", "This request identity already belongs to a different Payment Made.")
	}
	if status == "cancelled" {
		return PostedPaymentMade{}, false, madeRefuse("cancelled", "This request already posted a Payment Made that is now cancelled.")
	}
	got := ""
	if number != nil {
		got = *number
	}
	return PostedPaymentMade{ID: id, IDs: []uuid.UUID{id}, Number: got, Kind: MadeAdvance, OnAccount: amount, Replay: true}, true, nil
}

func replayRefund(ctx context.Context, tx pgx.Tx, in PaymentMade, day time.Time) (PostedPaymentMade, bool, error) {
	var out PostedPaymentMade
	var stored []struct {
		amount  int64
		receipt uuid.UUID
	}
	for n := 0; n < 1024; n++ {
		var id, branch uuid.UUID
		var number *string
		var amount int64
		var receipt *uuid.UUID
		var status, vtype string
		var date time.Time
		err := tx.QueryRow(ctx, `
			SELECT id, entry_no, (total * 100)::bigint, refund_payment_id, status, COALESCE(voucher_type, ''), branch_id, entry_date FROM journal_entries
			 WHERE company_id = $1 AND idempotency_key = $2 AND reversal_of IS NULL AND deleted_at IS NULL`,
			in.Company, refundSourceID(in.IdempotencyKey, n)).Scan(&id, &number, &amount, &receipt, &status, &vtype, &branch, &date)
		if errors.Is(err, pgx.ErrNoRows) {
			var later bool
			if err := tx.QueryRow(ctx, `
				SELECT EXISTS (
					SELECT 1 FROM journal_entries
					 WHERE company_id = $1 AND idempotency_key = $2 AND reversal_of IS NULL AND deleted_at IS NULL
				)`, in.Company, refundSourceID(in.IdempotencyKey, n+1)).Scan(&later); err != nil {
				return PostedPaymentMade{}, false, err
			}
			if later || n == 1023 {
				return PostedPaymentMade{}, false, madeRefuse("idempotency_conflict", "This request identity already belongs to a different Payment Made.")
			}
			break
		}
		if err != nil {
			return PostedPaymentMade{}, false, err
		}
		if vtype != "RF" || status != "posted" || branch != in.Branch || date.Format("2006-01-02") != day.Format("2006-01-02") {
			code := "idempotency_conflict"
			msg := "This request identity already belongs to a different Payment Made."
			if status == "cancelled" {
				code, msg = "cancelled", "This request already posted a Payment Made that is now cancelled."
			} else if status != "posted" {
				code, msg = "not_posted", "This request belongs to a Payment Made that is not posted."
			}
			return PostedPaymentMade{}, false, madeRefuse(code, msg)
		}
		if n == 0 {
			out.ID = id
			if number != nil {
				out.Number = *number
			}
		}
		out.IDs = append(out.IDs, id)
		row := struct {
			amount  int64
			receipt uuid.UUID
		}{amount: amount}
		if receipt != nil {
			row.receipt = *receipt
			out.Allocated += amount
		} else {
			out.OnAccount += amount
		}
		stored = append(stored, row)
	}
	if len(out.IDs) == 0 {
		return PostedPaymentMade{}, false, nil
	}
	if len(out.IDs) == 1024 {
		var extra bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM journal_entries
				 WHERE company_id = $1 AND idempotency_key = $2 AND reversal_of IS NULL AND deleted_at IS NULL
			)`, in.Company, refundSourceID(in.IdempotencyKey, 1024)).Scan(&extra); err != nil {
			return PostedPaymentMade{}, false, err
		}
		if extra {
			return PostedPaymentMade{}, false, madeRefuse("idempotency_conflict", "This request identity already belongs to a different Payment Made.")
		}
	}
	if out.Allocated+out.OnAccount != in.Amount || !sameRefundSet(stored, in) {
		return PostedPaymentMade{}, false, madeRefuse("idempotency_conflict", "This request identity already belongs to a different Payment Made.")
	}
	out.Kind = MadeRefund
	out.Replay = true
	return out, true, nil
}

func sameRefundSet(stored []struct {
	amount  int64
	receipt uuid.UUID
}, in PaymentMade) bool {
	if len(in.Allocations) == 0 {
		return len(stored) == 1 && stored[0].receipt == uuid.Nil && stored[0].amount == in.Amount
	}
	var allocated int64
	if len(stored) < len(in.Allocations) {
		return false
	}
	for i, a := range in.Allocations {
		if stored[i].receipt != a.DocID || stored[i].amount != a.Amount {
			return false
		}
		allocated += a.Amount
	}
	rest := in.Amount - allocated
	if rest > 0 {
		return len(stored) == len(in.Allocations)+1 && stored[len(stored)-1].receipt == uuid.Nil && stored[len(stored)-1].amount == rest
	}
	return len(stored) == len(in.Allocations)
}

func sameMadeAllocations(ctx context.Context, tx pgx.Tx, payment uuid.UUID, want []MadeAllocation) error {
	rows, err := tx.Query(ctx, `SELECT doc_id, (amount * 100)::bigint FROM payment_allocations WHERE payment_id = $1`, payment)
	if err != nil {
		return err
	}
	defer rows.Close()
	got := map[uuid.UUID]int64{}
	for rows.Next() {
		var id uuid.UUID
		var amount int64
		if err := rows.Scan(&id, &amount); err != nil {
			return err
		}
		got[id] = amount
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(got) != len(want) {
		return madeRefuse("idempotency_conflict", "This request identity already belongs to a different Payment Made.")
	}
	for _, a := range want {
		if got[a.DocID] != a.Amount {
			return madeRefuse("idempotency_conflict", "This request identity already belongs to a different Payment Made.")
		}
	}
	return nil
}

func insertPostedPayment(ctx context.Context, tx pgx.Tx, in PaymentMade, day time.Time, kind, partyType, name string) (uuid.UUID, string, error) {
	series, vtype := "finance.payment", "PY"
	if kind == "receipt" {
		series, vtype = "finance.receipt", "RC"
	}
	number, err := nextMadeNumber(ctx, tx, in.Company, in.Branch, day, series, vtype)
	if err != nil {
		return uuid.Nil, "", err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, "", err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO payments (id, company_id, branch_id, kind, party_type, party_id, party_name, account_id, payment_no, payment_date,
		                      amount, mode, instrument_no, instrument_date, reference, narration, status, idempotency_key, created_by, posted_by, posted_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11::numeric, $12, NULLIF($13, ''), NULLIF($14, '')::date, NULLIF($15, ''), $16, 'posted', $17, $18, $18, now())`,
		id, in.Company, in.Branch, kind, partyType, in.Party, name, in.Account, number, day, tax.Money(in.Amount), in.Mode, in.InstrumentNo, in.InstrumentDate, in.Reference, in.Narration, in.IdempotencyKey, in.User)
	return id, number, err
}

func nextMadeNumber(ctx context.Context, tx pgx.Tx, company, branch uuid.UUID, day time.Time, series, vtype string) (string, error) {
	var code string
	var startMonth int
	if err := tx.QueryRow(ctx, `SELECT b.code, c.fiscal_year_start FROM branches b JOIN companies c ON c.id = b.company_id
		WHERE b.id = $1 AND b.company_id = $2`, branch, company).Scan(&code, &startMonth); err != nil {
		return "", err
	}
	fy := tax.FiscalYear(day, startMonth)
	if _, err := tx.Exec(ctx, `INSERT INTO number_series (company_id, branch_id, doc_type, fiscal_year) VALUES ($1, $2, $3, $4)
		ON CONFLICT DO NOTHING`, company, branch, series, fy); err != nil {
		return "", err
	}
	var n int
	if err := tx.QueryRow(ctx, `UPDATE number_series SET next_no = next_no + 1
		WHERE company_id = $1 AND branch_id = $2 AND doc_type = $3 AND fiscal_year = $4 RETURNING next_no - 1`,
		company, branch, series, fy).Scan(&n); err != nil {
		return "", err
	}
	prefix := map[string]string{"PY": "PV", "RC": "RV", "RF": "RF", "JV": "JV"}[vtype]
	issued, err := codes.IssueNumber(code, vtype, fy, n, day, fmt.Sprintf("%s/%s/%s/%04d", code, prefix, fy, n))
	if err != nil {
		return "", madeRefuse("number_refused", err.Error())
	}
	return issued, nil
}

func checkBillAllocations(ctx context.Context, tx pgx.Tx, in PaymentMade, docType string) ([]allocation, int64, error) {
	var allocated int64
	seen := map[uuid.UUID]bool{}
	out := make([]allocation, 0, len(in.Allocations))
	for _, a := range in.Allocations {
		if a.Amount == 0 {
			continue
		}
		if a.DocID == uuid.Nil || a.Amount < 0 || seen[a.DocID] {
			return nil, 0, madeRefuse("validation", "Choose each document once, with an amount.")
		}
		seen[a.DocID] = true
		out = append(out, allocation{docID: a.DocID, amount: a.Amount})
		allocated += a.Amount
	}
	if allocated > in.Amount {
		return nil, 0, madeRefuse("overpayment", "More is allocated than the amount.")
	}
	ids := make([]uuid.UUID, len(out))
	for i, a := range out {
		ids[i] = a.docID
	}
	docs, err := lockMadeDocs(ctx, tx, in.Company, docType, ids)
	if err != nil {
		return nil, 0, err
	}
	noun := "bill"
	if docType == "sales.invoice" {
		noun = "invoice"
	}
	for _, a := range out {
		d, ok := docs[a.docID]
		switch {
		case !ok:
			return nil, 0, madeRefuse("validation", "This "+noun+" was not found.")
		case d.status != "posted":
			return nil, 0, madeRefuse("validation", d.Number+" is no longer approved.")
		case d.partyID != in.Party:
			return nil, 0, madeRefuse("party_mismatch", d.Number+" is for another party.")
		case d.branchID != in.Branch:
			return nil, 0, madeRefuse("validation", d.Number+" belongs to another branch.")
		case a.amount > d.total-d.paid:
			return nil, 0, madeRefuse("overpayment", "Only "+tax.Rupees(d.total-d.paid)+" is still owed on "+d.Number+".")
		}
	}
	return out, allocated, nil
}

func lockMadeDocs(ctx context.Context, tx pgx.Tx, company uuid.UUID, docType string, ids []uuid.UUID) (map[uuid.UUID]openDoc, error) {
	out := map[uuid.UUID]openDoc{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := tx.Query(ctx, docsQuery(docType)+` AND company_id = $2 AND id = ANY($1) FOR UPDATE`, ids, company)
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

func writeMadeAllocations(ctx context.Context, tx pgx.Tx, company, payment uuid.UUID, docType string, allocs []allocation) error {
	for _, a := range allocs {
		if _, err := tx.Exec(ctx, `INSERT INTO payment_allocations (payment_id, company_id, doc_type, doc_id, amount)
			VALUES ($1, $2, $3, $4, $5::numeric)`, payment, company, docType, a.docID, tax.Money(a.amount)); err != nil {
			return err
		}
	}
	return nil
}

func settleMade(ctx context.Context, tx pgx.Tx, docType string, allocs []allocation, sign int64) error {
	table := map[string]string{"sales.invoice": "sales_invoices", "purchase.bill": "purchase_bills"}[docType]
	for _, a := range allocs {
		tag, err := tx.Exec(ctx, `UPDATE `+table+` SET amount_paid = amount_paid + $2::numeric WHERE id = $1`, a.docID, tax.Money(sign*a.amount))
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return fmt.Errorf("finance: settling %s %s touched %d rows", docType, a.docID, tag.RowsAffected())
		}
	}
	return nil
}

func loadMadeAllocations(ctx context.Context, tx pgx.Tx, id uuid.UUID) ([]allocation, error) {
	rows, err := tx.Query(ctx, `SELECT doc_id, (amount * 100)::bigint FROM payment_allocations WHERE payment_id = $1`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (allocation, error) {
		var a allocation
		err := r.Scan(&a.docID, &a.amount)
		return a, err
	})
}

func openPurchaseBills(ctx context.Context, tx pgx.Tx, company, branch, party uuid.UUID) ([]EligibleMadeDoc, error) {
	return openMadeDocs(ctx, tx, `
		SELECT id, COALESCE(bill_no, ''), to_char(bill_date, 'YYYY-MM-DD'), ((total - amount_paid - amount_credited - tds_amount) * 100)::bigint
		  FROM purchase_bills
		 WHERE company_id = $1 AND branch_id = $2 AND supplier_id = $3 AND status = 'posted' AND deleted_at IS NULL
		   AND total > amount_paid + amount_credited + tds_amount
		 ORDER BY due_date, bill_no`, company, branch, party)
}

func openSalesInvoices(ctx context.Context, tx pgx.Tx, company, branch, party uuid.UUID) ([]EligibleMadeDoc, error) {
	return openMadeDocs(ctx, tx, `
		SELECT id, COALESCE(invoice_no, ''), to_char(invoice_date, 'YYYY-MM-DD'), ((total - amount_paid - amount_credited) * 100)::bigint
		  FROM sales_invoices
		 WHERE company_id = $1 AND branch_id = $2 AND customer_id = $3 AND status = 'posted' AND deleted_at IS NULL
		   AND total > amount_paid + amount_credited
		 ORDER BY due_date, invoice_no`, company, branch, party)
}

func openCustomerAdvances(ctx context.Context, tx pgx.Tx, company, branch, party uuid.UUID) ([]EligibleMadeDoc, error) {
	rows, err := tx.Query(ctx, `
		SELECT p.id, COALESCE(p.payment_no, ''), to_char(p.payment_date, 'YYYY-MM-DD'),
		       ((p.amount
		         - COALESCE((SELECT sum(a.amount) FROM payment_allocations a WHERE a.payment_id = p.id), 0)
		         - COALESCE((SELECT sum(e.total) FROM journal_entries e WHERE e.refund_payment_id = p.id AND e.status = 'posted' AND e.deleted_at IS NULL), 0)
		        ) * 100)::bigint
		  FROM payments p
		 WHERE p.company_id = $1 AND p.branch_id = $2 AND p.party_id = $3 AND p.kind = 'receipt' AND p.status = 'posted' AND p.deleted_at IS NULL
		 ORDER BY p.payment_date, p.payment_no`, company, branch, party)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EligibleMadeDoc
	for rows.Next() {
		var d EligibleMadeDoc
		if err := rows.Scan(&d.ID, &d.Number, &d.Date, &d.Outstanding); err != nil {
			return nil, err
		}
		if d.Outstanding > 0 {
			out = append(out, d)
		}
	}
	return out, rows.Err()
}

func openMadeDocs(ctx context.Context, tx pgx.Tx, q string, company, branch, party uuid.UUID) ([]EligibleMadeDoc, error) {
	rows, err := tx.Query(ctx, q, company, branch, party)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EligibleMadeDoc
	for rows.Next() {
		var d EligibleMadeDoc
		if err := rows.Scan(&d.ID, &d.Number, &d.Date, &d.Outstanding); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func lockAdvance(ctx context.Context, tx pgx.Tx, company, id uuid.UUID) (left int64, party, branch uuid.UUID, status, kind string, err error) {
	var amount, allocated, refunded int64
	err = tx.QueryRow(ctx, `
		SELECT p.party_id, p.branch_id, p.status, p.kind, (p.amount * 100)::bigint,
		       (COALESCE((SELECT sum(a.amount) FROM payment_allocations a WHERE a.payment_id = p.id), 0) * 100)::bigint,
		       (COALESCE((SELECT sum(e.total) FROM journal_entries e WHERE e.refund_payment_id = p.id AND e.status = 'posted' AND e.deleted_at IS NULL), 0) * 100)::bigint
		  FROM payments p WHERE p.id = $1 AND p.company_id = $2 AND p.deleted_at IS NULL FOR UPDATE OF p`, id, company).
		Scan(&party, &branch, &status, &kind, &amount, &allocated, &refunded)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, uuid.Nil, uuid.Nil, "", "", madeRefuse("validation", "That receipt was not found.")
	}
	return amount - allocated - refunded, party, branch, status, kind, err
}

func partyName(ctx context.Context, tx pgx.Tx, table string, company, id uuid.UUID) (string, error) {
	var name string
	var active bool
	err := tx.QueryRow(ctx, `SELECT name, is_active FROM `+table+` WHERE id = $1 AND company_id = $2`, id, company).Scan(&name, &active)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", madeRefuse("validation", "Choose a party of this company.")
	}
	if err != nil {
		return "", err
	}
	if !active {
		return "", madeRefuse("party_inactive", name+" is marked inactive.")
	}
	return name, nil
}

func checkCashAccount(ctx context.Context, tx pgx.Tx, company, id uuid.UUID) error {
	var ok bool
	err := tx.QueryRow(ctx, `SELECT is_active AND group_code = 'cash_bank' FROM accounts WHERE id = $1 AND company_id = $2`, id, company).Scan(&ok)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !ok {
		return madeRefuse("validation", "Choose an active cash or bank account.")
	}
	return err
}

func madeSourceID(key uuid.UUID, n int) uuid.UUID {
	return uuid.NewSHA1(key, []byte{byte(n)})
}

// refundSourceID keeps the old one-byte identity for the first 256 refunds so an
// existing key still retries, and uses a wider identity after that.
func refundSourceID(key uuid.UUID, n int) uuid.UUID {
	if n < 256 {
		return madeSourceID(key, n)
	}
	return uuid.NewSHA1(key, []byte{byte(n), byte(n >> 8), byte(n >> 16), byte(n >> 24)})
}

type madePayload struct {
	Kind           string
	Branch         uuid.UUID
	Party          uuid.UUID
	Account        uuid.UUID
	Date           string
	Amount         int64
	Mode           string
	InstrumentNo   string
	InstrumentDate string
	Reference      string
	Allocations    []MadeAllocation
}

func madeRequestHash(in PaymentMade, day time.Time) string {
	return ledger.RequestHash(madePayload{
		Kind: in.Kind, Branch: in.Branch, Party: in.Party, Account: in.Account,
		Date: day.Format("2006-01-02"), Amount: in.Amount, Mode: in.Mode,
		InstrumentNo: in.InstrumentNo, InstrumentDate: in.InstrumentDate, Reference: in.Reference, Allocations: in.Allocations,
	})
}

func replayMadeOperation(ctx context.Context, tx pgx.Tx, in PaymentMade, day time.Time) (PostedPaymentMade, bool, error) {
	prior, ok, err := ledger.PriorOperation(ctx, tx, in.Company, in.IdempotencyKey, ledger.Operation{
		Name: "finance.payment_made." + in.Kind, Branch: in.Branch, Party: in.Party, Hash: madeRequestHash(in, day),
	})
	if err != nil || !ok {
		var a *ledger.AmendError
		if errors.As(err, &a) {
			return PostedPaymentMade{}, false, madeRefuse(a.Code, a.Msg)
		}
		return PostedPaymentMade{}, ok, err
	}
	var stored struct {
		ID        uuid.UUID   `json:"id"`
		IDs       []uuid.UUID `json:"ids"`
		Number    string      `json:"number"`
		Kind      string      `json:"kind"`
		Allocated int64       `json:"allocated"`
		OnAccount int64       `json:"onAccount"`
	}
	if err := json.Unmarshal(prior.Result, &stored); err != nil {
		return PostedPaymentMade{}, false, err
	}
	out := PostedPaymentMade{ID: stored.ID, IDs: stored.IDs, Number: stored.Number, Kind: stored.Kind, Allocated: stored.Allocated, OnAccount: stored.OnAccount}
	if stored.Kind != "" && stored.Kind != in.Kind {
		return PostedPaymentMade{}, false, madeRefuse("idempotency_conflict", "This request identity already belongs to a different Payment Made.")
	}
	if err := refuseCancelledMade(ctx, tx, in.Company, in.Kind, out); err != nil {
		return PostedPaymentMade{}, false, err
	}
	out.Replay = true
	out.Kind = in.Kind
	return out, true, nil
}

func recordMade(ctx context.Context, tx pgx.Tx, in PaymentMade, day time.Time, out PostedPaymentMade) error {
	raw, err := json.Marshal(map[string]any{
		"id": out.ID, "ids": out.IDs, "number": out.Number, "kind": out.Kind,
		"allocated": out.Allocated, "onAccount": out.OnAccount,
	})
	if err != nil {
		return err
	}
	return ledger.RecordOperation(ctx, tx, in.Company, in.IdempotencyKey, ledger.Operation{
		Name: "finance.payment_made." + in.Kind, Target: out.ID, Branch: in.Branch, Party: in.Party,
		Hash: madeRequestHash(in, day), Result: raw,
	})
}

func refuseCancelledMade(ctx context.Context, tx pgx.Tx, company uuid.UUID, kind string, stored PostedPaymentMade) error {
	ids := stored.IDs
	if len(ids) == 0 && stored.ID != uuid.Nil {
		ids = []uuid.UUID{stored.ID}
	}
	for _, id := range ids {
		var status string
		var err error
		if kind == MadeSupplier || kind == MadeReceipt {
			err = tx.QueryRow(ctx, `SELECT status FROM payments WHERE id = $1 AND company_id = $2`, id, company).Scan(&status)
		} else {
			err = tx.QueryRow(ctx, `SELECT status FROM journal_entries WHERE id = $1 AND company_id = $2`, id, company).Scan(&status)
		}
		if err != nil {
			return err
		}
		if status == "cancelled" {
			return madeRefuse("cancelled", "This request already posted a Payment Made that is now cancelled.")
		}
		if status != "posted" {
			return madeRefuse("not_posted", "This request belongs to a Payment Made that is not posted.")
		}
	}
	return nil
}

// PaymentMadeStatus returns the stored status of one Payment Made document.
func PaymentMadeStatus(ctx context.Context, tx pgx.Tx, company, id uuid.UUID, kind string) (string, error) {
	var status string
	var err error
	if kind == MadeSupplier || kind == MadeReceipt {
		err = tx.QueryRow(ctx, `SELECT status FROM payments WHERE id = $1 AND company_id = $2 AND deleted_at IS NULL`, id, company).Scan(&status)
	} else {
		err = tx.QueryRow(ctx, `SELECT status FROM journal_entries WHERE id = $1 AND company_id = $2 AND deleted_at IS NULL`, id, company).Scan(&status)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return "", madeRefuse("not_found", "That Payment Made is not in this company.")
	}
	return status, err
}
