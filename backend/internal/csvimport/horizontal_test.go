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

func TestHorizontalRejectsPartialFile(t *testing.T) {
	cases := []struct {
		name, key string
		header    []string
		lines     []string
		valid     string
		malformed string
		noKey     string
		overLimit string
	}{
		{
			name: "invoice", key: "Invoice key",
			header: []string{"Branch code", "Customer code", "Invoice date"},
			lines:  []string{"Item code", "Quantity", "Rate"},
			valid:  "Invoice key,Branch code,Customer code,Invoice date,Item code 1,Quantity 1,Rate 1\nINV-1,HO,C1,2026-12-01,ITEM1,2,10\n",
			malformed: "Invoice key,Branch code,Customer code,Invoice date,Item code 1,Quantity 1,Rate 1\n" +
				"INV-1,HO,C1,2026-12-01,ITEM1,2,10\nINV-2,HO,C1,2026-12-01,\"ITEM2,1,5\n",
			noKey: "Invoice key,Branch code,Customer code,Invoice date,Item code 1,Quantity 1,Rate 1\n" +
				"INV-1,HO,C1,2026-12-01,ITEM1,2,10\n,,,,ITEM2,1,5\n",
			overLimit: "Invoice key,Branch code,Customer code,Invoice date,Item code 1,Quantity 1,Rate 1,Item code 21,Quantity 21,Rate 21\n" +
				"INV-1,HO,C1,2026-12-01,ITEM1,2,10,ITEMX,1,9\n",
		},
		{
			name: "bill", key: "Bill key",
			header: []string{"Branch code", "Supplier code", "Bill date"},
			lines:  []string{"Item code", "Quantity", "Rate"},
			valid:  "Bill key,Branch code,Supplier code,Bill date,Item code 1,Quantity 1,Rate 1\nB-1,HO,S1,2026-12-01,ITEM1,2,10\n",
			malformed: "Bill key,Branch code,Supplier code,Bill date,Item code 1,Quantity 1,Rate 1\n" +
				"B-1,HO,S1,2026-12-01,ITEM1,2,10\nB-2,HO,S1,2026-12-01,\"ITEM2,1,5\n",
			noKey: "Bill key,Branch code,Supplier code,Bill date,Item code 1,Quantity 1,Rate 1\n" +
				"B-1,HO,S1,2026-12-01,ITEM1,2,10\n,,,,ITEM2,1,5\n",
			overLimit: "Bill key,Branch code,Supplier code,Bill date,Item code 1,Quantity 1,Rate 1,Item code 21,Quantity 21,Rate 21\n" +
				"B-1,HO,S1,2026-12-01,ITEM1,2,10,ITEMX,1,9\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, errs := ExpandHorizontal(tc.valid, tc.key, tc.header, tc.lines)
			if len(errs) != 0 || !strings.Contains(got, tc.lines[0]) {
				t.Fatalf("valid file rejected: %q %v", got, errs)
			}
			for _, bad := range []struct {
				label, csv, want string
			}{
				{"malformed", tc.malformed, "cannot be read"},
				{"no key", tc.noKey, "key of its document"},
				{"over limit", tc.overLimit, "up to 20 lines"},
			} {
				got, errs := ExpandHorizontal(bad.csv, tc.key, tc.header, tc.lines)
				if got != "" || len(errs) == 0 {
					t.Fatalf("%s accepted: %q %v", bad.label, got, errs)
				}
				if !strings.Contains(errs[0].Message, bad.want) {
					t.Fatalf("%s message %q, want %q", bad.label, errs[0].Message, bad.want)
				}
			}
		})
	}
}
