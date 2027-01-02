package finance_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/db"
	"spjerp/internal/finance"
	"spjerp/internal/ledger"
	"spjerp/internal/tax"
	"spjerp/internal/testdb"
)

func TestPaymentMadeLegacyReplayMatchesRequest(t *testing.T) {
	url := testdb.URL(t, "TEST_DATABASE_URL")
	if err := db.Migrate(url); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	f := seedMadeCompany(t, pool)
	key := uuid.New()
	in := finance.PaymentMade{
		Company: f.company, Branch: f.branch, Kind: finance.MadeSupplier, Party: f.supplier, Account: f.cash,
		User: f.user, Date: tax.Today(), Amount: 10000, Mode: "cash", IdempotencyKey: key,
	}
	var posted finance.PostedPaymentMade
	if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		posted, err = finance.PostPaymentMade(ctx, tx, in)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM operation_keys WHERE company_id = $1 AND request_key = $2`, f.company, key); err != nil {
		t.Fatal(err)
	}

	replay := func(change func(*finance.PaymentMade)) (finance.PostedPaymentMade, error) {
		req := in
		change(&req)
		var out finance.PostedPaymentMade
		err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			var err error
			out, err = finance.PostPaymentMade(ctx, tx, req)
			return err
		})
		return out, err
	}
	same, err := replay(func(*finance.PaymentMade) {})
	if err != nil || !same.Replay || same.ID != posted.ID {
		t.Fatalf("same request: %+v %v", same, err)
	}
	for _, c := range []struct {
		name   string
		change func(*finance.PaymentMade)
	}{
		{"branch", func(p *finance.PaymentMade) { p.Branch = f.other }},
		{"party", func(p *finance.PaymentMade) { p.Party = f.otherSupplier }},
		{"account", func(p *finance.PaymentMade) { p.Account = f.bank }},
		{"date", func(p *finance.PaymentMade) { p.Date = tax.Today().AddDate(0, 0, -1) }},
		{"amount", func(p *finance.PaymentMade) { p.Amount = 12000 }},
		{"kind", func(p *finance.PaymentMade) { p.Kind = finance.MadeReceipt; p.Party = f.customer }},
	} {
		out, err := replay(c.change)
		var made *finance.PaymentMadeError
		if !errors.As(err, &made) || made.Code != "idempotency_conflict" || out.ID != uuid.Nil {
			t.Fatalf("%s replay: %+v %v", c.name, out, err)
		}
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM payments WHERE company_id = $1`, f.company).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("payments %d", n)
	}

	for _, reason := range []string{"", "  ", "ab", "  ab  ", strings.Repeat("क", 2), strings.Repeat("a", 201)} {
		err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			return finance.CancelPaymentMade(ctx, tx, f.company, posted.ID, f.user, finance.MadeSupplier, reason, tax.Today())
		})
		var made *finance.PaymentMadeError
		if !errors.As(err, &made) || made.Code != "validation" {
			t.Fatalf("reason %q: %v", reason, err)
		}
	}
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return finance.CancelPaymentMade(ctx, tx, f.company, posted.ID, f.user, finance.MadeSupplier, "Synthetic cancel", tax.Today().AddDate(0, 0, 1))
	})
	var made *finance.PaymentMadeError
	if !errors.As(err, &made) || made.Code != "validation" {
		t.Fatalf("tomorrow: %v", err)
	}
	var status string
	if err := pool.QueryRow(ctx, `SELECT status FROM payments WHERE id = $1`, posted.ID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "posted" {
		t.Fatalf("invalid cancel changed status to %s", status)
	}
	for _, reason := range []string{"yes", strings.Repeat("क", 3), strings.Repeat("a", 200)} {
		if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			return finance.CancelPaymentMade(ctx, tx, f.company, posted.ID, f.user, finance.MadeSupplier, "  "+reason+"  ", tax.Today())
		}); err != nil {
			t.Fatalf("reason length %d: %v", len([]rune(reason)), err)
		}
		break
	}
	if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return finance.CancelPaymentMade(ctx, tx, f.company, posted.ID, f.user, finance.MadeSupplier, "Repeated cancel", tax.Today())
	}); err != nil {
		t.Fatalf("repeated cancel: %v", err)
	}
}

func TestPaymentMadeReplayAllocationsRefundsAndOwnership(t *testing.T) {
	url := testdb.URL(t, "TEST_DATABASE_URL")
	if err := db.Migrate(url); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	f := seedMadeCompany(t, pool)
	var typ uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT business_type_id FROM company_business_types WHERE company_id = $1 AND is_primary`, f.company).Scan(&typ); err != nil {
		t.Fatal(err)
	}
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	bill := uuid.New()
	must(`INSERT INTO purchase_bills (id, company_id, branch_id, business_type_id, bill_no, bill_date, supplier_id, supplier, supplier_invoice_no, supplier_invoice_date, supplier_invoice_fy, due_date, place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by, posted_by, posted_at)
		VALUES ($1,$2,$3,$4,'RB1',CURRENT_DATE,$5,'{}','S-RB1',CURRENT_DATE,'2627',CURRENT_DATE,'27','intra',100,0,0,0,0,100,'posted',$6,$6,now())`,
		bill, f.company, f.branch, typ, f.supplier, f.user)

	key := uuid.New()
	in := finance.PaymentMade{
		Company: f.company, Branch: f.branch, Kind: finance.MadeSupplier, Party: f.supplier, Account: f.cash,
		User: f.user, Date: tax.Today(), Amount: 10000, Mode: "cash", IdempotencyKey: key,
		Allocations: []finance.MadeAllocation{{DocID: bill, Amount: 4000}}, Reference: "REF-A", Narration: "first note",
	}
	var posted finance.PostedPaymentMade
	if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		posted, err = finance.PostPaymentMade(ctx, tx, in)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	changed := in
	changed.Amount = 12000
	var modern finance.PostedPaymentMade
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		modern, err = finance.PostPaymentMade(ctx, tx, changed)
		return err
	})
	var made *finance.PaymentMadeError
	if !errors.As(err, &made) || made.Code != "idempotency_conflict" || modern.ID != uuid.Nil {
		t.Fatalf("modern changed amount: %+v %v", modern, err)
	}
	note := in
	note.Narration = "another note"
	var noted finance.PostedPaymentMade
	if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		noted, err = finance.PostPaymentMade(ctx, tx, note)
		return err
	}); err != nil || !noted.Replay || noted.ID != posted.ID {
		t.Fatalf("narration is not part of the modern identity: %+v %v", noted, err)
	}
	ref := in
	ref.Reference = "REF-B"
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		_, err := finance.PostPaymentMade(ctx, tx, ref)
		return err
	})
	if !errors.As(err, &made) || made.Code != "idempotency_conflict" {
		t.Fatalf("modern reference: %v", err)
	}

	if _, err := pool.Exec(ctx, `DELETE FROM operation_keys WHERE company_id = $1 AND request_key = $2`, f.company, key); err != nil {
		t.Fatal(err)
	}
	replay := func(change func(*finance.PaymentMade)) (finance.PostedPaymentMade, error) {
		req := in
		req.Allocations = append([]finance.MadeAllocation(nil), in.Allocations...)
		change(&req)
		var out finance.PostedPaymentMade
		err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			var err error
			out, err = finance.PostPaymentMade(ctx, tx, req)
			return err
		})
		return out, err
	}
	same, err := replay(func(*finance.PaymentMade) {})
	if err != nil || !same.Replay || same.ID != posted.ID {
		t.Fatalf("legacy same allocation: %+v %v", same, err)
	}
	for _, c := range []struct {
		name   string
		change func(*finance.PaymentMade)
	}{
		{"allocation amount", func(p *finance.PaymentMade) { p.Allocations[0].Amount = 3000 }},
		{"allocation document", func(p *finance.PaymentMade) { p.Allocations[0].DocID = uuid.New() }},
	} {
		out, err := replay(c.change)
		if !errors.As(err, &made) || made.Code != "idempotency_conflict" || out.ID != uuid.Nil {
			t.Fatalf("%s: %+v %v", c.name, out, err)
		}
	}
	legacyNote, err := replay(func(p *finance.PaymentMade) { p.Narration = "legacy note"; p.Reference = "REF-Z" })
	if err != nil || !legacyNote.Replay || legacyNote.ID != posted.ID {
		t.Fatalf("legacy reference and narration stay outside the stored identity: %+v %v", legacyNote, err)
	}

	receipts := []uuid.UUID{uuid.New(), uuid.New(), uuid.New()}
	for i, id := range receipts {
		must(`INSERT INTO payments (id, company_id, branch_id, kind, party_type, party_id, party_name, account_id, payment_no, payment_date, amount, mode, status, created_by, posted_by, posted_at)
			VALUES ($1,$2,$3,'receipt','customer',$4,'Replay customer',$5,$6,CURRENT_DATE,10,'cash','posted',$7,$7,now())`,
			id, f.company, f.branch, f.customer, f.cash, "RC-"+string(rune('A'+i)), f.user)
	}
	refundKey := uuid.New()
	refund := finance.PaymentMade{
		Company: f.company, Branch: f.branch, Kind: finance.MadeRefund, Party: f.customer, Account: f.cash,
		User: f.user, Date: tax.Today(), Amount: 2500, Mode: "cash", IdempotencyKey: refundKey,
		Allocations: []finance.MadeAllocation{{DocID: receipts[0], Amount: 1000}, {DocID: receipts[1], Amount: 1000}},
	}
	var refunded finance.PostedPaymentMade
	if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		refunded, err = finance.PostPaymentMade(ctx, tx, refund)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(refunded.IDs) != 3 {
		t.Fatalf("refund journals %d", len(refunded.IDs))
	}
	if _, err := pool.Exec(ctx, `DELETE FROM operation_keys WHERE company_id = $1 AND request_key = $2`, f.company, refundKey); err != nil {
		t.Fatal(err)
	}
	var again finance.PostedPaymentMade
	if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		again, err = finance.PostPaymentMade(ctx, tx, refund)
		return err
	}); err != nil || !again.Replay || len(again.IDs) != 3 {
		t.Fatalf("legacy refund replay: %+v %v", again, err)
	}
	wrongLink := refund
	wrongLink.Allocations = []finance.MadeAllocation{{DocID: receipts[2], Amount: 1000}, {DocID: receipts[1], Amount: 1000}}
	var bad finance.PostedPaymentMade
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		bad, err = finance.PostPaymentMade(ctx, tx, wrongLink)
		return err
	})
	if !errors.As(err, &made) || made.Code != "idempotency_conflict" || bad.ID != uuid.Nil {
		t.Fatalf("receipt link: %+v %v", bad, err)
	}

	middle := refunded.IDs[1]
	must(`UPDATE journal_entries SET deleted_at = now() WHERE id = $1`, middle)
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		_, err := finance.PostPaymentMade(ctx, tx, refund)
		return err
	})
	if err == nil {
		t.Fatal("deleted middle refund replayed")
	}
	must(`UPDATE journal_entries SET deleted_at = NULL WHERE id = $1`, middle)
	must(`UPDATE journal_entries SET status = 'cancelled' WHERE id = $1`, middle)
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		_, err := finance.PostPaymentMade(ctx, tx, refund)
		return err
	})
	if !errors.As(err, &made) || (made.Code != "cancelled" && made.Code != "idempotency_conflict") {
		t.Fatalf("cancelled middle: %v", err)
	}
	must(`UPDATE journal_entries SET status = 'draft' WHERE id = $1`, middle)
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		_, err := finance.PostPaymentMade(ctx, tx, refund)
		return err
	})
	if !errors.As(err, &made) || made.Code != "not_posted" {
		t.Fatalf("draft middle: %v", err)
	}
	must(`UPDATE journal_entries SET status = 'posted' WHERE id = $1`, middle)
	var middleKey uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT idempotency_key FROM journal_entries WHERE id = $1`, middle).Scan(&middleKey); err != nil {
		t.Fatal(err)
	}
	must(`UPDATE journal_entries SET idempotency_key = $2 WHERE id = $1`, middle, uuid.New())
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		_, err := finance.PostPaymentMade(ctx, tx, refund)
		return err
	})
	if err == nil {
		t.Fatal("missing middle refund replayed")
	}
	must(`UPDATE journal_entries SET idempotency_key = $2 WHERE id = $1`, middle, middleKey)

	for _, n := range []int{64, 65, 257} {
		ids := make([]uuid.UUID, n)
		allocs := make([]finance.MadeAllocation, n)
		for i := 0; i < n; i++ {
			ids[i] = uuid.New()
			must(`INSERT INTO payments (id, company_id, branch_id, kind, party_type, party_id, party_name, account_id, payment_no, payment_date, amount, mode, status, created_by, posted_by, posted_at)
				VALUES ($1,$2,$3,'receipt','customer',$4,'Replay customer',$5,$6,CURRENT_DATE,1,'cash','posted',$7,$7,now())`,
				ids[i], f.company, f.branch, f.customer, f.cash, "R"+string(rune('0'+n%10))+"-"+uuid.NewString()[:8], f.user)
			allocs[i] = finance.MadeAllocation{DocID: ids[i], Amount: 100}
		}
		k := uuid.New()
		req := finance.PaymentMade{Company: f.company, Branch: f.branch, Kind: finance.MadeRefund, Party: f.customer, Account: f.cash, User: f.user, Date: tax.Today(), Amount: int64(n*100 + 50), Mode: "cash", IdempotencyKey: k, Allocations: allocs}
		if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			_, err := finance.PostPaymentMade(ctx, tx, req)
			return err
		}); err != nil {
			t.Fatalf("%d refunds: %v", n, err)
		}
		if _, err := pool.Exec(ctx, `DELETE FROM operation_keys WHERE company_id = $1 AND request_key = $2`, f.company, k); err != nil {
			t.Fatal(err)
		}
		var retry finance.PostedPaymentMade
		if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			var err error
			retry, err = finance.PostPaymentMade(ctx, tx, req)
			return err
		}); err != nil || !retry.Replay || len(retry.IDs) != n+1 || retry.OnAccount != 50 {
			t.Fatalf("%d legacy refund retry %+v %v", n, retry, err)
		}
	}

	ordinary := uuid.New()
	must(`INSERT INTO payments (id, company_id, branch_id, kind, party_type, party_id, party_name, account_id, payment_no, payment_date, amount, mode, status, version, created_by, posted_by, posted_at)
		VALUES ($1,$2,$3,'payment','supplier',$4,'Replay supplier',$5,'PY-ORD',CURRENT_DATE,10,'cash','posted',2,$6,$6,now())`,
		ordinary, f.company, f.other, f.supplier, f.cash, f.user)
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return finance.CancelPaymentMade(ctx, tx, f.company, ordinary, f.user, finance.MadeSupplier, "Not this workflow", tax.Today())
	})
	if !errors.As(err, &made) || made.Code != "validation" {
		t.Fatalf("ordinary payment cancel: %v", err)
	}
	var ordinaryStatus string
	if err := pool.QueryRow(ctx, `SELECT status FROM payments WHERE id = $1`, ordinary).Scan(&ordinaryStatus); err != nil || ordinaryStatus != "posted" {
		t.Fatalf("ordinary payment %s %v", ordinaryStatus, err)
	}
	jv := uuid.New()
	must(`INSERT INTO journal_entries (id, company_id, branch_id, source, entry_no, entry_date, narration, total, status, version, created_by, voucher_type)
		VALUES ($1,$2,$3,'manual','JV-ORD',CURRENT_DATE,'ordinary',10,'draft',2,$4,'JV')`,
		jv, f.company, f.branch, f.user)
	must(`INSERT INTO journal_lines (entry_id, line_no, company_id, branch_id, account_id, debit, credit, narration)
		VALUES ($1,1,$2,$3,$4,10,0,'ordinary'), ($1,2,$2,$3,$4,0,10,'ordinary')`,
		jv, f.company, f.branch, f.cash)
	must(`UPDATE journal_entries SET status = 'posted', posted_by = $2, posted_at = now() WHERE id = $1`, jv, f.user)
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return finance.CancelPaymentMade(ctx, tx, f.company, jv, f.user, finance.MadeAdvance, "Not this workflow", tax.Today())
	})
	if !errors.As(err, &made) || made.Code != "validation" {
		t.Fatalf("ordinary journal cancel: %v", err)
	}

	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return finance.CancelPaymentMade(ctx, tx, f.company, posted.ID, f.user, finance.MadeSupplier, "Too early", tax.Today().AddDate(0, 0, -1))
	})
	if !errors.As(err, &made) || made.Code != "validation" {
		t.Fatalf("yesterday: %v", err)
	}
	must(`INSERT INTO fiscal_closings (id, company_id, fiscal_year, start_date, end_date, profit, closed_by)
		VALUES ($1,$2,'2627', DATE '2026-04-01', $3, 0, $4)`, uuid.New(), f.company, tax.Today(), f.user)
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return finance.CancelPaymentMade(ctx, tx, f.company, posted.ID, f.user, finance.MadeSupplier, "Closed books", tax.Today())
	})
	if err == nil {
		t.Fatal("closed period cancel succeeded")
	}
	var still string
	if err := pool.QueryRow(ctx, `SELECT status FROM payments WHERE id = $1`, posted.ID).Scan(&still); err != nil || still != "posted" {
		t.Fatalf("closed cancel changed %s %v", still, err)
	}
	must(`UPDATE fiscal_closings SET reopened_at = now(), reopened_by = $2, reopen_reason = 'Synthetic reopen' WHERE company_id = $1`, f.company, f.user)

	ids := make([]uuid.UUID, 1024)
	allocs := make([]finance.MadeAllocation, 1024)
	for i := 0; i < 1024; i++ {
		ids[i] = uuid.New()
		must(`INSERT INTO payments (id, company_id, branch_id, kind, party_type, party_id, party_name, account_id, payment_no, payment_date, amount, mode, status, created_by, posted_by, posted_at)
			VALUES ($1,$2,$3,'receipt','customer',$4,'Replay customer',$5,$6,CURRENT_DATE,1,'cash','posted',$7,$7,now())`,
			ids[i], f.company, f.branch, f.customer, f.cash, "K-"+uuid.NewString()[:8], f.user)
		allocs[i] = finance.MadeAllocation{DocID: ids[i], Amount: 100}
	}
	boundKey := uuid.New()
	bound := finance.PaymentMade{Company: f.company, Branch: f.branch, Kind: finance.MadeRefund, Party: f.customer, Account: f.cash, User: f.user, Date: tax.Today(), Amount: 102400, Mode: "cash", IdempotencyKey: boundKey, Allocations: allocs}
	var boundOut finance.PostedPaymentMade
	if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		boundOut, err = finance.PostPaymentMade(ctx, tx, bound)
		return err
	}); err != nil || len(boundOut.IDs) != 1024 {
		t.Fatalf("1024 refunds: %+v %v", boundOut, err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM operation_keys WHERE company_id = $1 AND request_key = $2`, f.company, boundKey); err != nil {
		t.Fatal(err)
	}
	var boundRetry finance.PostedPaymentMade
	if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		boundRetry, err = finance.PostPaymentMade(ctx, tx, bound)
		return err
	}); err != nil || !boundRetry.Replay || len(boundRetry.IDs) != 1024 {
		t.Fatalf("1024 legacy replay: %+v %v", boundRetry, err)
	}

	splitKey := uuid.New()
	splitReceipts := []uuid.UUID{uuid.New(), uuid.New()}
	for i, id := range splitReceipts {
		must(`INSERT INTO payments (id, company_id, branch_id, kind, party_type, party_id, party_name, account_id, payment_no, payment_date, amount, mode, status, created_by, posted_by, posted_at)
			VALUES ($1,$2,$3,'receipt','customer',$4,'Replay customer',$5,$6,CURRENT_DATE,5,'cash','posted',$7,$7,now())`,
			id, f.company, f.branch, f.customer, f.cash, "SP-"+string(rune('A'+i)), f.user)
	}
	split := finance.PaymentMade{Company: f.company, Branch: f.branch, Kind: finance.MadeRefund, Party: f.customer, Account: f.cash, User: f.user, Date: tax.Today(), Amount: 1000, Mode: "cash", IdempotencyKey: splitKey,
		Allocations: []finance.MadeAllocation{{DocID: splitReceipts[0], Amount: 500}, {DocID: splitReceipts[1], Amount: 500}}}
	var splitOut finance.PostedPaymentMade
	if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		splitOut, err = finance.PostPaymentMade(ctx, tx, split)
		return err
	}); err != nil || len(splitOut.IDs) != 2 {
		t.Fatalf("split refund: %+v %v", splitOut, err)
	}
	otherBranch := uuid.New()
	must(`INSERT INTO journal_entries (id, company_id, branch_id, source, entry_no, entry_date, narration, total, status, created_by, voucher_type)
		VALUES ($1,$2,$3,'manual','RF-OTHER',CURRENT_DATE,'other branch',5,'draft',$4,'RF')`,
		otherBranch, f.company, f.other, f.user)
	must(`INSERT INTO journal_lines (entry_id, line_no, company_id, branch_id, account_id, debit, credit, narration)
		VALUES ($1,1,$2,$3,$4,5,0,'other'), ($1,2,$2,$3,$4,0,5,'other')`,
		otherBranch, f.company, f.other, f.cash)
	must(`UPDATE journal_entries SET status = 'posted', posted_by = $2, posted_at = now() WHERE id = $1`, otherBranch, f.user)

	must(`CREATE OR REPLACE FUNCTION fail_last_refund() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
		  IF NEW.id = '` + splitOut.IDs[1].String() + `'::uuid AND NEW.status = 'cancelled' THEN
		    RAISE EXCEPTION 'forced last refund failure';
		  END IF;
		  RETURN NEW;
		END $$`)
	must(`CREATE TRIGGER fail_last_refund BEFORE UPDATE ON journal_entries FOR EACH ROW EXECUTE FUNCTION fail_last_refund()`)
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return finance.CancelPaymentMade(ctx, tx, f.company, splitOut.IDs[0], f.user, finance.MadeRefund, "Forced failure", tax.Today())
	})
	must(`DROP TRIGGER fail_last_refund ON journal_entries`)
	if err == nil {
		t.Fatal("forced failure did not stop cancel")
	}
	var postedLeft int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM journal_entries WHERE id = ANY($1) AND status = 'posted'`, splitOut.IDs).Scan(&postedLeft); err != nil || postedLeft != 2 {
		t.Fatalf("forced failure left %d posted %v", postedLeft, err)
	}
	if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return finance.CancelPaymentMade(ctx, tx, f.company, splitOut.IDs[0], f.user, finance.MadeRefund, "Cancel split", tax.Today())
	}); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM journal_entries WHERE id = ANY($1) AND status = 'cancelled'`, splitOut.IDs).Scan(&postedLeft); err != nil || postedLeft != 2 {
		t.Fatalf("split cancel left %d cancelled", postedLeft)
	}
	var otherStatus string
	if err := pool.QueryRow(ctx, `SELECT status FROM journal_entries WHERE id = $1`, otherBranch).Scan(&otherStatus); err != nil || otherStatus != "posted" {
		t.Fatalf("other branch refund %s %v", otherStatus, err)
	}
}

type madeCompany struct {
	company, branch, other, supplier, otherSupplier, customer, cash, bank, user uuid.UUID
}

func seedMadeCompany(t *testing.T, pool *pgxpool.Pool) madeCompany {
	t.Helper()
	ctx := context.Background()
	f := madeCompany{company: uuid.New(), branch: uuid.New(), other: uuid.New(), supplier: uuid.New(), otherSupplier: uuid.New(), customer: uuid.New(), cash: uuid.New(), bank: uuid.New(), user: uuid.New()}
	group, loc, loc2, cat, sub, typ := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	code := "MR" + strings.ToUpper(f.company.String()[:2])
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	must(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Replay group')`, group, code)
	must(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Replay', 'x')`, f.user, "replay-"+f.user.String()+"@example.test")
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start, tax_id) VALUES ($1, $2, $3, 'Replay co', 'Replay co', 'INR', 4, '')`, []any{f.company, group, code}},
		{`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, $3, 'Cat')`, []any{cat, group, "CAT_" + code}},
		{`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'GENERAL', 'Sub')`, []any{sub, cat}},
		{`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'TRADING', 'Trade')`, []any{typ, sub}},
		{`INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, true)`, []any{f.company, typ}},
	} {
		if _, err := tx.Exec(ctx, q.sql, q.args...); err != nil {
			_ = tx.Rollback(ctx)
			t.Fatal(err)
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO company_financial_years (id, company_id, fiscal_year, start_date, end_date)
		SELECT gen_random_uuid(), $1,
		       lpad((y % 100)::text, 2, '0') || lpad(((y + 1) % 100)::text, 2, '0'),
		       make_date(y, 4, 1), make_date(y + 1, 3, 31)
		  FROM generate_series(2022, CASE WHEN extract(month FROM current_date) < 4
		       THEN extract(year FROM current_date)::int - 1 ELSE extract(year FROM current_date)::int END) AS y`, f.company); err != nil {
		_ = tx.Rollback(ctx)
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	must(`INSERT INTO locations (id, group_id, code, name, address) VALUES ($1, $2, $3, 'Replay yard', '{"state":"Maharashtra"}')`, loc, group, code)
	must(`INSERT INTO locations (id, group_id, code, name, address) VALUES ($1, $2, $3, 'Replay other', '{"state":"Maharashtra"}')`, loc2, group, "MB"+strings.ToUpper(f.company.String()[:2]))
	must(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, $4, 'Replay branch', 'branch', '{"state":"Maharashtra"}')`, f.branch, f.company, loc, code)
	must(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, $4, 'Replay other', 'branch', '{"state":"Maharashtra"}')`, f.other, f.company, loc2, "MB"+strings.ToUpper(f.company.String()[:2]))
	must(`INSERT INTO suppliers (id, company_id, code, name, state_code) VALUES ($1, $2, 'RS1', 'Replay supplier', '27')`, f.supplier, f.company)
	must(`INSERT INTO suppliers (id, company_id, code, name, state_code) VALUES ($1, $2, 'RS2', 'Other supplier', '27')`, f.otherSupplier, f.company)
	must(`INSERT INTO customers (id, company_id, code, name, state_code) VALUES ($1, $2, 'RC1', 'Replay customer', '27')`, f.customer, f.company)
	if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		if err := ledger.EnsureChart(ctx, tx, f.company); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT id FROM accounts WHERE company_id = $1 AND system_key = 'cash'`, f.company).Scan(&f.cash); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT id FROM accounts WHERE company_id = $1 AND system_key = 'bank'`, f.company).Scan(&f.bank)
	}); err != nil {
		t.Fatal(err)
	}
	return f
}
