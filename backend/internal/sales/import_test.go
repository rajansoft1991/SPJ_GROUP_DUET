package sales

import (
	"strings"
	"testing"
)

func TestReadImport(t *testing.T) {
	head := strings.Join(importColumns, ",")
	groups, errs := readImport("\uFEFF" + head + "\nA,HO,C1,,2026-12-01,,,,,I1,,,2,,,,\nA,,,,,,,,,,,,,,,,\nA,,,,,,,,,,Labour,998719,1,NOS,100,0,18\nB,HO,C2,,01-12-2026,,,,,I2,,,1,,,,\n,HO,,,,,,,,,,,,,,,\n")
	if len(groups) != 2 || len(groups[0].Rows) != 2 || len(groups[1].Rows) != 1 {
		t.Fatalf("groups = %+v", groups)
	}
	if len(errs) != 1 || errs[0].Row != 6 || errs[0].Column != "Invoice key" {
		t.Fatalf("errs = %+v", errs)
	}
	if _, errs := readImport("Invoice key,Branch code\nA,HO\n"); len(errs) == 0 {
		t.Fatal("missing columns accepted")
	}
}

func TestHorizontalInvoiceImportRejectsPartial(t *testing.T) {
	head := "Invoice key,Branch code,Customer code,Customer GSTIN,Invoice date,Due date,Place of supply,Reference,Notes,Item code 1,Description 1,HSN/SAC 1,Quantity 1,Unit 1,Rate 1,Discount % 1,GST % 1"
	valid := head + "\nINV-1,HO,C1,,2026-12-01,,,,,ITEM1,,,2,,10,,\n"
	groups, errs := readImport(valid)
	if len(errs) != 0 || len(groups) != 1 {
		t.Fatalf("valid horizontal invoice rejected: groups=%d errs=%v", len(groups), errs)
	}
	for _, bad := range []string{
		valid + "INV-2,HO,C1,,2026-12-01,,,,,\"ITEM2,,,1,,5,,\n",
		valid + ",,,,,,,,,ITEM2,,,1,,5,,\n",
		head + ",Item code 21,Description 21,HSN/SAC 21,Quantity 21,Unit 21,Rate 21,Discount % 21,GST % 21\n" +
			"INV-1,HO,C1,,2026-12-01,,,,,ITEM1,,,2,,10,,,ITEMX,,,1,,9,,\n",
	} {
		groups, errs := readImport(bad)
		if len(groups) != 0 || len(errs) == 0 {
			t.Fatalf("partial horizontal invoice accepted: groups=%d errs=%v csv=%q", len(groups), errs, bad)
		}
	}
}
