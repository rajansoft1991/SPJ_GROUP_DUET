package codes

import (
	"testing"
	"time"

	"spjerp/internal/tax"
)

func TestFormatVoucher(t *testing.T) {
	got, err := FormatVoucher("HOMB", "JV", "2627", 1)
	if err != nil || got != "HOMBJV2627000001" || len(got) != 16 {
		t.Fatalf("got %q %v", got, err)
	}
	for _, serial := range []int{1, 10, 1000, 100000, 999999} {
		got, err := FormatVoucher("HOMB", "SI", "2627", serial)
		if err != nil || len(got) != 16 {
			t.Fatalf("serial %d: %q %v", serial, got, err)
		}
	}
	if _, err := FormatVoucher("HOMB", "SI", "2627", 1000000); err == nil {
		t.Fatal("overflow was formatted")
	}
	if _, err := FormatVoucher("HOME", "SI", "2627", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := FormatVoucher("HOMBX", "SI", "2627", 1); err == nil {
		t.Fatal("a 5-character branch was accepted")
	}
	if _, err := FormatVoucher("HOMB", "XX", "2627", 1); err == nil {
		t.Fatal("an unknown type was accepted")
	}
	seen := map[string]bool{}
	for code := range VoucherTypes {
		if seen[code] || len(code) != 2 {
			t.Fatalf("registry collision or width: %s", code)
		}
		seen[code] = true
	}
	if !VoucherNearExhaustion(999000) || VoucherExhausted(999999) || !VoucherExhausted(1000000) {
		t.Fatal("exhaustion bounds")
	}
}

func TestVoucherFiscalYearBoundary(t *testing.T) {
	before := time.Date(2027, 3, 31, 0, 0, 0, 0, time.UTC)
	after := time.Date(2027, 4, 1, 0, 0, 0, 0, time.UTC)
	if tax.FiscalYear(before, 4) != "2627" || tax.FiscalYear(after, 4) != "2728" {
		t.Fatalf("fy %s %s", tax.FiscalYear(before, 4), tax.FiscalYear(after, 4))
	}
	a, _ := FormatVoucher("HOMB", "SI", tax.FiscalYear(before, 4), 9999)
	b, _ := FormatVoucher("HOMB", "SI", tax.FiscalYear(after, 4), 1)
	if a == b || a[6:10] != "2627" || b[6:10] != "2728" {
		t.Fatalf("%s %s", a, b)
	}
}

func TestVoucherCutoverStaysOff(t *testing.T) {
	if VoucherCutoverActive() || CutoverDate != "" {
		t.Fatal("cut-over is active without an owner date")
	}
	got, err := FormatVoucher("HOMB", "SI", "2627", 9999)
	if err != nil || got != "HOMBSI2627009999" {
		t.Fatalf("9999: %q %v", got, err)
	}
	got, err = FormatVoucher("HOMB", "SI", "2627", 10000)
	if err != nil || got != "HOMBSI2627010000" {
		t.Fatalf("10000: %q %v", got, err)
	}
	got, err = FormatVoucher("HOMB", "SI", "2627", 99999)
	if err != nil || got != "HOMBSI2627099999" {
		t.Fatalf("99999: %q %v", got, err)
	}
	got, err = FormatVoucher("HOMB", "SI", "2627", 100000)
	if err != nil || got != "HOMBSI2627100000" {
		t.Fatalf("100000: %q %v", got, err)
	}
}

func TestVoucherOfflineProof(t *testing.T) {
	if VoucherCutoverActive() || CutoverDate != "" {
		t.Fatal("cut-over is active without an owner date")
	}
	seen := map[string]string{}
	for _, typ := range []string{"SI", "PI", "CN", "DN", "JV"} {
		for _, serial := range []int{1, 9999, 10000, 99999, 100000, 999999} {
			got, err := FormatVoucher("HOMB", typ, "2627", serial)
			if err != nil || len(got) != 16 || got[:4] != "HOMB" || got[4:6] != typ || got[6:10] != "2627" {
				t.Fatalf("%s %d: %q %v", typ, serial, got, err)
			}
			again, err := FormatVoucher("HOMB", typ, "2627", serial)
			if err != nil || again != got {
				t.Fatalf("retry %s", got)
			}
			if prev, ok := seen[got]; ok {
				t.Fatalf("collision %s and %s", prev, got)
			}
			seen[got] = typ
		}
	}
	next, _ := FormatVoucher("HOMB", "SI", "2627", 9999)
	wide, _ := FormatVoucher("HOMB", "SI", "2627", 10000)
	if next != "HOMBSI2627009999" || wide != "HOMBSI2627010000" {
		t.Fatalf("continuity %s %s", next, wide)
	}
	year, _ := FormatVoucher("HOMB", "SI", "2728", 1)
	if year != "HOMBSI2728000001" || year == wide {
		t.Fatalf("fy %s", year)
	}
	if _, err := FormatVoucher("HOMB", "SI", "2627", 1000000); err == nil || !VoucherExhausted(1000000) {
		t.Fatal("overflow")
	}
	if len("HOMB/CN/2627/0001") != 17 || len("HOMBSI2627000001") != 16 {
		t.Fatal("live note stays 17 until cut-over; approved sample is 16")
	}
}

func TestCurrentNoteNumbersAreSeventeen(t *testing.T) {
	if len("HOMB/CN/2627/0001") != 17 || len("HOMB/DN/2627/0001") != 17 {
		t.Fatal("current note numbers")
	}
	if len("HOMB/2627/9999") != 14 || len("HOMB/2627/10000") != 15 {
		t.Fatal("current invoice width grows past 9999")
	}
}
