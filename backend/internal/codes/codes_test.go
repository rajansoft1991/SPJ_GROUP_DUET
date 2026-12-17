package codes

import "testing"

func TestCheck(t *testing.T) {
	for _, c := range []struct {
		l        Level
		in, want string
		ok       bool
	}{
		{Company, "ABCD", "ABCD", true}, {Company, "ab12", "AB12", true}, {Company, "0001", "0001", true},
		{Company, "1234", "1234", true}, {Company, "  co01 ", "CO01", true},
		{Company, "ABC", "", false}, {Company, "ABCDE", "", false}, {Company, "", "", false}, {Company, "AB C", "", false},
		{Company, "AB-1", "", false}, {Company, "AB_1", "", false}, {Company, "ÄBCD", "", false}, {Company, "AB\t1", "", false},
		{Branch, "br01", "BR01", true}, {Branch, "0001", "0001", true}, {Branch, "BR0", "", false}, {Branch, "BR011", "", false},
		{Group, "GRP1", "GRP1", true}, {Group, "grp_", "GRP_", true}, {Group, "GRP", "", false}, {Group, "GRP12", "", false},
		{Group, "1GRP", "", false}, {Group, "GR-1", "", false},
		{Category, "TRADE", "TRADE", true}, {Category, "fixed_pump", "FIXED_PUMP", true}, {Category, "PETROLEUM", "PETROLEUM", true},
		{Category, "TRAD", "", false}, {Category, "A23456789012345678901234567890", "A23456789012345678901234567890", true},
		{Category, "A234567890123456789012345678901", "", false}, {SubCategory, "1TRADE", "", false}, {Type, "TRA DE", "", false},
		{Type, "TRA-DE", "", false}, {Type, "_TRADE", "", false},
	} {
		got, msg := Check(c.l, c.in)
		if (msg == "") != c.ok || got != c.want {
			t.Errorf("Check(%s, %q) = %q, %q; want %q ok=%v", c.l, c.in, got, msg, c.want, c.ok)
		}
	}
}

func TestConformsAndSame(t *testing.T) {
	if Conforms(Company, "SPJ") || !Conforms(Company, "SPJT") || Conforms(Branch, "HO") || !Conforms(Category, "TRADING") || Conforms(Category, "TRAD") {
		t.Fatal("Conforms is wrong")
	}
	s := func(v string) *string { return &v }
	if !Same(s("ab "), "ab ") || !Same(nil, "HO") || !Same(s(" ho "), "HO") || Same(s(""), "HO") || Same(s("HOX"), "HO") {
		t.Fatal("Same is wrong")
	}
}
