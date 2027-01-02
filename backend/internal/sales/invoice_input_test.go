package sales

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestInvoiceInputRejectsLineDraft(t *testing.T) {
	raw := `{"branchId":"11111111-1111-1111-1111-111111111111","customerId":"22222222-2222-2222-2222-222222222222","invoiceDate":"2027-01-02","dueDate":"2027-01-02","placeOfSupply":"20","lines":[],"lineDraft":null}`
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	var in invoiceInput
	if err := dec.Decode(&in); err == nil {
		t.Fatal("lineDraft must stay an unknown field")
	}
	ok := `{"branchId":"11111111-1111-1111-1111-111111111111","customerId":"22222222-2222-2222-2222-222222222222","invoiceDate":"2027-01-02","dueDate":"2027-01-02","placeOfSupply":"20","reference":"","notes":"","version":0,"lines":[]}`
	dec = json.NewDecoder(strings.NewReader(ok))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		t.Fatal(err)
	}
}
