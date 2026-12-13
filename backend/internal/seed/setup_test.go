package seed

import (
	"strings"
	"testing"

	"spjerp/internal/auth"
)

func TestSetupInput(t *testing.T) {
	ok := SetupInput{GroupCode: "spj", GroupName: "SPJ Group", CompanyCode: "spjt", LegalName: "SPJ Traders",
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
