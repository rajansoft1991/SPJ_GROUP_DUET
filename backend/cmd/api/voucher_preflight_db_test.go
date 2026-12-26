package main

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/admin"
	"spjerp/internal/auth"
	"spjerp/internal/release"
	"spjerp/internal/testdb"
)

func TestVoucherPreflightCompanyScope(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "voucher_pre_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	if _, err := adm.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	defer adm.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "voucher preflight"}); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	run := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}

	g, cat, sub, typ := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	coA, coB := uuid.New(), uuid.New()
	run(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'VPRG', 'Voucher preflight group')`, g)
	run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, g)
	run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub, cat)
	run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GENER', 'General')`, typ, sub)
	insertCompany(t, pool, coA, g, "VPRA", "Voucher company A", typ)
	insertCompany(t, pool, coB, g, "VPRB", "Voucher company B", typ)
	user := uuid.New()
	hash, err := auth.HashPassword("Synthetic-Voucher-Preflight-1")
	if err != nil {
		t.Fatal(err)
	}
	run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'voucher.pre@example.invalid', 'Synthetic admin', $2, true)`, user, hash)

	seed := func(co uuid.UUID, branchCode, invoiceNo, billNo string) {
		t.Helper()
		loc, br, cust, sup := uuid.New(), uuid.New(), uuid.New(), uuid.New()
		run(`INSERT INTO locations (id, group_id, company_id, code, name) VALUES ($1, $2, $3, $4, 'Preflight branch')`, loc, g, co, branchCode)
		run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, $4, 'Preflight branch', 'branch', '{"state":"Maharashtra"}'::jsonb)`, br, co, loc, branchCode)
		run(`INSERT INTO customers (id, company_id, code, name, state_code) VALUES ($1, $2, $3, 'Synthetic customer', '27')`, cust, co, branchCode+"C")
		run(`INSERT INTO suppliers (id, company_id, code, name, state_code) VALUES ($1, $2, $3, 'Synthetic supplier', '27')`, sup, co, branchCode+"S")
		run(`INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_no, invoice_date, due_date, customer_id, customer,
			place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by)
			VALUES ($1, $2, $3, $4, $5, '2026-06-15', '2026-06-15', $6, '{"name":"Synthetic customer"}', '27', 'intra', 1, 0, 0, 0, 0, 1, 'posted', $7)`,
			uuid.New(), co, br, typ, invoiceNo, cust, user)
		run(`INSERT INTO purchase_bills (id, company_id, branch_id, business_type_id, bill_no, bill_date, due_date, supplier_id, supplier,
			supplier_invoice_no, supplier_invoice_date, supplier_invoice_fy, place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by)
			VALUES ($1, $2, $3, $4, $5, '2026-06-15', '2026-06-15', $6, '{"name":"Synthetic supplier"}', $7, '2026-06-15', '2026-27', '27', 'intra', 1, 0, 0, 0, 0, 1, 'posted', $8)`,
			uuid.New(), co, br, typ, billNo, sup, billNo, user)
	}
	seed(coA, "VPRA", "VPRA/2627/0001", "VPRASI2627000001")
	seed(coB, "VPRB", "VPRB/2627/0001", "VPRB/PB/2627/0002")

	found, err := admin.VoucherPreflight(ctx, pool, "VPRG", "VPRA")
	if err != nil {
		t.Fatal(err)
	}
	if len(found) == 0 {
		t.Fatal("company A collision across a sales invoice and the rewritten number was not reported")
	}
	other, err := admin.VoucherPreflight(ctx, pool, "VPRG", "VPRB")
	if err != nil {
		t.Fatal(err)
	}
	if len(other) != 0 {
		t.Fatalf("company B was judged with company A numbers: %+v", other)
	}
	var before string
	if err := pool.QueryRow(ctx, `SELECT invoice_no FROM sales_invoices WHERE company_id = $1`, coA).Scan(&before); err != nil || before != "VPRA/2627/0001" {
		t.Fatalf("issued number changed: %s %v", before, err)
	}
	if err := runVoucherPreflight(ctx, dbURL, "VPRG", "VPRA"); !errors.Is(err, errVoucherPreflight) {
		t.Fatalf("command with a collision: %v", err)
	}
	if err := runVoucherPreflight(ctx, dbURL, "VPRG", "VPRB"); err != nil {
		t.Fatalf("command with no collision: %v", err)
	}
	if err := runVoucherPreflight(ctx, dbURL, "", coB.String()); err != nil {
		t.Fatalf("company id: %v", err)
	}

	g2, cat2, sub2, typ2, coC := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	run(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'VPRH', 'Second voucher group')`, g2)
	run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat2, g2)
	run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub2, cat2)
	run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GENER', 'General')`, typ2, sub2)
	insertCompany(t, pool, coC, g2, "VPRA", "Voucher company C", typ2)
	loc, br, cust := uuid.New(), uuid.New(), uuid.New()
	run(`INSERT INTO locations (id, group_id, company_id, code, name) VALUES ($1, $2, $3, 'VPRC', 'Second group branch')`, loc, g2, coC)
	run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, 'VPRC', 'Second group branch', 'branch', '{"state":"Maharashtra"}'::jsonb)`, br, coC, loc)
	run(`INSERT INTO customers (id, company_id, code, name, state_code) VALUES ($1, $2, 'VPRCC', 'Synthetic customer', '27')`, cust, coC)
	run(`INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_no, invoice_date, due_date, customer_id, customer,
		place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by)
		VALUES ($1, $2, $3, $4, 'VPRC/2627/0009', '2026-06-15', '2026-06-15', $5, '{"name":"Synthetic customer"}', '27', 'intra', 1, 0, 0, 0, 0, 1, 'posted', $6)`,
		uuid.New(), coC, br, typ2, cust, user)
	if _, err := admin.VoucherPreflight(ctx, pool, "", "VPRA"); err == nil || !strings.Contains(err.Error(), "more than one group") {
		t.Fatalf("ambiguous company code: %v", err)
	}
	same, err := admin.VoucherPreflight(ctx, pool, "VPRH", "VPRA")
	if err != nil {
		t.Fatal(err)
	}
	if len(same) != 0 {
		t.Fatalf("second group company VPRA was judged with the first group: %+v", same)
	}
	first, err := admin.VoucherPreflight(ctx, pool, "VPRG", "VPRA")
	if err != nil || len(first) == 0 {
		t.Fatalf("first group company VPRA: %v %+v", err, first)
	}
}
