package seed

import (
	"strings"
	"testing"

	"spjerp/internal/auth"
)

func TestSetupInput(t *testing.T) {
	ok := SetupInput{GroupCode: "spjg", GroupName: "SPJ Group", CompanyCode: "spjt", LegalName: "SPJ Traders",
		State: "jharkhand", GSTIN: "20abcde1234f1z5", Types: []string{" wholesale ", ""},
		AdminEmail: "Owner@Example.com", AdminName: "Rajan"}
	in, err := normaliseSetup(ok)
	if err != nil {
		t.Fatal(err)
	}
	if in.State != "Jharkhand" || in.CompanyCode != "SPJT" || in.ShortName != "SPJ Traders" ||
		len(in.Types) != 1 || in.Types[0] != "WHOLESALE" || in.GSTIN != "20ABCDE1234F1Z5" {
		t.Fatalf("not normalised: %+v", in)
	}

	bad := ok
	bad.State, bad.GSTIN = "Bihar", "20ABCDE1234F1Z5"
	if _, err := normaliseSetup(bad); err == nil || !strings.Contains(err.Error(), "starts with 10") {
		t.Fatalf("GSTIN of another state accepted: %v", err)
	}
	bad = ok
	bad.State = "Nowhere"
	if _, err := normaliseSetup(bad); err == nil {
		t.Fatal("unknown state accepted")
	}

	// CODE-LOCK-01: setup codes follow the same rules as the screens.
	for _, c := range []struct{ group, company, ho string }{
		{"SPJ", "SPJT", ""}, {"SPJGX", "SPJT", ""}, {"1SPJ", "SPJT", ""},
		{"SPJG", "SPJ", ""}, {"SPJG", "SPJTX", ""}, {"SPJG", "SP-T", ""},
	} {
		bad = ok
		bad.GroupCode, bad.CompanyCode = c.group, c.company
		if _, err := normaliseSetup(bad); err == nil {
			t.Fatalf("codes %+v accepted", c)
		}
	}
	ho := ok
	ho.HeadOffice = true
	if _, err := normaliseSetup(ho); err == nil {
		t.Fatal("head office without a code accepted")
	}
	ho.HeadOfficeCode = "ho"
	if _, err := normaliseSetup(ho); err == nil {
		t.Fatal("2-character head office code accepted")
	}
	ho.HeadOfficeCode = " ho01 "
	got, err := normaliseSetup(ho)
	if err != nil || got.HeadOfficeCode != "HO01" {
		t.Fatalf("head office code: %q %v", got.HeadOfficeCode, err)
	}
	noHO := ok
	noHO.HeadOfficeCode = "HO01"
	if _, err := normaliseSetup(noHO); err == nil {
		t.Fatal("head office code without a head office accepted")
	}
}

func TestTempPassword(t *testing.T) {
	for range 50 {
		pw, err := tempPassword("owner@example.com")
		if err != nil {
			t.Fatal(err)
		}
		if p := auth.PolicyProblems(pw, "owner@example.com"); len(p) > 0 {
			t.Fatalf("%q breaks the policy: %v", pw, p)
		}
	}
}
