package listcols

import (
	"strings"
	"testing"
)

func TestText(t *testing.T) {
	if got := Text([]UnitQty{{"BAG", "10.000"}, {"KG", "5.500"}}); got != "10.000 BAG; 5.500 KG" {
		t.Fatalf("got %q", got)
	}
	if Text(nil) != "" {
		t.Fatal("no lines must stay empty, not 0")
	}
	sql := QtyByUnit("sales_invoice_lines l", "invoice_id", "i", "l.quantity", "l.unit")
	if !strings.Contains(sql, "l.invoice_id = i.id") || !strings.Contains(sql, "GROUP BY 1") {
		t.Fatal(sql)
	}
}
