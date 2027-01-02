package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/tax"
)

// Amendment is one recorded in-place correction.
type Amendment struct {
	ID     uuid.UUID
	Before json.RawMessage
	After  json.RawMessage
	Replay bool
}

// AmendMeta is the shared identity of one correction request.
type AmendMeta struct {
	Company         uuid.UUID
	User            uuid.UUID
	RequestKey      uuid.UUID
	Reason          string
	Shift           string
	Round           string
	ExpectedVersion int
}

// AmendError is a refusal the caller can show. The transaction is left for the caller to roll back.
type AmendError struct {
	Code string
	Msg  string
}

func (e *AmendError) Error() string { return e.Msg }

func amendRefuse(code, msg string) error { return &AmendError{Code: code, Msg: msg} }

// PriorAmendment returns the amendment already stored for this request key.
// The stored document and payload must match. A different document under the same
// key is a conflict and returns no snapshot of the earlier correction.
func PriorAmendment(ctx context.Context, tx pgx.Tx, meta AmendMeta, docType string, docID uuid.UUID, payload any) (Amendment, bool, error) {
	if meta.Company == uuid.Nil || meta.RequestKey == uuid.Nil {
		return Amendment{}, false, amendRefuse("validation", "The correction needs a company, a user and a request identity.")
	}
	if err := LockRequest(ctx, tx, meta.Company, meta.RequestKey); err != nil {
		return Amendment{}, false, err
	}
	var a Amendment
	var storedType string
	var storedDoc uuid.UUID
	var hash *string
	var version int
	err := tx.QueryRow(ctx, `
		SELECT id, doc_type, doc_id, payload_hash, expected_version, before_doc, after_doc
		  FROM voucher_amendments WHERE company_id = $1 AND request_key = $2`, meta.Company, meta.RequestKey).
		Scan(&a.ID, &storedType, &storedDoc, &hash, &version, &a.Before, &a.After)
	if errors.Is(err, pgx.ErrNoRows) {
		return Amendment{}, false, nil
	}
	if err != nil {
		return Amendment{}, false, err
	}
	want := RequestHash(amendPayload{DocType: docType, DocID: docID, Version: meta.ExpectedVersion, Reason: meta.Reason, Shift: meta.Shift, Round: meta.Round, Body: payload})
	if storedType != docType || storedDoc != docID || version != meta.ExpectedVersion || (hash != nil && *hash != "" && *hash != want) {
		return Amendment{}, false, amendRefuse("idempotency_conflict", "This request identity already belongs to a different correction.")
	}
	a.Replay = true
	return a, true, nil
}

type amendPayload struct {
	DocType string
	DocID   uuid.UUID
	Version int
	Reason  string
	Shift   string
	Round   string
	Body    any
}

// RecordAmendment stores the before and after figures of one correction.
func RecordAmendment(ctx context.Context, tx pgx.Tx, meta AmendMeta, docType string, docID uuid.UUID, before, after, payload any) (Amendment, error) {
	if err := checkMeta(meta); err != nil {
		return Amendment{}, err
	}
	b, err := json.Marshal(before)
	if err != nil {
		return Amendment{}, err
	}
	a, err := json.Marshal(after)
	if err != nil {
		return Amendment{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Amendment{}, err
	}
	hash := RequestHash(amendPayload{DocType: docType, DocID: docID, Version: meta.ExpectedVersion, Reason: meta.Reason, Shift: meta.Shift, Round: meta.Round, Body: payload})
	_, err = tx.Exec(ctx, `
		INSERT INTO voucher_amendments (id, company_id, doc_type, doc_id, request_key, expected_version, reason, shift_ref, round_ref, before_doc, after_doc, amended_by, payload_hash)
		VALUES ($1, $2, $3, $4, $5, $6, $7, NULLIF($8, ''), NULLIF($9, ''), $10, $11, $12, $13)`,
		id, meta.Company, docType, docID, meta.RequestKey, meta.ExpectedVersion, strings.TrimSpace(meta.Reason), strings.TrimSpace(meta.Shift), strings.TrimSpace(meta.Round), b, a, meta.User, hash)
	if err != nil {
		return Amendment{}, err
	}
	return Amendment{ID: id, Before: b, After: a}, nil
}

func checkMeta(meta AmendMeta) error {
	if meta.Company == uuid.Nil || meta.User == uuid.Nil || meta.RequestKey == uuid.Nil {
		return amendRefuse("validation", "The correction needs a company, a user and a request identity.")
	}
	n := len([]rune(strings.TrimSpace(meta.Reason)))
	if n < 3 || n > 200 {
		return amendRefuse("validation", "Give a reason of 3 to 200 characters.")
	}
	return nil
}

// AmendJournal replaces the lines of a posted journal in place. The entry id, number and date stay.
func AmendJournal(ctx context.Context, tx pgx.Tx, source string, sourceID uuid.UUID, lines []JournalLine, meta AmendMeta) (Amendment, error) {
	if err := checkMeta(meta); err != nil {
		return Amendment{}, err
	}
	var entryID uuid.UUID
	var status string
	var version int
	var date time.Time
	var number string
	err := tx.QueryRow(ctx, `
		SELECT id, status, version, entry_date, COALESCE(entry_no, '')
		  FROM journal_entries
		 WHERE company_id = $1 AND source = $2 AND source_id = $3 AND reversal_of IS NULL
		 FOR UPDATE`, meta.Company, source, sourceID).Scan(&entryID, &status, &version, &date, &number)
	if errors.Is(err, pgx.ErrNoRows) {
		return Amendment{}, amendRefuse("not_posted", "There is no posted journal for this document.")
	}
	if err != nil {
		return Amendment{}, err
	}
	if prior, ok, err := PriorAmendment(ctx, tx, meta, "journal", entryID, lines); err != nil || ok {
		return prior, err
	}
	if status == "cancelled" {
		return Amendment{}, amendRefuse("cancelled", "A cancelled journal cannot be corrected.")
	}
	if status != "posted" {
		return Amendment{}, amendRefuse("not_posted", "Only a posted journal can be corrected.")
	}
	if version != meta.ExpectedVersion {
		return Amendment{}, amendRefuse("stale", "This journal changed since it was read.")
	}
	if err := CheckOpen(ctx, tx, meta.Company, date); err != nil {
		return Amendment{}, err
	}
	before, err := journalSnapshot(ctx, tx, entryID)
	if err != nil {
		return Amendment{}, err
	}
	built := make([]line, 0, len(lines))
	for _, l := range lines {
		if err := checkJournalParty(ctx, tx, meta.Company, l.PartyType, l.PartyID); err != nil {
			return Amendment{}, err
		}
		if l.Account != uuid.Nil {
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM accounts WHERE id = $1 AND company_id = $2)`, l.Account, meta.Company).Scan(&ok); err != nil {
				return Amendment{}, err
			}
			if !ok {
				return Amendment{}, amendRefuse("validation", "That account is not in this company.")
			}
		}
		if l.Branch != uuid.Nil {
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM branches WHERE id = $1 AND company_id = $2)`, l.Branch, meta.Company).Scan(&ok); err != nil {
				return Amendment{}, err
			}
			if !ok {
				return Amendment{}, amendRefuse("validation", "That branch is not in this company.")
			}
		}
		built = append(built, line{key: l.Key, account: l.Account, branch: l.Branch, debit: l.Debit, credit: l.Credit, narration: l.Narration, partyType: l.PartyType, partyID: l.PartyID})
	}
	if err := replaceLines(ctx, tx, entryID, meta.Company, built); err != nil {
		return Amendment{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE journal_entries SET version = version + 1, updated_by = $2, updated_at = now() WHERE id = $1`, entryID, meta.User); err != nil {
		return Amendment{}, err
	}
	after, err := journalSnapshot(ctx, tx, entryID)
	if err != nil {
		return Amendment{}, err
	}
	return RecordAmendment(ctx, tx, meta, "journal", entryID, before, after, lines)
}

// ReplaceSalesInvoiceJournal rewrites the posted sales-invoice journal from the invoice as it stands.
func ReplaceSalesInvoiceJournal(ctx context.Context, tx pgx.Tx, invoiceID, userID uuid.UUID) error {
	e, err := salesInvoiceEntry(ctx, tx, invoiceID)
	if err != nil {
		return err
	}
	return replacePosted(ctx, tx, e, userID)
}

// ReplacePaymentJournal rewrites the posted receipt or payment journal from the payment as it stands.
func ReplacePaymentJournal(ctx context.Context, tx pgx.Tx, paymentID, userID uuid.UUID) error {
	e, err := paymentEntry(ctx, tx, paymentID)
	if err != nil {
		return err
	}
	return replacePosted(ctx, tx, e, userID)
}

func salesInvoiceEntry(ctx context.Context, tx pgx.Tx, invoiceID uuid.UUID) (entry, error) {
	var e entry
	var customerID uuid.UUID
	var customer string
	var reverse bool
	var cgst, sgst, igst, roundOff, total, goods, services, cost, delivered int64
	err := tx.QueryRow(ctx, `
		SELECT d.company_id, d.branch_id, d.invoice_no, d.invoice_date, d.customer_id, COALESCE(d.customer->>'name', ''),
		       d.reverse_charge, (d.cgst * 100)::bigint, (d.sgst * 100)::bigint, (d.igst * 100)::bigint, (d.round_off * 100)::bigint, (d.total * 100)::bigint,
		       (COALESCE(sum(l.taxable) FILTER (WHERE i.kind IS DISTINCT FROM 'service'), 0) * 100)::bigint,
		       (COALESCE(sum(l.taxable) FILTER (WHERE i.kind = 'service'), 0) * 100)::bigint,
		       (SELECT (COALESCE(-sum(m.value), 0) * 100)::bigint FROM stock_moves m
		         WHERE m.doc_type = 'sales.invoice' AND m.doc_id = d.id AND NOT m.reversal),
		       (SELECT (COALESCE(sum(l2.challan_cost), 0) * 100)::bigint
		          FROM sales_invoice_lines l2 WHERE l2.invoice_id = d.id)
		  FROM sales_invoices d
		  JOIN sales_invoice_lines l ON l.invoice_id = d.id
		  LEFT JOIN items i ON i.id = l.item_id
		 WHERE d.id = $1
		 GROUP BY d.id`, invoiceID).
		Scan(&e.company, &e.branch, &e.number, &e.date, &customerID, &customer, &reverse, &cgst, &sgst, &igst, &roundOff, &total, &goods, &services, &cost, &delivered)
	if err != nil {
		return entry{}, err
	}
	b := e.branch
	e.source, e.sourceID = SourceSales, invoiceID
	e.narration = fmt.Sprintf("Sales invoice %s to %s", e.number, customer)
	if reverse {
		e.narration += ", reverse charge"
		cgst, sgst, igst = 0, 0, 0
	}
	e.lines = []line{
		dr(KeyReceivables, b, total).party("customer", customerID, customer),
		cr(KeySalesGoods, b, goods),
		cr(KeySalesServices, b, services),
		cr(outCGST(e.date), b, cgst),
		cr(KeyOutputSGST, b, sgst),
		cr(outIGST(e.date), b, igst),
		cr(KeyRoundOff, b, roundOff),
		dr(KeyCOGS, b, cost+delivered),
		cr(KeyInventory, b, cost),
		cr(KeyGoodsDelivered, b, delivered),
	}
	return e, nil
}

func paymentEntry(ctx context.Context, tx pgx.Tx, paymentID uuid.UUID) (entry, error) {
	var e entry
	var kind, partyName, note string
	var partyID, account uuid.UUID
	var amount, tds int64
	err := tx.QueryRow(ctx, `
		SELECT company_id, branch_id, payment_no, payment_date, kind, party_id, party_name, account_id,
		       (amount * 100)::bigint, narration, (tds_amount * 100)::bigint
		  FROM payments WHERE id = $1`, paymentID).
		Scan(&e.company, &e.branch, &e.number, &e.date, &kind, &partyID, &partyName, &account, &amount, &note, &tds)
	if err != nil {
		return entry{}, err
	}
	b := e.branch
	e.source, e.sourceID = SourcePayment, paymentID
	bank := line{account: account, branch: b}
	if kind == "receipt" {
		e.narration = fmt.Sprintf("Receipt %s from %s", e.number, partyName)
		bank.debit = amount - tds
		e.lines = []line{bank, cr(KeyReceivables, b, amount).party("customer", partyID, partyName)}
		if tds > 0 {
			e.lines = append(e.lines, dr(KeyTDSReceivable, b, tds).party("customer", partyID, partyName))
			e.narration += fmt.Sprintf(", tax %s withheld by the customer", tax.Rupees(tds))
		}
	} else {
		e.narration = fmt.Sprintf("Payment %s to %s", e.number, partyName)
		bank.credit = amount - tds
		e.lines = []line{dr(KeyPayables, b, amount).party("supplier", partyID, partyName), bank}
		if tds > 0 {
			e.lines = append(e.lines, cr(KeyTDSPayable, b, tds).party("supplier", partyID, partyName))
			e.narration += fmt.Sprintf(", TDS %s kept back", tax.Rupees(tds))
		}
	}
	if note != "" {
		e.narration += ": " + note
	}
	return e, nil
}

func replacePosted(ctx context.Context, tx pgx.Tx, e entry, userID uuid.UUID) error {
	var id uuid.UUID
	var status string
	err := tx.QueryRow(ctx, `
		SELECT id, status FROM journal_entries
		 WHERE source = $1 AND source_id = $2 AND reversal_of IS NULL FOR UPDATE`, e.source, e.sourceID).Scan(&id, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return post(ctx, tx, e, userID)
	}
	if err != nil {
		return err
	}
	if status != "posted" {
		return amendRefuse("not_posted", "Only a posted journal can be corrected.")
	}
	if err := CheckOpen(ctx, tx, e.company, e.date); err != nil {
		return err
	}
	if err := replaceLines(ctx, tx, id, e.company, e.lines); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE journal_entries SET narration = $2, version = version + 1, updated_by = $3, updated_at = now() WHERE id = $1`, id, e.narration, userID)
	return err
}

func replaceLines(ctx context.Context, tx pgx.Tx, entryID, company uuid.UUID, raw []line) error {
	var cleared bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM bank_clearances WHERE entry_id = $1)`, entryID).Scan(&cleared); err != nil {
		return err
	}
	if cleared {
		return amendRefuse("bank_cleared", "This entry is cleared on the bank statement. Unclear it before correcting the voucher.")
	}
	lines, debits, credits, err := normalize(raw)
	if err != nil {
		return err
	}
	if debits != credits {
		return fmt.Errorf("%w: correction debits %d credits %d", ErrUnbalanced, debits, credits)
	}
	accounts, err := accountIDs(ctx, tx, company)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM journal_lines WHERE entry_id = $1`, entryID); err != nil {
		return err
	}
	for i, l := range lines {
		acc, ok := l.account, l.account != uuid.Nil
		if !ok {
			acc, ok = accounts[l.key]
		}
		if !ok {
			return fmt.Errorf("ledger: the chart of accounts has no %q account", l.key)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO journal_lines (entry_id, line_no, company_id, branch_id, account_id, party_type, party_id, debit, credit, narration)
			VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''), $7, $8::numeric, $9::numeric, NULLIF($10, ''))`,
			entryID, i+1, company, nilUUID(l.branch), acc, l.partyType, l.partyID, tax.Money(l.debit), tax.Money(l.credit), l.narration); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE journal_entries SET total = $2::numeric WHERE id = $1`, entryID, tax.Money(debits))
	return err
}

func normalize(raw []line) ([]line, int64, int64, error) {
	var lines []line
	var debits, credits int64
	for _, l := range raw {
		net := l.debit - l.credit
		switch {
		case net == 0:
			continue
		case net > 0:
			l.debit, l.credit = net, 0
		default:
			l.debit, l.credit = 0, -net
		}
		debits += l.debit
		credits += l.credit
		lines = append(lines, l)
	}
	if len(lines) == 0 {
		return nil, 0, 0, amendRefuse("validation", "The corrected journal has no lines.")
	}
	return lines, debits, credits, nil
}

func journalSnapshot(ctx context.Context, tx pgx.Tx, entryID uuid.UUID) (map[string]any, error) {
	var number, date, total, status string
	if err := tx.QueryRow(ctx, `SELECT COALESCE(entry_no, ''), entry_date::text, total::text, status FROM journal_entries WHERE id = $1`, entryID).
		Scan(&number, &date, &total, &status); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT line_no, account_id, debit::text, credit::text FROM journal_lines WHERE entry_id = $1 ORDER BY line_no`, entryID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var lines []map[string]any
	for rows.Next() {
		var n int
		var acc uuid.UUID
		var debit, credit string
		if err := rows.Scan(&n, &acc, &debit, &credit); err != nil {
			return nil, err
		}
		lines = append(lines, map[string]any{"line": n, "account": acc, "debit": debit, "credit": credit})
	}
	return map[string]any{"number": number, "date": date, "total": total, "status": status, "lines": lines}, rows.Err()
}
