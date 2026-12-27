package purchase

import "testing"

func TestHorizontalBillImportRejectsPartial(t *testing.T) {
	head := "Bill key,Branch code,Supplier code,Supplier GSTIN,Supplier invoice no,Supplier invoice date,Bill date,Due date,Place of supply,Reverse charge,Reference,Notes,Item code 1,Description 1,HSN/SAC 1,Quantity 1,Unit 1,Rate 1,Discount % 1,GST % 1"
	valid := head + "\nB-1,HO,S1,,SI-1,2026-12-01,,,,N,,,ITEM1,,,2,,10,,\n"
	groups, errs := readBillImport(valid)
	if len(errs) != 0 || len(groups) != 1 {
		t.Fatalf("valid horizontal bill rejected: groups=%d errs=%v", len(groups), errs)
	}
	for _, bad := range []string{
		valid + "B-2,HO,S1,,SI-2,2026-12-01,,,,N,,,,\"ITEM2,,,1,,5,,\n",
		valid + ",,,,,,,,,,,,ITEM2,,,1,,5,,\n",
		head + ",Item code 21,Description 21,HSN/SAC 21,Quantity 21,Unit 21,Rate 21,Discount % 21,GST % 21\n" +
			"B-1,HO,S1,,SI-1,2026-12-01,,,,N,,,ITEM1,,,2,,10,,,ITEMX,,,1,,9,,\n",
	} {
		groups, errs := readBillImport(bad)
		if len(groups) != 0 || len(errs) == 0 {
			t.Fatalf("partial horizontal bill accepted: groups=%d errs=%v csv=%q", len(groups), errs, bad)
		}
	}
}
