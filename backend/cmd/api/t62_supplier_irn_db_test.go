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
	"spjerp/internal/testdb"
)

// TestT62SupplierIRNEWayBill is T62: a purchase bill stores the supplier IRN and e-way bill,
// GET returns those values on that bill only, and a second live bill cannot reuse them.
func TestT62SupplierIRNEWayBill(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "t62_irn_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "T62 supplier IRN"}); err != nil {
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

	g, cat, sub, typ, co := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	run(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'T62G', 'T62 group')`, g)
	run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, g)
	run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub, cat)
	run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GENER', 'General')`, typ, sub)
	run(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'sales', 'purchase', 'inventory')`, cat)
	insertCompany(t, pool, co, g, "T62C", "T62 company", typ)
	run(`UPDATE companies SET tax_id = $2 WHERE id = $1`, co, testGSTIN("27", 1))
	loc, branch := uuid.New(), uuid.New()
	run(`INSERT INTO locations (id, group_id, code, name) VALUES ($1, $2, 'T62B', 'T62B')`, loc, g)
	run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address, gstin) VALUES ($1, $2, $3, 'T62B', 'T62B', 'branch', '{"line1":"1 Synthetic Road","city":"Mumbai","state":"Maharashtra","postalCode":"400001"}'::jsonb, $4)`,
		branch, co, loc, testGSTIN("27", 2))
	run(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) VALUES ($1, $2, $3)`, branch, co, typ)

	const password = "Synthetic-T62-Pass-1"
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'admin.t62@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)
	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "t62-irn-test-secret-0123456789abcdef")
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
	ts := httptest.NewServer(srv.router)
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	cl := &http.Client{Jar: jar}
	if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": "admin.t62@example.invalid", "password": password}, nil); st != 200 {
		t.Fatalf("login: %d %s", st, b)
	}
	base := "/c/" + co.String()
	must := func(want int, method, path string, body any) []byte {
		t.Helper()
		st, b := call(t, cl, ts.URL, method, path, body, nil)
		if st != want {
			t.Fatalf("%s %s: %d %s", method, path, st, b)
		}
		return b
	}
	idOf := func(b []byte) string {
		t.Helper()
		var x struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(b, &x); err != nil || x.ID == "" {
			t.Fatalf("id: %s", b)
		}
		return x.ID
	}
	today := time.Now().In(time.FixedZone("IST", 5*3600+1800)).Format("2006-01-02")
	item := idOf(must(http.StatusCreated, "POST", base+"/inventory/items", map[string]any{
		"code": "T62ITEM", "name": "Synthetic item", "kind": "goods", "hsn": "8418", "unit": "NOS",
		"salePrice": "10.00", "purchasePrice": "6.00", "gstRate": "0", "reorderLevel": "0",
	}))
	sup := idOf(must(http.StatusCreated, "POST", base+"/purchase/suppliers", map[string]any{
		"code": "T62SUP", "name": "Synthetic supplier", "stateCode": "27",
	}))

	const irn1 = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	const irn2 = "BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB"
	bill := func(inv, irn, ewb string) map[string]any {
		return map[string]any{
			"branchId": branch, "supplierId": sup, "supplierInvoiceNo": inv, "supplierInvoiceDate": today,
			"billDate": today, "dueDate": today, "businessTypeId": typ.String(),
			"supplierIrn": irn, "supplierIrnDate": today, "supplierEwbNo": ewb, "supplierEwbDate": today,
			"lines": []map[string]any{{"itemId": item, "hsn": "8418", "unit": "NOS", "quantity": "1", "rate": "6", "gstRate": "0", "description": "Synthetic item"}},
		}
	}
	type evidence struct {
		ID              string `json:"id"`
		SupplierIRN     string `json:"supplierIrn"`
		SupplierIRNDate string `json:"supplierIrnDate"`
		SupplierEWBNo   string `json:"supplierEwbNo"`
		SupplierEWBDate string `json:"supplierEwbDate"`
		Version         int    `json:"version"`
	}
	get := func(id string) evidence {
		t.Helper()
		var v evidence
		if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/purchase/bills/"+id, nil), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}

	id1 := idOf(must(http.StatusCreated, "POST", base+"/purchase/bills", bill("T62SI1", strings.ToLower(irn1), "123456789012")))
	id2 := idOf(must(http.StatusCreated, "POST", base+"/purchase/bills", bill("T62SI2", irn2, "123456789013")))
	got1, got2 := get(id1), get(id2)
	if got1.SupplierIRN != irn1 || got1.SupplierEWBNo != "123456789012" || got1.SupplierIRNDate != today || got1.SupplierEWBDate != today {
		t.Fatalf("bill 1 reopen: %+v", got1)
	}
	if got2.SupplierIRN != irn2 || got2.SupplierEWBNo != "123456789013" {
		t.Fatalf("bill 2 reopen: %+v", got2)
	}
	if got1.SupplierIRN == got2.SupplierIRN || got1.ID == got2.ID {
		t.Fatal("evidence was not kept on the matching bill")
	}

	st, raw := call(t, cl, ts.URL, "POST", base+"/purchase/bills", bill("T62SI3", irn1, "123456789014"), nil)
	if st != http.StatusUnprocessableEntity || !strings.Contains(string(raw), "supplierIrn") {
		t.Fatalf("duplicate IRN: %d %s", st, raw)
	}
	st, raw = call(t, cl, ts.URL, "POST", base+"/purchase/bills", bill("T62SI4", irn2[:63]+"C", "123456789012"), nil)
	if st != http.StatusUnprocessableEntity || !strings.Contains(string(raw), "supplierEwbNo") {
		t.Fatalf("duplicate e-way bill: %d %s", st, raw)
	}
	st, raw = call(t, cl, ts.URL, "POST", base+"/purchase/bills", bill("T62SI5", "short", "12"), nil)
	if st != http.StatusUnprocessableEntity || !strings.Contains(string(raw), "supplierIrn") || !strings.Contains(string(raw), "supplierEwbNo") {
		t.Fatalf("bad evidence: %d %s", st, raw)
	}

	edit := func(id, inv, notes string, version int, extra map[string]any) map[string]any {
		body := map[string]any{
			"branchId": branch, "supplierId": sup, "supplierInvoiceNo": inv, "supplierInvoiceDate": today,
			"billDate": today, "dueDate": today, "businessTypeId": typ.String(), "notes": notes, "version": version,
			"lines": []map[string]any{{"itemId": item, "hsn": "8418", "unit": "NOS", "quantity": "1", "rate": "6", "gstRate": "0", "description": "Synthetic item"}},
		}
		for k, v := range extra {
			body[k] = v
		}
		return body
	}
	must(http.StatusOK, "PUT", base+"/purchase/bills/"+id2, edit(id2, "T62SI2", "Unrelated edit", got2.Version, nil))
	kept := get(id2)
	if kept.SupplierIRN != irn2 || kept.SupplierIRNDate != today || kept.SupplierEWBNo != "123456789013" || kept.SupplierEWBDate != today {
		t.Fatalf("omitted evidence was not kept: %+v", kept)
	}
	st, raw = call(t, cl, ts.URL, "PUT", base+"/purchase/bills/"+id2, edit(id2, "T62SI2", "Clear IRN only", kept.Version, map[string]any{
		"supplierIrn": "", "supplierEwbNo": "123456789013", "supplierEwbDate": today,
	}), nil)
	if st != http.StatusUnprocessableEntity || !strings.Contains(string(raw), "supplierIrn") {
		t.Fatalf("clear without date: %d %s", st, raw)
	}
	must(http.StatusOK, "PUT", base+"/purchase/bills/"+id2, edit(id2, "T62SI2", "Explicit clear", kept.Version, map[string]any{
		"supplierIrn": "", "supplierIrnDate": "", "supplierEwbNo": "", "supplierEwbDate": "",
	}))
	cleared := get(id2)
	if cleared.SupplierIRN != "" || cleared.SupplierIRNDate != "" || cleared.SupplierEWBNo != "" || cleared.SupplierEWBDate != "" {
		t.Fatalf("explicit clear: %+v", cleared)
	}

	must(http.StatusOK, "POST", base+"/purchase/bills/"+id1+"/approve", map[string]any{"version": got1.Version})
	after := get(id1)
	if after.SupplierIRN != irn1 || after.SupplierEWBNo != "123456789012" {
		t.Fatalf("approved reopen: %+v", after)
	}
	var approved struct {
		Number string `json:"number"`
	}
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/purchase/bills/"+id1, nil), &approved); err != nil || approved.Number == "" {
		t.Fatalf("approved number: %s", approved.Number)
	}
	st, raw = call(t, cl, ts.URL, "PUT", base+"/purchase/bills/"+id1, edit(id1, "T62SI1", "Locked", after.Version, map[string]any{
		"supplierIrn": irn1, "supplierIrnDate": today, "supplierEwbNo": "123456789012", "supplierEwbDate": today,
	}), nil)
	if st != http.StatusConflict || !strings.Contains(string(raw), "not_draft") {
		t.Fatalf("approved edit: %d %s", st, raw)
	}
	st, raw = call(t, cl, ts.URL, "POST", base+"/purchase/bills", bill("T62SI6", irn1, "123456789099"), nil)
	if st != http.StatusUnprocessableEntity || !strings.Contains(string(raw), approved.Number) {
		t.Fatalf("admin duplicate should name the visible bill: %d %s", st, raw)
	}

	loc2, branch2 := uuid.New(), uuid.New()
	run(`INSERT INTO locations (id, group_id, code, name) VALUES ($1, $2, 'T62C', 'T62C')`, loc2, g)
	run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address, gstin) VALUES ($1, $2, $3, 'T62C', 'T62C', 'branch', '{"line1":"2 Synthetic Road","city":"Mumbai","state":"Maharashtra","postalCode":"400001"}'::jsonb, $4)`,
		branch2, co, loc2, testGSTIN("27", 3))
	run(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) VALUES ($1, $2, $3)`, branch2, co, typ)
	hidden := bill("T62SI7", irn2, "123456789088")
	hidden["branchId"] = branch2
	hiddenID := idOf(must(http.StatusCreated, "POST", base+"/purchase/bills", hidden))
	hiddenGot := get(hiddenID)
	must(http.StatusOK, "POST", base+"/purchase/bills/"+hiddenID+"/approve", map[string]any{"version": hiddenGot.Version})
	var hiddenDoc struct {
		Number string `json:"number"`
	}
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/purchase/bills/"+hiddenID, nil), &hiddenDoc); err != nil || hiddenDoc.Number == "" {
		t.Fatal("hidden bill number")
	}

	role, user := uuid.New(), uuid.New()
	run(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, 'T62_BRANCH', 'Synthetic branch purchase')`, role, g)
	run(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, r.id, a.id FROM resources r, actions a
		 WHERE (r.code = 'purchase.bill' AND a.code = ANY('{VIEW,READ,CREATE,EDIT}'))
		    OR (r.code = 'purchase.supplier' AND a.code = ANY('{VIEW,READ}'))
		    OR (r.code = 'inventory.item' AND a.code = ANY('{VIEW,READ}'))`, role)
	run(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, 'clerk.t62@example.invalid', 'Synthetic clerk', $2)`, user, hash)
	run(`INSERT INTO role_assignments (id, user_id, role_id, branch_id) VALUES ($1, $2, $3, $4)`, uuid.New(), user, role, branch)
	jar2, _ := cookiejar.New(nil)
	clerk := &http.Client{Jar: jar2}
	if st, b := call(t, clerk, ts.URL, "POST", "/auth/login", map[string]string{"email": "clerk.t62@example.invalid", "password": password}, nil); st != 200 {
		t.Fatalf("clerk login: %d %s", st, b)
	}
	st, raw = call(t, clerk, ts.URL, "POST", base+"/purchase/bills", bill("T62SI8", irn2, "123456789077"), nil)
	if st != http.StatusUnprocessableEntity || !strings.Contains(string(raw), "another bill") || strings.Contains(string(raw), hiddenDoc.Number) {
		t.Fatalf("hidden duplicate identity: %d %s", st, raw)
	}
}
