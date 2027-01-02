package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
)

// TestInvoiceAndChannelReviewFix posts the invoice body the form now sends, against the real
// handler, and checks channel secrets stay bound to the saved endpoint. Synthetic data only.
func TestInvoiceAndChannelReviewFix(t *testing.T) {
	w := newBillingWorld(t)
	body := map[string]any{
		"branchId": w.br.String(), "customerId": w.cust, "invoiceDate": w.day, "dueDate": w.day,
		"placeOfSupply": "27", "reference": "", "notes": "", "version": 0,
		"lines": []map[string]any{{
			"itemId": w.item, "description": "Synthetic goods", "hsn": "8418", "unit": "NOS",
			"quantity": "150", "rate": "10", "discountPct": "0", "gstRate": "0",
		}},
	}
	bad := map[string]any{}
	for k, v := range body {
		bad[k] = v
	}
	bad["lineDraft"] = nil
	if st, b := w.call("POST", w.base+"/sales/invoices", bad); st != http.StatusBadRequest || !strings.Contains(string(b), "bad_request") {
		t.Fatalf("lineDraft null was accepted: %d %s", st, b)
	}

	created := w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", body)
	id := w.field(created, "id")
	var draft struct {
		Version int
		Total   string
		Lines   []struct{ GSTRate string }
	}
	raw := w.must(http.StatusOK, "GET", w.base+"/sales/invoices/"+id, nil)
	if err := json.Unmarshal(raw, &draft); err != nil {
		t.Fatal(err)
	}
	if len(draft.Lines) != 1 || draft.Lines[0].GSTRate != "18.00" && draft.Lines[0].GSTRate != "18" {
		t.Fatalf("item GST was not kept: %s", raw)
	}
	if draft.Total != "1770.00" {
		t.Fatalf("draft total %s, want 1770.00 from 150 at 10 plus 18%%", draft.Total)
	}

	body["version"] = draft.Version
	body["lineDraft"] = nil
	if st, b := w.call("PUT", w.base+"/sales/invoices/"+id, body); st != http.StatusBadRequest {
		t.Fatalf("PUT lineDraft null was accepted: %d %s", st, b)
	}
	delete(body, "lineDraft")
	w.must(http.StatusOK, "PUT", w.base+"/sales/invoices/"+id, body)
	adj := w.field(w.must(http.StatusCreated, "POST", w.base+"/inventory/adjustments", map[string]any{
		"branchId": w.br.String(), "date": w.day, "reason": "opening",
		"lines": []map[string]any{{"itemId": w.item, "quantity": "150", "rate": "6"}},
	}), "id")
	var adjVer struct{ Version int }
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/inventory/adjustments/"+adj, nil), &adjVer); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusOK, "POST", w.base+"/inventory/adjustments/"+adj+"/approve", map[string]any{"version": adjVer.Version})
	approved := w.must(http.StatusOK, "POST", w.base+"/sales/invoices/"+id+"/approve", map[string]any{})
	var posted struct{ Total string }
	again := w.must(http.StatusOK, "GET", w.base+"/sales/invoices/"+id, nil)
	if err := json.Unmarshal(again, &posted); err != nil {
		t.Fatal(err)
	}
	if posted.Total != "1770.00" {
		t.Fatalf("approved total %s, reviewed 1770.00; approve said %s", posted.Total, approved)
	}
	var printed struct {
		Invoice struct{ Total string }
	}
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/invoices/"+id+"/print", nil), &printed); err != nil {
		t.Fatal(err)
	}
	if printed.Invoice.Total != "1770.00" {
		t.Fatalf("print total %s, reviewed 1770.00", printed.Invoice.Total)
	}
	var moved, journal string
	if err := w.pool.QueryRow(context.Background(), `SELECT coalesce(sum(qty), 0)::text FROM stock_moves WHERE doc_id = $1`, id).Scan(&moved); err != nil {
		t.Fatal(err)
	}
	if moved != "-150.000" && moved != "-150" {
		t.Fatalf("stock moved %s, want -150", moved)
	}
	if err := w.pool.QueryRow(context.Background(), `SELECT coalesce(sum(l.debit), 0)::text FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id WHERE e.source_id = $1`, id).Scan(&journal); err != nil {
		t.Fatal(err)
	}
	if journal == "0" || journal == "0.00" {
		t.Fatal("approved invoice posted no journal")
	}
	postFrontendBodies(t, w)

	w.must(http.StatusNoContent, "PUT", w.base+"/admin/channels/email", map[string]any{
		"enabled": true, "host": "smtp.example.test", "port": 587, "user": "billing", "from": "billing@example.test", "password": "smtp-secret",
	})
	if st, b := w.call("PUT", w.base+"/admin/channels/email", map[string]any{
		"enabled": false, "host": "smtp.other.test", "port": 587, "user": "billing", "from": "billing@example.test", "password": "",
	}); st != http.StatusUnprocessableEntity || strings.Contains(string(b), "smtp-secret") {
		t.Fatalf("changed SMTP host kept the old secret or leaked it: %d %s", st, b)
	}
	w.must(http.StatusNoContent, "PUT", w.base+"/admin/channels/email", map[string]any{
		"enabled": true, "host": "smtp.example.test", "port": 587, "user": "billing", "from": "billing@example.test", "password": "",
	})

	var wg sync.WaitGroup
	errs := make(chan string, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		st, b := w.call("PUT", w.base+"/admin/channels/email", map[string]any{
			"enabled": true, "host": "smtp.example.test", "port": 587, "user": "billing", "from": "billing@example.test", "password": "",
		})
		if st != http.StatusNoContent {
			errs <- string(b)
		}
	}()
	go func() {
		defer wg.Done()
		st, b := w.call("PUT", w.base+"/admin/channels/sms", map[string]any{
			"enabled": true, "provider": "Example", "sender": "SPJGRP", "apiUrl": "https://sms.example.test/send", "apiKey": "sms-secret",
		})
		if st != http.StatusNoContent {
			errs <- string(b)
		}
	}()
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Fatal(e)
	}
	got := w.must(http.StatusOK, "GET", w.base+"/admin/channels", nil)
	if strings.Contains(string(got), "smtp-secret") || strings.Contains(string(got), "sms-secret") {
		t.Fatal("channel response exposed a secret")
	}
	var channels struct {
		Email struct {
			Host        string
			PasswordSet bool
		}
		SMS struct {
			APIURL    string
			APIKeySet bool
		}
	}
	if err := json.Unmarshal(got, &channels); err != nil {
		t.Fatal(err)
	}
	if channels.Email.Host != "smtp.example.test" || !channels.Email.PasswordSet || channels.SMS.APIURL != "https://sms.example.test/send" || !channels.SMS.APIKeySet {
		t.Fatalf("simultaneous save lost a channel: %s", got)
	}
}

func postFrontendBodies(t *testing.T, w *billingWorld) {
	t.Helper()
	for _, path := range []string{"/tmp/invoice-form-card-post.json", "/tmp/invoice-form-rows-post.json"} {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatal(err)
		}
		if _, ok := body["lineDraft"]; ok {
			t.Fatalf("%s still contains lineDraft", path)
		}
		body["branchId"] = w.br.String()
		body["businessTypeId"] = nil
		body["customerId"] = w.cust
		body["invoiceDate"] = w.day
		body["dueDate"] = w.day
		body["placeOfSupply"] = "27"
		lines, _ := body["lines"].([]any)
		for _, line := range lines {
			row, _ := line.(map[string]any)
			row["itemId"] = w.item
			row["description"] = "Synthetic goods"
			row["hsn"] = "8418"
			row["unit"] = "NOS"
			row["godownId"] = nil
			row["manufacturerId"] = nil
			row["packId"] = nil
		}
		created := w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", body)
		id := w.field(created, "id")
		var draft struct {
			Version int
			Total   string
		}
		if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/invoices/"+id, nil), &draft); err != nil {
			t.Fatal(err)
		}
		body["version"] = draft.Version
		w.must(http.StatusOK, "PUT", w.base+"/sales/invoices/"+id, body)
	}
}

func TestInvoiceReviewTotals(t *testing.T) {
	w := newBillingWorld(t)
	line := func(qty, rate, disc, gst string) map[string]any {
		return map[string]any{"itemId": w.item, "description": "Synthetic goods", "hsn": "8418", "unit": "NOS", "quantity": qty, "rate": rate, "discountPct": disc, "gstRate": gst}
	}
	save := func(place string, lines ...map[string]any) (string, string) {
		t.Helper()
		created := w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", map[string]any{
			"branchId": w.br.String(), "customerId": w.cust, "invoiceDate": w.day, "dueDate": w.day,
			"placeOfSupply": place, "lines": lines,
		})
		id := w.field(created, "id")
		var draft struct{ Total string }
		if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/invoices/"+id, nil), &draft); err != nil {
			t.Fatal(err)
		}
		return id, draft.Total
	}
	if _, total := save("27", line("150", "10", "10", "0"), line("10", "10", "0", "0")); total != "1711.00" {
		t.Fatalf("discounted multi-line total %s, want 1711.00", total)
	}
	other := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/customers", map[string]any{
		"code": "DICU2", "name": "Synthetic interstate customer", "stateCode": "20",
		"address": map[string]string{"line1": "3 Synthetic Road", "city": "Ranchi", "postalCode": "834001"}, "creditDays": 0,
	}), "id")
	created := w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", map[string]any{
		"branchId": w.br.String(), "customerId": other, "invoiceDate": w.day, "dueDate": w.day,
		"placeOfSupply": "20", "lines": []map[string]any{line("150", "10", "0", "0")},
	})
	var inter struct {
		Total      string
		SupplyType string
		Lines      []struct{ IGST, CGST string }
	}
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/invoices/"+w.field(created, "id"), nil), &inter); err != nil {
		t.Fatal(err)
	}
	if inter.Total != "1770.00" || inter.SupplyType != "inter" || len(inter.Lines) != 1 || inter.Lines[0].CGST != "0.00" && inter.Lines[0].CGST != "0" {
		t.Fatalf("interstate total did not keep item GST: %+v", inter)
	}
	w.must(http.StatusNoContent, "PUT", w.base+"/inventory/items/"+w.item, map[string]any{
		"name": "Synthetic goods", "kind": "goods", "hsn": "8418", "unit": "NOS",
		"salePrice": "100", "purchasePrice": "60", "gstRate": "12", "reorderLevel": "0",
	})
	if _, total := save("27", line("150", "10", "0", "18")); total != "1680.00" {
		t.Fatalf("changed item GST total %s, want 1680.00", total)
	}

	adj := w.field(w.must(http.StatusCreated, "POST", w.base+"/inventory/adjustments", map[string]any{
		"branchId": w.br.String(), "date": w.day, "reason": "opening",
		"lines": []map[string]any{{"itemId": w.item, "quantity": "5", "rate": "6"}},
	}), "id")
	var adjVer struct{ Version int }
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/inventory/adjustments/"+adj, nil), &adjVer); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusOK, "POST", w.base+"/inventory/adjustments/"+adj+"/approve", map[string]any{"version": adjVer.Version})
	ch := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/delivery-challans", map[string]any{
		"branchId": w.br.String(), "customerId": w.cust, "challanDate": w.day,
		"lines": []map[string]any{{"itemId": w.item, "quantity": "2"}},
	}), "id")
	var chVer struct{ Version int }
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/delivery-challans/"+ch, nil), &chVer); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusOK, "POST", w.base+"/sales/delivery-challans/"+ch+"/approve", map[string]any{"version": chVer.Version})
	bill := map[string]any{
		"branchId": w.br.String(), "customerId": w.cust, "invoiceDate": w.day, "dueDate": w.day,
		"placeOfSupply": "27", "challanId": ch,
		"lines": []map[string]any{{"itemId": w.item, "description": "Synthetic goods", "hsn": "8418", "unit": "NOS", "quantity": "2", "rate": "10", "discountPct": "0", "gstRate": "12", "challanLineNo": 1}},
	}
	bad := map[string]any{}
	for k, v := range bill {
		bad[k] = v
	}
	bad["lineDraft"] = nil
	if st, b := w.call("POST", w.base+"/sales/invoices", bad); st != http.StatusBadRequest {
		t.Fatalf("challan invoice accepted lineDraft: %d %s", st, b)
	}
	id := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", bill), "id")
	var billed struct {
		Version int
		Total   string
	}
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/invoices/"+id, nil), &billed); err != nil {
		t.Fatal(err)
	}
	if billed.Total != "22.00" {
		t.Fatalf("challan bill total %s, want 22.00 after round off from 22.40", billed.Total)
	}
	bill["version"] = billed.Version
	bill["lineDraft"] = nil
	if st, b := w.call("PUT", w.base+"/sales/invoices/"+id, bill); st != http.StatusBadRequest {
		t.Fatalf("challan invoice PUT accepted lineDraft: %d %s", st, b)
	}
}
