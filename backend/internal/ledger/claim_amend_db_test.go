package ledger_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/db"
	"spjerp/internal/ledger"
	"spjerp/internal/testdb"
)

func TestClaimJournalAmendParties(t *testing.T) {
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

	group, company, otherCo, branch, otherBranch, loc, otherLoc := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	user, customer, supplier, foreignCust := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	cat, sub, typ := uuid.New(), uuid.New(), uuid.New()
	code := "CJ" + strings.ToUpper(uuid.NewString()[:2])
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	must(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Claim amend group')`, group, code)
	must(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Claim amend', 'x')`, user, "cj-"+user.String()+"@example.test")
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start, tax_id) VALUES ($1, $2, $3, 'Claim amend co', 'Claim amend co', 'INR', 4, '')`, []any{company, group, code}},
		{`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start, tax_id) VALUES ($1, $2, $3, 'Other claim co', 'Other claim co', 'INR', 4, '')`, []any{otherCo, group, "Z" + code[1:]}},
		{`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, $3, 'Cat')`, []any{cat, group, "CAT_" + code}},
		{`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'GENERAL', 'Sub')`, []any{sub, cat}},
		{`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'TRADING', 'Trade')`, []any{typ, sub}},
		{`INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, true)`, []any{company, typ}},
		{`INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, true)`, []any{otherCo, typ}},
	} {
		if _, err := tx.Exec(ctx, q.sql, q.args...); err != nil {
			_ = tx.Rollback(ctx)
			t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	must(`INSERT INTO company_financial_years (id, company_id, fiscal_year, start_date, end_date)
		SELECT gen_random_uuid(), $1,
		       lpad((y % 100)::text, 2, '0') || lpad(((y + 1) % 100)::text, 2, '0'),
		       make_date(y, 4, 1), make_date(y + 1, 3, 31)
		  FROM generate_series(2022, CASE WHEN extract(month FROM current_date) < 4
		       THEN extract(year FROM current_date)::int - 1 ELSE extract(year FROM current_date)::int END) AS y`, company)
	must(`INSERT INTO locations (id, group_id, code, name, address) VALUES ($1, $2, $3, 'Claim yard', '{"state":"Maharashtra"}')`, loc, group, code)
	must(`INSERT INTO locations (id, group_id, code, name, address) VALUES ($1, $2, $3, 'Other claim yard', '{"state":"Maharashtra"}')`, otherLoc, group, "Y"+code[1:])
	must(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, $4, 'Claim branch', 'branch', '{"state":"Maharashtra"}')`, branch, company, loc, code)
	must(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, $4, 'Other claim branch', 'branch', '{"state":"Maharashtra"}')`, otherBranch, otherCo, otherLoc, "Y"+code[1:])
	must(`INSERT INTO customers (id, company_id, code, name, state_code, credit_days) VALUES ($1, $2, 'CJC1', 'Vendor customer', '27', 0)`, customer, company)
	must(`INSERT INTO customers (id, company_id, code, name, state_code, credit_days) VALUES ($1, $2, 'CJC2', 'Foreign customer', '27', 0)`, foreignCust, otherCo)
	must(`INSERT INTO suppliers (id, company_id, code, name, state_code, credit_days) VALUES ($1, $2, 'CJS1', 'Transporter supplier', '27', 0)`, supplier, company)

	var recv, loss, foreignAcc uuid.UUID
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		if err := ledger.EnsureChart(ctx, tx, company); err != nil {
			return err
		}
		if err := ledger.EnsureChart(ctx, tx, otherCo); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT id FROM accounts WHERE company_id = $1 AND system_key = 'receivables'`, company).Scan(&recv); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT id FROM accounts WHERE company_id = $1 AND system_key = 'stock_losses'`, company).Scan(&loss); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT id FROM accounts WHERE company_id = $1 AND system_key = 'receivables'`, otherCo).Scan(&foreignAcc)
	})
	if err != nil {
		t.Fatal(err)
	}

	claim := uuid.New()
	day := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return ledger.PostJournal(ctx, tx, ledger.Journal{
			Company: company, Branch: branch, Source: "handling.claim", SourceID: claim, Number: "CJA1", Date: day,
			Narration: "Synthetic claim",
			Lines: []ledger.JournalLine{
				{Account: recv, Debit: 5000, PartyType: "customer", PartyID: &customer},
				{Account: loss, Credit: 5000, PartyType: "supplier", PartyID: &supplier},
			},
		}, user)
	})
	if err != nil {
		t.Fatal(err)
	}

	amend := func(lines []ledger.JournalLine) error {
		return db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			var version int
			if err := tx.QueryRow(ctx, `SELECT version FROM journal_entries WHERE source = 'handling.claim' AND source_id = $1 AND reversal_of IS NULL`, claim).Scan(&version); err != nil {
				return err
			}
			_, err := ledger.AmendJournal(ctx, tx, "handling.claim", claim, lines, ledger.AmendMeta{
				Company: company, User: user, RequestKey: uuid.New(), Reason: "Claim party corrected", ExpectedVersion: version,
			})
			return err
		})
	}
	unknown := uuid.New()
	if err := amend([]ledger.JournalLine{
		{Account: recv, Debit: 5000, PartyType: "customer", PartyID: &unknown},
		{Account: loss, Credit: 5000},
	}); err == nil {
		t.Fatal("unknown claim party was accepted on amend")
	}
	if err := amend([]ledger.JournalLine{
		{Account: recv, Debit: 5000, PartyType: "customer", PartyID: &foreignCust},
		{Account: loss, Credit: 5000},
	}); err == nil {
		t.Fatal("wrong-company claim party was accepted on amend")
	}
	if err := amend([]ledger.JournalLine{
		{Account: recv, Debit: 5000, PartyType: "supplier", PartyID: &customer},
		{Account: loss, Credit: 5000},
	}); err == nil {
		t.Fatal("wrong-type claim party was accepted on amend")
	}
	if err := amend([]ledger.JournalLine{
		{Account: foreignAcc, Debit: 5000, PartyType: "customer", PartyID: &customer},
		{Account: loss, Credit: 5000},
	}); err == nil {
		t.Fatal("wrong-company account was accepted on amend")
	}
	if err := amend([]ledger.JournalLine{
		{Account: recv, Branch: otherBranch, Debit: 5000, PartyType: "customer", PartyID: &customer},
		{Account: loss, Credit: 5000},
	}); err == nil {
		t.Fatal("wrong-company branch was accepted on amend")
	}
	if err := amend([]ledger.JournalLine{
		{Account: recv, Debit: 5000, PartyType: "customer", PartyID: &customer},
		{Account: loss, Credit: 5000, PartyType: "supplier", PartyID: &supplier},
	}); err != nil {
		t.Fatal(err)
	}
	var keptCust, keptSup string
	if err := pool.QueryRow(ctx, `SELECT party_id::text FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id WHERE e.source_id = $1 AND l.party_type = 'customer'`, claim).Scan(&keptCust); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT party_id::text FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id WHERE e.source_id = $1 AND l.party_type = 'supplier'`, claim).Scan(&keptSup); err != nil {
		t.Fatal(err)
	}
	if keptCust != customer.String() || keptSup != supplier.String() {
		t.Fatalf("valid parties %s %s", keptCust, keptSup)
	}
}

func TestNewCompanyTDSReceivable(t *testing.T) {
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

	group, freeCo, occupiedCo := uuid.New(), uuid.New(), uuid.New()
	cat, sub, typ := uuid.New(), uuid.New(), uuid.New()
	code := "TN" + strings.ToUpper(uuid.NewString()[:2])
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	must(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'New TDS group')`, group, code)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start, tax_id) VALUES ($1, $2, $3, 'New TDS co', 'New TDS co', 'INR', 4, '')`, []any{freeCo, group, code}},
		{`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start, tax_id) VALUES ($1, $2, $3, 'Occupied TDS co', 'Occupied TDS co', 'INR', 4, '')`, []any{occupiedCo, group, "Z" + code[1:]}},
		{`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, $3, 'Cat')`, []any{cat, group, "CAT_" + code}},
		{`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'GENERAL', 'Sub')`, []any{sub, cat}},
		{`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'TRADING', 'Trade')`, []any{typ, sub}},
		{`INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, true)`, []any{freeCo, typ}},
		{`INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, true)`, []any{occupiedCo, typ}},
	} {
		if _, err := tx.Exec(ctx, q.sql, q.args...); err != nil {
			_ = tx.Rollback(ctx)
			t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	must(`INSERT INTO accounts (id, company_id, code, name, group_code, nature) VALUES ($1, $2, '1410', 'Own tax deposit', 'tax_assets', 'asset')`, uuid.New(), occupiedCo)
	if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		if err := ledger.EnsureChart(ctx, tx, freeCo); err != nil {
			return err
		}
		return ledger.EnsureChart(ctx, tx, occupiedCo)
	}); err != nil {
		t.Fatal(err)
	}
	var freeCode, occupiedName, occupiedRecv string
	if err := pool.QueryRow(ctx, `SELECT code FROM accounts WHERE company_id = $1 AND system_key = 'tds_receivable'`, freeCo).Scan(&freeCode); err != nil {
		t.Fatal(err)
	}
	if freeCode != "1410" {
		t.Fatalf("new company TDS receivable %s", freeCode)
	}
	if err := pool.QueryRow(ctx, `SELECT name FROM accounts WHERE company_id = $1 AND code = '1410'`, occupiedCo).Scan(&occupiedName); err != nil {
		t.Fatal(err)
	}
	if occupiedName != "Own tax deposit" {
		t.Fatalf("new company occupied 1410 was replaced: %s", occupiedName)
	}
	if err := pool.QueryRow(ctx, `SELECT code FROM accounts WHERE company_id = $1 AND system_key = 'tds_receivable'`, occupiedCo).Scan(&occupiedRecv); err != nil {
		t.Fatal(err)
	}
	if occupiedRecv != "1410-S" {
		t.Fatalf("new company usable TDS receivable %s", occupiedRecv)
	}
}
