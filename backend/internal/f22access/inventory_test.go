package f22access

import "testing"

func TestCompareLineFlagsLostTypeReach(t *testing.T) {
	line := Line{
		User:      "type@example.invalid",
		Where:     "type GENERAL_TRADE/WHOLESALE/GOODS_TRADER",
		TodayOpen: []string{"COMA (all branches, all types)", "COMB (all branches, all types)"},
		Outcome:   Review,
		Proposed: []Grant{
			{Company: "COMA", Branches: Set{IDs: []string{"COMA/BRX1"}}, Types: Set{IDs: []string{"GENERAL_TRADE/WHOLESALE/GOODS_TRADER"}}},
			{Company: "COMB", Branches: Set{IDs: []string{"COMB/BRY1"}}, Types: Set{IDs: []string{"GENERAL_TRADE/WHOLESALE/GOODS_TRADER"}}},
		},
	}
	got := compareLine(line)
	if len(got.Lost) != 2 || len(got.Widened) != 0 {
		t.Fatalf("lost %v widened %v", got.Lost, got.Widened)
	}
	if !containsFlag(got.Flags, FlagReview) || !containsFlag(got.Flags, FlagLost) {
		t.Fatalf("flags %v", got.Flags)
	}
}

func TestCompareLineKeepsDirectCompanyReach(t *testing.T) {
	line := Line{
		User:      "company@example.invalid",
		Where:     "company COMA",
		TodayOpen: []string{"COMA (all branches, all types)"},
		Outcome:   Direct,
		Proposed:  []Grant{{Company: "COMA", Branches: Set{All: true}, Types: Set{All: true}}},
	}
	got := compareLine(line)
	if len(got.Lost) != 0 || len(got.Widened) != 0 || !containsFlag(got.Flags, FlagSame) {
		t.Fatalf("%+v", got)
	}
}

func containsFlag(flags []string, want string) bool {
	for _, f := range flags {
		if f == want {
			return true
		}
	}
	return false
}
