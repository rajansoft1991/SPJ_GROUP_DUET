package masters_test

// PM-06 database tests: a separate master approver approves each group product. Real handlers,
// PostgreSQL with every migration applied (TEST_DATABASE_URL, skipped without it). Synthetic data only.

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/db"
)

func productByCode(t *testing.T, w *world, user, code string) map[string]any {
	t.Helper()
	_, out := w.call(user, http.MethodGet, w.a1, "/masters/products?status=all&q="+code, nil)
	for _, p := range products(out) {
		if p["code"] == code {
			return p
		}
	}
	t.Fatalf("no %s in %v", code, out)
	return nil
}

func version(p map[string]any) int { return int(p["version"].(float64)) }

// A new product waits for a master approver who did not submit it. It cannot be linked or used for
// a new item until approved. A change to its tax identity sends it back for approval; a rejected one
// is sent again after a fix.
func TestProductApproval(t *testing.T) {
	w := pmWorld(t)
	approver := w.role(w.gA, "PMAPPR", "master.product:VIEW", "master.product:APPROVE")
	w.user("approver", approver, "group")
	w.user("approverA1", approver, "company")
	both := w.role(w.gA, "PMBOTH", "master.product:VIEW", "master.product:CREATE", "master.product:EDIT", "master.product:APPROVE")
	w.user("makerChecker", both, "group")

	id := w.create("pmEditor", "/masters/products", cement())
	p := productByCode(t, w, "approver", "CEM-PPC")
	if p["approval"] != "pending" || p["submittedByYou"] != false {
		t.Fatalf("new product: %v", p)
	}
	if pe := productByCode(t, w, "pmEditor", "CEM-PPC"); pe["submittedByYou"] != true {
		t.Fatalf("maker sees: %v", pe)
	}
	if _, out := w.call("approver", http.MethodGet, w.a1, "/masters/products?approval=pending", nil); len(products(out)) != 1 || out["canApprove"] != true {
		t.Fatalf("pending filter: %v", out)
	}
	if _, out := w.call("pmEditor", http.MethodGet, w.a1, "/masters/products", nil); out["canApprove"] != false {
		t.Fatalf("editor canApprove: %v", out)
	}

	// Pending: no link, no item from it, not offered in the review list.
	itemID := uuid.New()
	ctx := context.Background()
	err := db.InCompanyTx(ctx, w.pool, w.users["groupEditor"], []uuid.UUID{w.a1}, nil, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO items (id, company_id, code, name, hsn_code, unit, gst_rate) VALUES ($1, $2, 'CEM1', 'PPC Cement', '2523', 'KGS', 18)`, itemID, w.a1)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if st, out := w.call("linker", http.MethodPost, w.a1, "/masters/products/"+id+"/links", map[string]any{"itemId": itemID}); st != http.StatusUnprocessableEntity || fieldOf(out, "productId") == "" {
		t.Fatalf("link pending: %d %v", st, out)
	}
	if st, out := w.call("itemsOnly", http.MethodPost, w.a1, "/inventory/items", map[string]any{"productId": id}); st != http.StatusUnprocessableEntity || fieldOf(out, "productId") == "" {
		t.Fatalf("item from pending: %d %v", st, out)
	}
	err = db.InCompanyTx(ctx, w.pool, w.users["groupEditor"], []uuid.UUID{w.a1}, nil, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE items SET product_id = $2 WHERE id = $1`, itemID, id)
		return err
	})
	if err == nil {
		t.Fatal("database linked a pending product")
	}

	// Rights: editor cannot approve; the approver's right at one company only is not enough; the
	// person who submitted cannot approve even with the right.
	for _, u := range []string{"pmEditor", "approverA1"} {
		if st, _ := w.call(u, http.MethodPost, w.a1, "/masters/products/"+id+"/approve", map[string]any{"version": version(p)}); st != http.StatusForbidden {
			t.Fatalf("%s approve: %d", u, st)
		}
	}
	mine := w.create("makerChecker", "/masters/products", map[string]any{"code": "SUGAR", "name": "Sugar", "kind": "goods", "hsn": "1701", "gstRate": "5", "unit": "KGS"})
	if st, _ := w.call("makerChecker", http.MethodPost, w.a1, "/masters/products/"+mine+"/approve", map[string]any{"version": 1}); st != http.StatusForbidden {
		t.Fatalf("own approve: %d", st)
	}
	if st, _ := w.call("approver", http.MethodPost, w.a1, "/masters/products/"+id+"/approve", map[string]any{"version": version(p) + 5}); st != http.StatusConflict {
		t.Fatalf("stale approve: %d", st)
	}

	// Reject needs a reason; the maker fixes and the product is pending again; then approved.
	if st, out := w.call("approver", http.MethodPost, w.a1, "/masters/products/"+id+"/reject", map[string]any{"reason": "x", "version": version(p)}); st != http.StatusUnprocessableEntity || fieldOf(out, "reason") == "" {
		t.Fatalf("reject without reason: %d %v", st, out)
	}
	st, out := w.call("approver", http.MethodPost, w.a1, "/masters/products/"+id+"/reject", map[string]any{"reason": "HSN should be 252329", "version": version(p)})
	if st != http.StatusOK || out["approval"] != "rejected" || out["rejectionReason"] != "HSN should be 252329" {
		t.Fatalf("reject: %d %v", st, out)
	}
	st, out = w.call("pmEditor", http.MethodPut, w.a1, "/masters/products/"+id, map[string]any{"hsn": "252329", "version": version(out)})
	if st != http.StatusOK || out["approval"] != "pending" || out["rejectionReason"] != nil {
		t.Fatalf("fix: %d %v", st, out)
	}
	st, out = w.call("approver", http.MethodPost, w.a1, "/masters/products/"+id+"/approve", map[string]any{"version": version(out)})
	if st != http.StatusOK || out["approval"] != "approved" || out["approvedBy"] == nil {
		t.Fatalf("approve: %d %v", st, out)
	}
	if st, _ := w.call("approver", http.MethodPost, w.a1, "/masters/products/"+id+"/approve", map[string]any{"version": version(out)}); st != http.StatusUnprocessableEntity {
		t.Fatalf("approve twice: %d", st)
	}

	// A classification change keeps it approved; a GST change sends it back (no item linked yet).
	pg := w.create("pgEditor", "/masters/product-groups", map[string]any{"code": "CEM", "name": "Cement"})
	st, out = w.call("pmEditor", http.MethodPut, w.a1, "/masters/products/"+id, map[string]any{"productGroupId": pg, "version": version(out)})
	if st != http.StatusOK || out["approval"] != "approved" {
		t.Fatalf("classification: %d %v", st, out)
	}
	st, out = w.call("pmEditor", http.MethodPut, w.a1, "/masters/products/"+id, map[string]any{"gstRate": "28", "version": version(out)})
	if st != http.StatusOK || out["approval"] != "pending" {
		t.Fatalf("GST change: %d %v", st, out)
	}
	st, out = w.call("approver", http.MethodPost, w.a1, "/masters/products/"+id+"/approve", map[string]any{"version": version(out)})
	if st != http.StatusOK {
		t.Fatalf("approve again: %d %v", st, out)
	}

	// Rejected, then sent again unchanged.
	st, out = w.call("approver", http.MethodPost, w.a1, "/masters/products/"+mine+"/reject", map[string]any{"reason": "Wrong unit", "version": 1})
	if st != http.StatusOK {
		t.Fatalf("reject sugar: %d %v", st, out)
	}
	if st, out := w.call("makerChecker", http.MethodPost, w.a1, "/masters/products/"+mine+"/submit", map[string]any{"version": version(out)}); st != http.StatusOK || out["approval"] != "pending" {
		t.Fatalf("submit again: %d %v", st, out)
	}

	_, out = w.call("pmViewer", http.MethodGet, w.a1, "/masters/products/"+id+"/history", nil)
	seen := map[string]int{}
	for _, h := range out["history"].([]any) {
		seen[h.(map[string]any)["action"].(string)]++
	}
	if seen["master.product_approved"] != 2 || seen["master.product_rejected"] != 1 {
		t.Fatalf("history: %v", seen)
	}
}
