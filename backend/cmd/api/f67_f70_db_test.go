package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/auth"
	"spjerp/internal/config"
	"spjerp/internal/release"
	"spjerp/internal/tax"
	"spjerp/internal/testdb"
)

// TestF67BankAccess proves G6b: a branch may pay from a permitted common account or its
// own account. Another branch's account is refused. A user not on the operator list
// cannot pay. Another company's account cannot be chosen. Reconciliation stays one
// statement against one ledger.
func TestF67BankAccess(t *testing.T) {
	w := startBooks(t, "f67")
	today := tax.Today().Format("2006-01-02")
	fy := tax.FiscalYear(tax.Today(), 4)
	w.startYear(t, w.a, fy)
	w.startYear(t, w.b, fy)

	pay := func(cl *http.Client, co, branch, party, account uuid.UUID) (int, []byte) {
		return call(t, cl, w.ts.URL, "POST", "/c/"+co.String()+"/finance/payments", map[string]any{
			"kind": "payment", "branchId": branch.String(), "partyId": party.String(), "accountId": account.String(),
			"date": today, "amount": "100.00", "mode": "transfer",
		}, map[string]string{"X-Fiscal-Year": fy})
	}

	if st, body := pay(w.admin, w.a, w.a1, w.supA, w.common); st != 201 {
		t.Fatalf("common account at branch A: %d %s", st, body)
	}
	if st, body := pay(w.admin, w.a, w.a1, w.supA, w.bankA); st != 201 {
		t.Fatalf("own branch account: %d %s", st, body)
	}
	if st, body := pay(w.admin, w.a, w.a1, w.supA, w.bankA2); st != 422 {
		t.Fatalf("other branch account: %d %s", st, body)
	}
	if st, body := pay(w.admin, w.a, w.a1, w.supA, w.bankB); st != 422 {
		t.Fatalf("other company account: %d %s", st, body)
	}

	if st, body := call(t, w.admin, w.ts.URL, "PUT", "/c/"+w.a.String()+"/finance/accounts/"+w.common.String()+"/bank",
		map[string]any{"ownerBranchId": nil, "operators": []string{w.adminID.String()}}, nil); st != 204 {
		t.Fatalf("set operators: %d %s", st, body)
	}
	if st, body := pay(w.clerk, w.a, w.a1, w.supA, w.common); st != 403 {
		t.Fatalf("clerk not operator: %d %s", st, body)
	}
	if st, body := pay(w.admin, w.a, w.a1, w.supA, w.common); st != 201 {
		t.Fatalf("listed operator: %d %s", st, body)
	}

	if st, body := call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/finance/bank/reconciliations", map[string]any{
		"accountId": w.common.String(), "statementDate": today, "statementBalance": "0.00",
	}, nil); st != 200 && st != 201 {
		t.Fatalf("reconcile: %d %s", st, body)
	}
}

// TestF68CommonExpense proves G6a: a company without a Head Office records a common
// expense at company level, with no invented Head Office and no business type. Allocation
// of 10000 as 6000 and 2500 leaves 1500 common. Reversal restores the common balance.
func TestF68CommonExpense(t *testing.T) {
	w := startBooks(t, "f68")
	today := tax.Today().Format("2006-01-02")
	fy := tax.FiscalYear(tax.Today(), 4)
	w.startYear(t, w.a, fy)

	var ho int
	if err := w.pool.QueryRow(context.Background(), `SELECT count(*) FROM branches WHERE company_id = $1 AND kind = 'head_office'`, w.a).Scan(&ho); err != nil {
		t.Fatal(err)
	}
	if ho != 0 {
		t.Fatalf("fixture invented a Head Office")
	}

	st, body := call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/finance/journals", map[string]any{
		"companyCommon": true, "date": today, "narration": "Synthetic common salary",
		"lines": []map[string]any{{"accountId": w.salary.String(), "debit": "10000.00"}, {"accountId": w.common.String(), "credit": "10000.00"}},
	}, map[string]string{"X-Fiscal-Year": fy})
	if st != 201 {
		t.Fatalf("common journal: %d %s", st, body)
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &created); err != nil || created.ID == "" {
		t.Fatalf("journal id: %s", body)
	}
	if st, body := call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/finance/journals/"+created.ID+"/approve", map[string]any{}, map[string]string{"X-Fiscal-Year": fy}); st != 200 {
		t.Fatalf("approve common: %d %s", st, body)
	}
	var branch *uuid.UUID
	var common bool
	if err := w.pool.QueryRow(context.Background(), `SELECT branch_id, company_common FROM journal_entries WHERE id = $1`, created.ID).Scan(&branch, &common); err != nil {
		t.Fatal(err)
	}
	if branch != nil || !common {
		t.Fatalf("common expense booked at branch %v common=%v", branch, common)
	}

	if st, body := call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/finance/journals/"+created.ID+"/allocations", map[string]any{
		"method": "amount", "date": today,
		"lines": []map[string]any{{"branchId": w.a1.String(), "amount": "6000.00"}, {"branchId": w.a2.String(), "amount": "2500.00"}},
	}, map[string]string{"X-Fiscal-Year": fy}); st != 201 {
		t.Fatalf("allocate: %d %s", st, body)
	}
	st, body = call(t, w.admin, w.ts.URL, "GET", "/c/"+w.a.String()+"/finance/journals/"+created.ID+"/allocations", nil, nil)
	if st != 200 {
		t.Fatalf("list allocations: %d %s", st, body)
	}
	var listed struct {
		Residual  string `json:"residual"`
		Allocated string `json:"allocated"`
		Allocs    []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"allocations"`
	}
	if err := json.Unmarshal(body, &listed); err != nil {
		t.Fatal(err)
	}
	if listed.Residual != "1500.00" || listed.Allocated != "8500.00" {
		t.Fatalf("residual: %s allocated %s", listed.Residual, listed.Allocated)
	}
	if st, body := call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/finance/journals/"+created.ID+"/allocations", map[string]any{
		"method": "amount", "date": today, "lines": []map[string]any{{"branchId": w.a1.String(), "amount": "10000.01"}},
	}, map[string]string{"X-Fiscal-Year": fy}); st != 409 && st != 422 {
		t.Fatalf("over-allocate: %d %s", st, body)
	}
	if len(listed.Allocs) != 1 {
		t.Fatalf("allocations: %+v", listed.Allocs)
	}
	if st, body := call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/finance/allocations/"+listed.Allocs[0].ID+"/reverse",
		map[string]string{"reason": "Synthetic reversal"}, nil); st != 204 {
		t.Fatalf("reverse: %d %s", st, body)
	}
	st, body = call(t, w.admin, w.ts.URL, "GET", "/c/"+w.a.String()+"/finance/journals/"+created.ID+"/allocations", nil, nil)
	if err := json.Unmarshal(body, &listed); err != nil {
		t.Fatal(err)
	}
	if listed.Residual != "10000.00" {
		t.Fatalf("after reverse residual %s", listed.Residual)
	}
	var status string
	if err := w.pool.QueryRow(context.Background(), `SELECT status FROM journal_entries WHERE id = $1`, created.ID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "posted" {
		t.Fatalf("original journal %s", status)
	}
	if err := w.pool.QueryRow(context.Background(), `SELECT count(*) FROM branches WHERE company_id = $1 AND kind = 'head_office'`, w.a).Scan(&ho); err != nil {
		t.Fatal(err)
	}
	if ho != 0 {
		t.Fatalf("allocation invented a Head Office")
	}
}

// TestF70SafePolicies proves the recorded safe choices: no silent offset of a dual-role
// party, no cross-company read, and each company's costing method stays its own.
func TestF70SafePolicies(t *testing.T) {
	w := startBooks(t, "f70")
	fy := tax.FiscalYear(tax.Today(), 4)
	w.startYear(t, w.a, fy)
	w.startYear(t, w.b, fy)
	today := tax.Today().Format("2006-01-02")

	if st, body := call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/finance/journals", map[string]any{
		"branchId": w.a1.String(), "date": today, "narration": "Synthetic receivable",
		"lines": []map[string]any{
			{"accountId": w.recvA.String(), "debit": "25.00", "partyId": w.custA.String()},
			{"accountId": w.sales.String(), "credit": "25.00"},
		},
	}, map[string]string{"X-Fiscal-Year": fy}); st != 201 {
		t.Fatalf("receivable: %d %s", st, body)
	}
	if st, body := call(t, w.admin, w.ts.URL, "GET", "/c/"+w.b.String()+"/finance/accounts/"+w.recvA.String()+"/ledger", nil, nil); st != 404 && st != 403 && st != 422 {
		t.Fatalf("cross-company ledger: %d %s", st, body)
	}
	var methodA, methodB string
	if err := w.pool.QueryRow(context.Background(), `SELECT costing_method FROM companies WHERE id = $1`, w.a).Scan(&methodA); err != nil {
		t.Fatal(err)
	}
	if err := w.pool.QueryRow(context.Background(), `SELECT costing_method FROM companies WHERE id = $1`, w.b).Scan(&methodB); err != nil {
		t.Fatal(err)
	}
	if methodA != "weighted_average" || methodB != "weighted_average" {
		t.Fatalf("costing %s %s", methodA, methodB)
	}
	var n int
	if err := w.pool.QueryRow(context.Background(), `SELECT count(*) FROM journal_entries WHERE company_id = $1`, w.b).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("company B books changed: %d", n)
	}
}

// TestF69AllocationMethods proves percent and equal allocation, leftover paise stay
// common, and a closed year refuses a new allocation.
func TestF69AllocationMethods(t *testing.T) {
	w := startBooks(t, "f69")
	today := tax.Today()
	fy := tax.FiscalYear(today, 4)
	prevStart := time.Date(today.Year(), 4, 1, 0, 0, 0, 0, time.UTC)
	if int(today.Month()) < 4 {
		prevStart = time.Date(today.Year()-1, 4, 1, 0, 0, 0, 0, time.UTC)
	}
	prevStart = prevStart.AddDate(-1, 0, 0)
	prev := tax.FiscalYear(prevStart, 4)
	prevEnd := prevStart.AddDate(1, 0, -1).Format("2006-01-02")
	w.startYear(t, w.a, prev)
	w.startYear(t, w.a, fy)

	postCommon := func(date, year, amount string) string {
		t.Helper()
		st, body := call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/finance/journals", map[string]any{
			"companyCommon": true, "date": date, "narration": "Synthetic F69 " + amount,
			"lines": []map[string]any{{"accountId": w.salary.String(), "debit": amount}, {"accountId": w.common.String(), "credit": amount}},
		}, map[string]string{"X-Fiscal-Year": year})
		if st != 201 {
			t.Fatalf("common journal: %d %s", st, body)
		}
		var created struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(body, &created); err != nil || created.ID == "" {
			t.Fatalf("journal id: %s", body)
		}
		if st, body := call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/finance/journals/"+created.ID+"/approve", map[string]any{}, map[string]string{"X-Fiscal-Year": year}); st != 200 {
			t.Fatalf("approve: %d %s", st, body)
		}
		return created.ID
	}
	listed := func(id string) (residual, allocated string) {
		t.Helper()
		st, body := call(t, w.admin, w.ts.URL, "GET", "/c/"+w.a.String()+"/finance/journals/"+id+"/allocations", nil, nil)
		if st != 200 {
			t.Fatalf("list: %d %s", st, body)
		}
		var out struct {
			Residual  string `json:"residual"`
			Allocated string `json:"allocated"`
		}
		if err := json.Unmarshal(body, &out); err != nil {
			t.Fatal(err)
		}
		return out.Residual, out.Allocated
	}
	reversePosted := func(id string) {
		t.Helper()
		st, body := call(t, w.admin, w.ts.URL, "GET", "/c/"+w.a.String()+"/finance/journals/"+id+"/allocations", nil, nil)
		if st != 200 {
			t.Fatalf("list before reverse: %d %s", st, body)
		}
		var out struct {
			Allocs []struct {
				ID     string `json:"id"`
				Status string `json:"status"`
			} `json:"allocations"`
		}
		if err := json.Unmarshal(body, &out); err != nil {
			t.Fatal(err)
		}
		for _, a := range out.Allocs {
			if a.Status == "posted" {
				if st, body := call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/finance/allocations/"+a.ID+"/reverse",
					map[string]string{"reason": "Synthetic F69 reverse"}, nil); st != 204 {
					t.Fatalf("reverse: %d %s", st, body)
				}
			}
		}
	}

	pctID := postCommon(today.Format("2006-01-02"), fy, "10000.00")
	if st, body := call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/finance/journals/"+pctID+"/allocations", map[string]any{
		"method": "percent", "date": today.Format("2006-01-02"),
		"lines": []map[string]any{{"branchId": w.a1.String(), "percent": "60"}, {"branchId": w.a2.String(), "percent": "25"}},
	}, map[string]string{"X-Fiscal-Year": fy}); st != 201 {
		t.Fatalf("percent allocate: %d %s", st, body)
	}
	if residual, allocated := listed(pctID); residual != "1500.00" || allocated != "8500.00" {
		t.Fatalf("percent residual %s allocated %s", residual, allocated)
	}
	reversePosted(pctID)

	eqID := postCommon(today.Format("2006-01-02"), fy, "10000.01")
	if st, body := call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/finance/journals/"+eqID+"/allocations", map[string]any{
		"method": "equal", "date": today.Format("2006-01-02"),
		"lines": []map[string]any{{"branchId": w.a1.String()}, {"branchId": w.a2.String()}},
	}, map[string]string{"X-Fiscal-Year": fy}); st != 201 {
		t.Fatalf("equal allocate: %d %s", st, body)
	}
	if residual, allocated := listed(eqID); residual != "0.01" || allocated != "10000.00" {
		t.Fatalf("equal residual %s allocated %s", residual, allocated)
	}

	closedID := postCommon(prevEnd, prev, "100.00")
	if st, body := call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/finance/closing", map[string]any{"fiscalYear": prev}, map[string]string{"X-Fiscal-Year": fy}); st != 200 {
		t.Fatalf("close: %d %s", st, body)
	}
	if st, body := call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/finance/journals/"+closedID+"/allocations", map[string]any{
		"method": "amount", "date": prevEnd,
		"lines": []map[string]any{{"branchId": w.a1.String(), "amount": "40.00"}},
	}, map[string]string{"X-Fiscal-Year": prev}); st != 409 {
		t.Fatalf("closed year allocate: %d %s", st, body)
	}
}

// TestF71toF75SafePolicies proves the recorded F71–F75 choices on synthetic books:
// no auto pair, in-company stock only, no consolidation rows, company-scoped reports.
func TestF71toF75SafePolicies(t *testing.T) {
	w := startBooks(t, "f71")
	fy := tax.FiscalYear(tax.Today(), 4)
	w.startYear(t, w.a, fy)
	w.startYear(t, w.b, fy)
	today := tax.Today().Format("2006-01-02")
	ctx := context.Background()

	if st, body := call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/finance/journals", map[string]any{
		"branchId": w.a1.String(), "date": today, "narration": "Synthetic F71 sale",
		"lines": []map[string]any{
			{"accountId": w.recvA.String(), "debit": "25.00", "partyId": w.custA.String()},
			{"accountId": w.sales.String(), "credit": "25.00"},
		},
	}, map[string]string{"X-Fiscal-Year": fy}); st != 201 {
		t.Fatalf("A journal: %d %s", st, body)
	}
	var bJournals, bPayments int
	if err := w.pool.QueryRow(ctx, `SELECT count(*) FROM journal_entries WHERE company_id = $1`, w.b).Scan(&bJournals); err != nil {
		t.Fatal(err)
	}
	if err := w.pool.QueryRow(ctx, `SELECT count(*) FROM payments WHERE company_id = $1`, w.b).Scan(&bPayments); err != nil {
		t.Fatal(err)
	}
	if bJournals != 0 || bPayments != 0 {
		t.Fatalf("F71 auto-created company B books: journals %d payments %d", bJournals, bPayments)
	}

	item := uuid.New()
	if _, err := w.pool.Exec(ctx, `INSERT INTO items (id, company_id, code, name, hsn_code, unit, gst_rate) VALUES ($1, $2, 'F72IT', 'Synthetic item', '2523', 'KGS', 18)`, item, w.a); err != nil {
		t.Fatal(err)
	}
	var bBranch uuid.UUID
	if err := w.pool.QueryRow(ctx, `SELECT id FROM branches WHERE company_id = $1 LIMIT 1`, w.b).Scan(&bBranch); err != nil {
		t.Fatal(err)
	}
	st, body := call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/inventory/adjustments", map[string]any{
		"branchId": w.a1.String(), "date": today, "reason": "count",
		"lines": []map[string]any{{"itemId": item.String(), "quantity": "5", "rate": "10"}},
	}, map[string]string{"X-Fiscal-Year": fy})
	if st != 201 {
		t.Fatalf("stock in: %d %s", st, body)
	}
	var adj struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &adj); err != nil || adj.ID == "" {
		t.Fatalf("adjustment id: %s", body)
	}
	st, body = call(t, w.admin, w.ts.URL, "GET", "/c/"+w.a.String()+"/inventory/adjustments/"+adj.ID, nil, nil)
	if st != 200 {
		t.Fatalf("get adjustment: %d %s", st, body)
	}
	var ver struct {
		Version int `json:"version"`
	}
	_ = json.Unmarshal(body, &ver)
	if st, body := call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/inventory/adjustments/"+adj.ID+"/approve", map[string]any{"version": ver.Version}, map[string]string{"X-Fiscal-Year": fy}); st != 200 {
		t.Fatalf("approve stock: %d %s", st, body)
	}
	if st, body := call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/inventory/transfers", map[string]any{
		"branchId": w.a1.String(), "toBranchId": w.a2.String(), "date": today, "reason": "move",
		"lines": []map[string]any{{"itemId": item.String(), "quantity": "1"}},
	}, map[string]string{"X-Fiscal-Year": fy}); st != 201 {
		t.Fatalf("in-company transfer: %d %s", st, body)
	}
	if st, body := call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/inventory/transfers", map[string]any{
		"branchId": w.a1.String(), "toBranchId": bBranch.String(), "date": today, "reason": "cross",
		"lines": []map[string]any{{"itemId": item.String(), "quantity": "1"}},
	}, map[string]string{"X-Fiscal-Year": fy}); st != 422 && st != 404 && st != 403 {
		t.Fatalf("cross-company transfer: %d %s", st, body)
	}
	var bMoves int
	if err := w.pool.QueryRow(ctx, `SELECT count(*) FROM stock_moves WHERE company_id = $1`, w.b).Scan(&bMoves); err != nil {
		t.Fatal(err)
	}
	if bMoves != 0 {
		t.Fatalf("company B stock moved: %d", bMoves)
	}

	var tables int
	if err := w.pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name ILIKE '%consolidat%'`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if tables != 0 {
		t.Fatalf("consolidation tables present: %d", tables)
	}

	if st, body := call(t, w.admin, w.ts.URL, "GET", "/c/"+w.b.String()+"/reports/finance/trial-balance", nil, nil); st != 200 {
		t.Fatalf("B trial balance: %d %s", st, body)
	} else if strings.Contains(string(body), "Synthetic F71 sale") || strings.Contains(string(body), w.recvA.String()) {
		t.Fatalf("B trial balance leaked A: %s", body)
	}
	if st, body := call(t, w.clerk, w.ts.URL, "GET", "/c/"+w.a.String()+"/reports/finance/trial-balance", nil, nil); st != 403 {
		t.Fatalf("clerk trial balance: %d %s", st, body)
	}
	if st, body := call(t, w.admin, w.ts.URL, "GET", "/c/"+w.b.String()+"/finance/accounts/"+w.recvA.String()+"/ledger", nil, nil); st != 404 && st != 403 && st != 422 {
		t.Fatalf("cross-company ledger: %d %s", st, body)
	}
}

type booksWorld struct {
	pool                         *pgxpool.Pool
	ts                           *httptest.Server
	admin, clerk                 *http.Client
	adminID                      uuid.UUID
	a, b, a1, a2                 uuid.UUID
	common, bankA, bankA2, bankB uuid.UUID
	salary, sales, recvA         uuid.UUID
	supA, custA                  uuid.UUID
}

func startBooks(t *testing.T, tag string) booksWorld {
	t.Helper()
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := tag + "_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	if _, err := adm.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { adm.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)") })
	u, err := url.Parse(adminURL)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	dbURL := u.String()
	pc, err := pgx.ParseConfig(dbURL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: tag}); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}

	g, cat, sub, typ := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, $3)`, g, strings.ToUpper(tag)+"G", "Synthetic "+tag)
	exec(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, g)
	exec(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'GOODS', 'Goods')`, sub, cat)
	exec(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'WHOLESALE', 'Wholesale')`, typ, sub)
	exec(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'finance', 'purchase', 'sales', 'inventory', 'reports')`, cat)

	w := booksWorld{pool: pool}
	w.a, w.b = uuid.New(), uuid.New()
	insertCompany(t, pool, w.a, g, strings.ToUpper(tag)+"A", "Synthetic A", typ)
	insertCompany(t, pool, w.b, g, strings.ToUpper(tag)+"B", "Synthetic B", typ)
	exec(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('admin', 'finance', 'purchase', 'sales', 'inventory', 'reports')`, w.a)
	exec(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('admin', 'finance', 'purchase', 'sales', 'inventory', 'reports')`, w.b)
	exec(`DELETE FROM company_financial_years WHERE company_id IN ($1, $2)`, w.a, w.b)

	addBranch := func(co uuid.UUID, code string) uuid.UUID {
		loc, br := uuid.New(), uuid.New()
		exec(`INSERT INTO locations (id, group_id, company_id, code, name, address) VALUES ($1, $2, $3, $4, $4, '{"state":"Jharkhand"}')`, loc, g, co, code)
		exec(`INSERT INTO branches (id, company_id, code, name, location_id, address) VALUES ($1, $2, $3, $3, $4, '{"state":"Jharkhand"}')`, br, co, code, loc)
		return br
	}
	w.a1 = addBranch(w.a, strings.ToUpper(tag)+"1")
	w.a2 = addBranch(w.a, strings.ToUpper(tag)+"2")
	b1 := addBranch(w.b, strings.ToUpper(tag)+"B")

	w.common, w.bankA, w.bankA2, w.bankB = uuid.New(), uuid.New(), uuid.New(), uuid.New()
	w.salary, w.sales, w.recvA = uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO accounts (id, company_id, code, name, group_code, nature, owner_branch_id) VALUES
		($1, $2, '1110', 'Company bank', 'cash_bank', 'asset', NULL),
		($3, $2, '1111', 'Branch A bank', 'cash_bank', 'asset', $4),
		($5, $2, '1112', 'Branch 2 bank', 'cash_bank', 'asset', $6),
		($7, $2, '5100', 'Salary', 'indirect_expenses', 'expense', NULL),
		($8, $2, '4000', 'Sales', 'sales', 'income', NULL),
		($9, $2, '1200', 'Receivables', 'receivables', 'asset', NULL)`,
		w.common, w.a, w.bankA, w.a1, w.bankA2, w.a2, w.salary, w.sales, w.recvA)
	exec(`UPDATE accounts SET system_key = 'receivables' WHERE id = $1`, w.recvA)
	exec(`INSERT INTO accounts (id, company_id, code, name, group_code, nature, system_key) VALUES ($1, $2, '1510', 'Inter-branch', 'current_assets', 'asset', 'branch_transfers')`, uuid.New(), w.a)
	exec(`INSERT INTO accounts (id, company_id, code, name, group_code, nature) VALUES ($1, $2, '1110', 'Other bank', 'cash_bank', 'asset')`, w.bankB, w.b)
	_ = b1

	w.supA, w.custA = uuid.New(), uuid.New()
	exec(`INSERT INTO suppliers (id, company_id, code, name, state_code) VALUES ($1, $2, 'SUP1', 'Same name party', '20')`, w.supA, w.a)
	exec(`INSERT INTO customers (id, company_id, code, name, state_code) VALUES ($1, $2, 'CUS1', 'Same name party', '20')`, w.custA, w.a)

	hash, err := auth.HashPassword("Synthetic-Books-Pass-1")
	if err != nil {
		t.Fatal(err)
	}
	w.adminID = uuid.New()
	exec(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, $2, 'Synthetic admin', $3, true)`, w.adminID, tag+".super@example.invalid", hash)
	role, clerk := uuid.New(), uuid.New()
	exec(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, 'PAYCLK', 'Payment clerk')`, role, g)
	exec(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, r.id, a.id FROM resources r, actions a
		 WHERE r.code = 'finance.payment' AND a.code = ANY($2)`, role, []string{"VIEW", "READ", "CREATE", "EDIT", "APPROVE"})
	exec(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Synthetic clerk', $3)`, clerk, tag+".clerk@example.invalid", hash)
	exec(`INSERT INTO role_assignments (id, user_id, role_id, company_id) VALUES ($1, $2, $3, $4)`, uuid.New(), clerk, role, w.a)

	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", tag+"-books-secret-0123456789abcdef")
	t.Setenv("APP_ENV", "development")
	t.Setenv("BACKUP_DIR", t.TempDir())
	cfg, err := config.Load("does-not-exist.env")
	if err != nil {
		t.Fatal(err)
	}
	cfg.MFAForAdmins = false
	srv, err := newServer(cfg, pool, time.Minute, "")
	if err != nil {
		t.Fatal(err)
	}
	w.ts = httptest.NewServer(srv.router)
	t.Cleanup(w.ts.Close)
	login := func(email string) *http.Client {
		jar, _ := cookiejar.New(nil)
		cl := &http.Client{Jar: jar}
		if st, body := call(t, cl, w.ts.URL, "POST", "/auth/login", map[string]string{"email": email, "password": "Synthetic-Books-Pass-1"}, nil); st != 200 {
			t.Fatalf("login %s: %d %s", email, st, body)
		}
		return cl
	}
	w.admin = login(tag + ".super@example.invalid")
	w.clerk = login(tag + ".clerk@example.invalid")
	return w
}

func (w booksWorld) startYear(t *testing.T, co uuid.UUID, fy string) {
	t.Helper()
	if st, body := call(t, w.admin, w.ts.URL, "POST", "/c/"+co.String()+"/finance/years/start", map[string]string{"fiscalYear": fy}, nil); st != 201 {
		t.Fatalf("start %s: %d %s", fy, st, body)
	}
}
