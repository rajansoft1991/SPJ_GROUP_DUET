package csvimport

import "testing"

func TestDate(t *testing.T) {
	for in, want := range map[string]string{"01-12-2026": "2026-12-01", "1/2/2027": "2027-02-01", "2026-12-31": "2026-12-31"} {
		if got, ok := Date(in); !ok || got != want {
			t.Errorf("Date(%s) = %s", in, got)
		}
	}
	if _, ok := Date("31-31-2026"); ok {
		t.Error("bad date accepted")
	}
}

func TestStateAndYes(t *testing.T) {
	for in, want := range map[string]string{"20": "20", "Jharkhand": "20", "bihar": "10", "9": "09"} {
		if got, ok := State(in); !ok || got != want {
			t.Errorf("State(%s) = %s", in, got)
		}
	}
	if _, ok := State("Atlantis"); ok {
		t.Error("unknown state accepted")
	}
	if v, ok := Yes("Y"); !ok || !v {
		t.Error("Y")
	}
	if v, ok := Yes(""); !ok || v {
		t.Error("blank")
	}
	if _, ok := Yes("maybe"); ok {
		t.Error("maybe")
	}
}

func TestSameHeaderAndFieldErrors(t *testing.T) {
	g, errs := Read("Key,Branch,Rate\nA,HO,1\nA,BR,2\nA,,3\n", []string{"Key", "Branch", "Rate"})
	if len(errs) != 0 || len(g) != 1 {
		t.Fatalf("%v %v", g, errs)
	}
	if e := SameHeader(g[0], []string{"Branch"}); len(e) != 1 || e[0].Row != 3 {
		t.Fatalf("SameHeader = %+v", e)
	}
	e := FieldErrors(g[0], map[string]string{"lines.2.rate": "bad", "branchId": "no"}, map[string]string{"rate": "Rate", "branchId": "Branch"}, false)
	e = Sorted(e)
	if len(e) != 2 || e[0].Row != 2 || e[0].Column != "Branch" || e[1].Row != 4 || e[1].Column != "Rate" {
		t.Fatalf("FieldErrors = %+v", e)
	}
}
