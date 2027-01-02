//go:build commononly

package main

import (
	"context"
	"encoding/json"
	"testing"

	"spjerp/internal/ledger"
	"spjerp/internal/plugin"
)

// TestCommonOnlyBuild is the Duet D3 proof of a Common-only build (go test -tags commononly): on a
// clean database it carries no business module: no package registered, no module schema, no
// module row, permission or menu, no route and no journal source of one.
func TestCommonOnlyBuild(t *testing.T) {
	if n := len(plugin.All()); n != 0 {
		t.Fatalf("a Common-only build carries %d business modules", n)
	}
	if s := ledger.PluginSources(); len(s) != 0 {
		t.Fatalf("plug-in journal sources in a Common-only build: %v", s)
	}
	w := newBillingWorld(t)
	ctx := context.Background()
	var tables, rows int
	if err := w.pool.QueryRow(ctx, `SELECT count(*) FROM pg_tables WHERE schemaname = 'public' AND (tablename LIKE 'pump\_%' OR tablename LIKE 'yard\_%' OR tablename LIKE 'plugin\_%\_db\_version')`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if err := w.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM modules WHERE code IN ('pump', 'yard')) + (SELECT count(*) FROM resources WHERE code LIKE 'pump.%' OR code LIKE 'yard.%')`).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if tables != 0 || rows != 0 {
		t.Fatalf("Common-only database holds %d module tables and %d module rows", tables, rows)
	}
	if st, _ := w.call("GET", w.base+"/pump/setup?branch="+w.br.String(), nil); st != 404 {
		t.Fatalf("pump route in a Common-only build: %d", st)
	}
	var list []map[string]any
	if err := json.Unmarshal(w.must(200, "GET", w.base+"/business-modules", nil), &list); err != nil || len(list) != 0 {
		t.Fatalf("business modules in a Common-only build: %v %v", err, list)
	}
	if st, _ := w.call("POST", w.base+"/business-modules/pump/install", nil); st != 409 {
		t.Fatalf("install of a module the build does not carry: %d", st)
	}
	st, b := w.call("GET", "/me/navigation?companyId="+w.co.String(), nil)
	if st != 200 {
		t.Fatalf("navigation: %d %s", st, b)
	}
	for _, s := range []string{"pump.", "Fuel station"} {
		if contains(string(b), s) {
			t.Fatalf("navigation of a Common-only build names %q", s)
		}
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
