package sales

import (
	"strings"
	"testing"
)

func TestReadImport(t *testing.T) {
	head := strings.Join(importColumns, ",")
	groups, errs := readImport("\uFEFF" + head + "\nA,HO,C1,,2026-12-01,,,,,I1,,,2,,,,\nA,,,,,,,,,,,,,,,,\nA,,,,,,,,,,Labour,998719,1,NOS,100,0,18\nB,HO,C2,,01-12-2026,,,,,I2,,,1,,,,\n,HO,,,,,,,,,,,,,,,\n")
	if len(groups) != 2 || len(groups[0].rows) != 2 || len(groups[1].rows) != 1 {
		t.Fatalf("groups = %+v", groups)
	}
	if len(errs) != 1 || errs[0].Row != 6 || errs[0].Column != "Invoice key" {
		t.Fatalf("errs = %+v", errs)
	}
	if _, errs := readImport("Invoice key,Branch code\nA,HO\n"); len(errs) == 0 {
		t.Fatal("missing columns accepted")
	}
	for in, want := range map[string]string{"01-12-2026": "2026-12-01", "1/2/2027": "2027-02-01", "2026-12-31": "2026-12-31"} {
		if got, ok := parseImportDate(in); !ok || got != want {
			t.Errorf("parseImportDate(%s) = %s", in, got)
		}
	}
}
