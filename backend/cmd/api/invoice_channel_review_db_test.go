package main

import (
	"encoding/json"
	"net/http"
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
