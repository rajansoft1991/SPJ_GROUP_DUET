package seed

import (
	"testing"

	"spjerp/internal/codes"
)

// CODE-LOCK-01: every code in the standard catalogue that setup and the demo add meets the
// new-code rule for its level, so the database's insert check never refuses a fresh install.
func TestCatalogueCodesConform(t *testing.T) {
	for _, c := range categories {
		if !codes.Conforms(codes.Category, c.code) {
			t.Errorf("category %q", c.code)
		}
		for _, s := range c.subs {
			if !codes.Conforms(codes.SubCategory, s.code) {
				t.Errorf("sub-category %q", s.code)
			}
			for _, ty := range s.types {
				if !codes.Conforms(codes.Type, ty.code) {
					t.Errorf("type %q", ty.code)
				}
			}
		}
	}
	for old, code := range demoBranchCode {
		if !codes.Conforms(codes.Branch, code) {
			t.Errorf("demo branch %s -> %q", old, code)
		}
	}
	if !codes.Conforms(codes.Group, demoGroupCode) {
		t.Errorf("demo group %q", demoGroupCode)
	}
}
