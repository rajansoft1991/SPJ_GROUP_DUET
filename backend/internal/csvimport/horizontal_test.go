package csvimport

import (
	"strings"
	"testing"
)

// TestT36HorizontalVerticalSamePreview is T36: a vertical file and a horizontal file of the same
// invoices expand to the same document groups.
func TestT36HorizontalVerticalSamePreview(t *testing.T) {
	header := []string{"Branch code", "Customer code", "Invoice date"}
	lines := []string{"Item code", "Quantity", "Rate"}
	vertical := "Invoice key,Branch code,Customer code,Invoice date,Item code,Quantity,Rate\n" +
		"INV-1,HO,C1,2026-12-01,ITEM1,2,10\n" +
		"INV-1,,,,ITEM2,1,5\n"
	horizontal := "Invoice key,Branch code,Customer code,Invoice date,Item code 1,Quantity 1,Rate 1,Item code 2,Quantity 2,Rate 2\n" +
		"INV-1,HO,C1,2026-12-01,ITEM1,2,10,ITEM2,1,5\n"

	gotV, errV := ExpandHorizontal(vertical, "Invoice key", header, lines)
	if len(errV) != 0 || gotV != strings.TrimPrefix(vertical, "\uFEFF") {
		t.Fatalf("vertical changed: %q %v", gotV, errV)
	}
	gotH, errH := ExpandHorizontal(horizontal, "Invoice key", header, lines)
	if len(errH) != 0 {
		t.Fatalf("horizontal: %v", errH)
	}
	cols := append([]string{"Invoice key"}, header...)
	cols = append(cols, lines...)
	gv, ev := Read(gotV, cols)
	gh, eh := Read(gotH, cols)
	if len(ev) != 0 || len(eh) != 0 || len(gv) != 1 || len(gh) != 1 {
		t.Fatalf("groups vertical %v %v horizontal %v %v", gv, ev, gh, eh)
	}
	if len(gv[0].Rows) != 2 || len(gh[0].Rows) != 2 {
		t.Fatalf("rows vertical %d horizontal %d", len(gv[0].Rows), len(gh[0].Rows))
	}
	for i := range gv[0].Rows {
		for _, c := range cols {
			if gv[0].Rows[i].Fields[c] != gh[0].Rows[i].Fields[c] {
				t.Fatalf("row %d column %s: vertical %q horizontal %q", i, c, gv[0].Rows[i].Fields[c], gh[0].Rows[i].Fields[c])
			}
		}
	}
}
