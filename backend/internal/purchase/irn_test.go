package purchase

import "testing"

func TestT62SupplierIRNAndEWayBillParse(t *testing.T) {
	in := billInput{
		SupplierIRN:     "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		SupplierIRNDate: "2026-12-01",
		SupplierEWBNo:   "123456789012",
		SupplierEWBDate: "2026-12-01",
	}
	p, fields := in.parse()
	if len(fields) != 0 {
		// Other required bill fields are empty; only the evidence fields must pass.
		for _, key := range []string{"supplierIrn", "supplierIrnDate", "supplierEwbNo", "supplierEwbDate"} {
			if fields[key] != "" {
				t.Fatalf("%s: %s", key, fields[key])
			}
		}
	}
	if p.irn != "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA" || p.ewbNo != "123456789012" {
		t.Fatalf("parsed evidence irn=%q ewb=%q", p.irn, p.ewbNo)
	}

	bad := billInput{SupplierIRN: "short", SupplierEWBNo: "12"}
	_, fields = bad.parse()
	if fields["supplierIrn"] == "" || fields["supplierEwbNo"] == "" {
		t.Fatalf("bad evidence accepted: %v", fields)
	}
}
