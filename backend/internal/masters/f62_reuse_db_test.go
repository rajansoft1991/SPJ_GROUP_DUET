package masters_test

// F62 partial proof on the masters already built. A group product and its units
// are reused by two companies. Each company keeps its own item prices, branch
// quantities and saved document facts. Company items stay company-owned until
// MASTER-07 is approved.

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/db"
)

func TestF62Reuse(t *testing.T) {
	w := pmWorld(t)
	ctx := context.Background()
	x1 := w.branch(w.a1, w.gA, "FX21")
	y1 := w.branch(w.a1, w.gA, "FY21")
	z2 := w.branch(w.a2, w.gA, "FZ22")
	stock := w.role(w.gA, "F62STK",
		"master.product:VIEW", "inventory.item:VIEW", "inventory.item:CREATE", "inventory.item:EDIT",
		"inventory.stock_adjustment:VIEW", "inventory.stock_adjustment:CREATE", "inventory.stock_adjustment:APPROVE",
		"inventory.stock_ledger:VIEW", "inventory.cost:VIEW")
	w.grant("f62a1", stock, &w.a1, nil)
	w.grant("f62a2", stock, &w.a2, nil)

	id := w.approved(w.create("pmEditor", "/masters/products", cement()))
	units := "/masters/products/" + id + "/units"
	if st, out := w.call("pmEditor", http.MethodPost, w.a1, units, map[string]any{"unit": "TON", "quantity": "1000"}); st != http.StatusUnprocessableEntity || fieldOf(out, "unit") == "" {
		t.Fatalf("same-dimension conversion: %d %v", st, out)
	}
	if st, out := w.call("pmEditor", http.MethodPost, w.a1, units, map[string]any{"unit": "BAG", "quantity": "50"}); st != http.StatusCreated || out["quantity"] != "50" {
		t.Fatalf("BAG conversion: %d %v", st, out)
	}
	bag := outID(t, w, units)
	if st, out := w.call("pmViewer", http.MethodGet, w.a2, units, nil); st != http.StatusOK || len(unitsOf(out)) != 1 || unitsOf(out)[0]["quantity"] != "50" {
		t.Fatalf("A2 sees the group conversion: %d %v", st, out)
	}

	item := func(user string, company uuid.UUID, code, price string) string {
		t.Helper()
		st, out := w.call(user, http.MethodPost, company, "/inventory/items", map[string]any{
			"code": code, "name": "PPC Cement", "kind": "goods", "hsn": "2523", "unit": "KGS", "gstRate": "18", "salePrice": price})
		if st != http.StatusCreated {
			t.Fatalf("%s item: %d %v", user, st, out)
		}
		return out["id"].(string)
	}
	a1 := item("f62a1", w.a1, "F62A1", "400")
	a2 := item("f62a2", w.a2, "F62A2", "450")
	if st, out := w.call("linker", http.MethodPost, w.a1, "/masters/products/"+id+"/links", map[string]any{"itemId": a1}); st != http.StatusOK {
		t.Fatalf("link A1: %d %v", st, out)
	}
	if st, out := w.call("linker", http.MethodPost, w.a2, "/masters/products/"+id+"/links", map[string]any{"itemId": a2}); st != http.StatusOK {
		t.Fatalf("link A2: %d %v", st, out)
	}
	if n := w.count(`SELECT count(*) FROM items WHERE product_id = $1 AND company_id IN ($2, $3)`, id, w.a1, w.a2); n != 2 {
		t.Fatalf("linked items: %d", n)
	}
	if st, out := w.call("pmEditor", http.MethodPut, w.a1, units+"/"+bag, map[string]any{"quantity": "45", "version": 1}); st != http.StatusUnprocessableEntity || fieldOf(out, "quantity") == "" {
		t.Fatalf("locked conversion: %d %v", st, out)
	}

	adjust := func(user string, company, branch uuid.UUID, itemID, date, qty, rate string) string {
		t.Helper()
		st, out, _ := w.callAt(user, http.MethodPost, company, &branch, "/inventory/adjustments", map[string]any{
			"branchId": branch, "date": date, "reason": "opening",
			"lines": []map[string]any{{"itemId": itemID, "quantity": qty, "rate": rate}}})
		if st != http.StatusCreated {
			t.Fatalf("adjustment %s: %d %v", date, st, out)
		}
		doc := out["id"].(string)
		st, out, _ = w.callAt(user, http.MethodPost, company, &branch, "/inventory/adjustments/"+doc+"/approve", nil)
		if st != http.StatusOK {
			t.Fatalf("approve %s: %d %v", date, st, out)
		}
		return doc
	}
	docX := adjust("f62a1", w.a1, x1, a1, "2026-03-20", "10", "50")
	adjust("f62a1", w.a1, x1, a1, "2026-04-10", "4", "55")
	adjust("f62a1", w.a1, y1, a1, "2026-04-10", "7", "60")
	adjust("f62a2", w.a2, z2, a2, "2026-03-25", "3", "70")

	onHand := func(itemID string, branch uuid.UUID, asOf string) string {
		t.Helper()
		var qty string
		if err := w.pool.QueryRow(ctx, `SELECT COALESCE(trim_scale(sum(qty)), 0)::text FROM stock_moves
			WHERE item_id = $1 AND branch_id = $2 AND ($3 = '' OR move_date <= $3::date)`, itemID, branch, asOf).Scan(&qty); err != nil {
			t.Fatal(err)
		}
		return qty
	}
	if got := onHand(a1, x1, "2026-03-31"); got != "10" {
		t.Fatalf("X1 at year end: %s", got)
	}
	if got := onHand(a1, x1, ""); got != "14" {
		t.Fatalf("X1 now: %s", got)
	}
	if got := onHand(a1, y1, ""); got != "7" {
		t.Fatalf("Y1 now: %s", got)
	}
	if got := onHand(a2, z2, ""); got != "3" {
		t.Fatalf("Z2 now: %s", got)
	}
	st, stockOut := w.call("f62a1", http.MethodGet, w.a1, "/inventory/stock?q=F62A1", nil)
	if st != http.StatusOK {
		t.Fatalf("stock: %d %v", st, stockOut)
	}
	row := stockOut["items"].([]any)[0].(map[string]any)
	by := row["byBranch"].(map[string]any)
	if by[x1.String()] != "14.000" || by[y1.String()] != "7.000" || row["total"] != "21.000" {
		t.Fatalf("A1 branch quantities: %v", row)
	}

	inv := uuid.New()
	err := db.InCompanyTx(ctx, w.pool, w.users["groupEditor"], []uuid.UUID{w.a1}, nil, func(tx pgx.Tx) error {
		cust := uuid.New()
		var typ uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT business_type_id FROM company_business_types WHERE company_id = $1 AND is_primary`, w.a1).Scan(&typ); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO customers (id, company_id, code, name, state_code, address)
			VALUES ($1, $2, 'F62C', 'Synthetic F62 customer', '20', '{}')`, cust, w.a1); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_no, invoice_date, due_date,
				customer_id, customer, place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by, posted_by, posted_at)
			VALUES ($1, $2, $3, $4, 'F62/1', '2026-03-22', '2026-04-21', $5, '{"name":"Synthetic F62 customer"}', '20', 'intra',
				4000, 360, 360, 0, 0, 4720, 'posted', $6, $6, '2026-03-22')`,
			inv, w.a1, x1, typ, cust, w.users["groupEditor"]); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO sales_invoice_lines (invoice_id, line_no, company_id, item_id, description, hsn_code, quantity, unit, rate, taxable, gst_rate, cgst, sgst, igst, total)
			VALUES ($1, 1, $2, $3, 'PPC Cement', '2523', 10, 'KGS', 400, 4000, 18, 360, 360, 0, 4720)`, inv, w.a1, a1)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	if st, out := w.call("f62a1", http.MethodPut, w.a1, "/inventory/items/"+a1, map[string]any{
		"name": "PPC Cement", "kind": "goods", "hsn": "2523", "unit": "KGS", "gstRate": "18", "salePrice": "510"}); st >= 300 {
		t.Fatalf("A1 price: %d %v", st, out)
	}
	if st, out := w.call("f62a2", http.MethodPut, w.a2, "/inventory/items/"+a2, map[string]any{
		"name": "PPC Cement", "kind": "goods", "hsn": "2523", "unit": "KGS", "gstRate": "18", "salePrice": "480"}); st >= 300 {
		t.Fatalf("A2 price: %d %v", st, out)
	}
	var p1, p2 string
	if err := w.pool.QueryRow(ctx, `SELECT sale_price::text FROM items WHERE id = $1`, a1).Scan(&p1); err != nil {
		t.Fatal(err)
	}
	if err := w.pool.QueryRow(ctx, `SELECT sale_price::text FROM items WHERE id = $1`, a2).Scan(&p2); err != nil {
		t.Fatal(err)
	}
	if p1 != "510.00" || p2 != "480.00" {
		t.Fatalf("company prices: %s %s", p1, p2)
	}
	if got := onHand(a1, x1, "2026-03-31"); got != "10" {
		t.Fatalf("saved year-end quantity changed: %s", got)
	}
	if got := onHand(a1, x1, ""); got != "14" {
		t.Fatalf("saved quantity changed: %s", got)
	}
	var lineQty, lineRate string
	if err := w.pool.QueryRow(ctx, `SELECT trim_scale(qty)::text, rate::text FROM stock_doc_lines WHERE doc_id = $1`, docX).Scan(&lineQty, &lineRate); err != nil {
		t.Fatal(err)
	}
	if lineQty != "10" || lineRate != "50.00" {
		t.Fatalf("saved adjustment: %s %s", lineQty, lineRate)
	}
	var desc, qty, rate string
	if err := w.pool.QueryRow(ctx, `SELECT description, trim_scale(quantity)::text, rate::text FROM sales_invoice_lines WHERE invoice_id = $1`, inv).Scan(&desc, &qty, &rate); err != nil {
		t.Fatal(err)
	}
	if desc != "PPC Cement" || qty != "10" || rate != "400.00" {
		t.Fatalf("saved invoice: %s %s %s", desc, qty, rate)
	}

	svc := w.approved(w.create("pmEditor", "/masters/products", map[string]any{"code": "F62-SVC", "name": "Site survey", "kind": "service", "hsn": "9983", "gstRate": "18", "unit": "JOB"}))
	service := func(user string, company uuid.UUID, code, price string) string {
		t.Helper()
		st, out := w.call(user, http.MethodPost, company, "/inventory/items", map[string]any{
			"code": code, "name": "Site survey", "kind": "service", "hsn": "9983", "unit": "JOB", "gstRate": "18", "salePrice": price})
		if st != http.StatusCreated {
			t.Fatalf("%s service: %d %v", user, st, out)
		}
		return out["id"].(string)
	}
	s1 := service("f62a1", w.a1, "F62S1", "1500")
	s2 := service("f62a2", w.a2, "F62S2", "1800")
	if st, _ := w.call("linker", http.MethodPost, w.a1, "/masters/products/"+svc+"/links", map[string]any{"itemId": s1}); st != http.StatusOK {
		t.Fatalf("link service A1: %d", st)
	}
	if st, _ := w.call("linker", http.MethodPost, w.a2, "/masters/products/"+svc+"/links", map[string]any{"itemId": s2}); st != http.StatusOK {
		t.Fatalf("link service A2: %d", st)
	}
	if n := w.count(`SELECT count(*) FROM stock_moves WHERE item_id IN ($1, $2)`, s1, s2); n != 0 {
		t.Fatalf("service stock: %d", n)
	}
	if st, _ := w.call("pmOther", http.MethodGet, w.b1, "/masters/products/"+id+"/units", nil); st != http.StatusNotFound {
		t.Fatalf("group B units: %d", st)
	}
}

func outID(t *testing.T, w *world, units string) string {
	t.Helper()
	st, out := w.call("pmViewer", http.MethodGet, w.a1, units, nil)
	if st != http.StatusOK || len(unitsOf(out)) != 1 {
		t.Fatalf("units: %d %v", st, out)
	}
	return unitsOf(out)[0]["id"].(string)
}
