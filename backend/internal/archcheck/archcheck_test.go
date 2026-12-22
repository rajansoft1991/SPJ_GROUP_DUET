package archcheck

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the generated part of docs/MODULES.md")

const (
	repoRoot   = "../../.."
	modulesDoc = "../../../docs/MODULES.md"
	beginMark  = "<!-- archcheck:diagram:begin -->"
	endMark    = "<!-- archcheck:diagram:end -->"
)

// TestRepositoryBoundaries is the CI check: the code must match ownership.json exactly.
func TestRepositoryBoundaries(t *testing.T) {
	o, err := LoadOwnership("ownership.json")
	if err != nil {
		t.Fatal(err)
	}
	f, err := Scan(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Packages) < 30 || len(f.Tables) < 80 || len(f.FrontendAreas) < 100 {
		t.Fatalf("scan looks incomplete: %d packages, %d tables, %d frontend files", len(f.Packages), len(f.Tables), len(f.FrontendAreas))
	}
	for _, v := range Check(o, f) {
		t.Errorf("%s", v)
	}
	t.Logf("checked %d packages, %d tables, %d frontend files, %d calls, %d read pairs, %d write exceptions, %d dynamic write targets",
		len(f.Packages), len(f.Tables), len(f.FrontendAreas), len(o.Calls), len(o.Reads), len(o.WriteExceptions), len(o.DynamicWriters))
}

// TestModulesDocDiagram keeps the published diagram equal to ownership.json.
func TestModulesDocDiagram(t *testing.T) {
	o, err := LoadOwnership("ownership.json")
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(modulesDoc)
	if err != nil {
		t.Fatal(err)
	}
	doc := strings.ReplaceAll(string(b), "\r\n", "\n")
	i, j := strings.Index(doc, beginMark), strings.Index(doc, endMark)
	if i < 0 || j < i {
		t.Fatalf("%s has no diagram markers", modulesDoc)
	}
	want := beginMark + "\n" + Generated(o) + endMark
	got := doc[i : j+len(endMark)]
	if got == want {
		return
	}
	if *update {
		if err := os.WriteFile(modulesDoc, []byte(doc[:i]+want+doc[j+len(endMark):]), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	t.Fatalf("the diagram in %s is out of date; run go test ./internal/archcheck/ -run TestModulesDocDiagram -update", modulesDoc)
}

// small is a synthetic project: two business modules on a shared engine and a platform.
func small() (Ownership, Facts) {
	o := Ownership{
		Modules: []Module{
			{ID: "platform", Layer: 0}, {ID: "engine", Layer: 1},
			{ID: "sales", Layer: 2}, {ID: "purchase", Layer: 2}, {ID: "app", Layer: 3},
		},
		Packages: map[string]string{"internal/db": "platform", "internal/ledger": "engine",
			"internal/sales": "sales", "internal/purchase": "purchase", "cmd/api": "app"},
		Tables:   map[string]string{"journals": "engine", "invoices": "sales", "bills": "purchase"},
		Frontend: map[string]string{"app": "app", "lib/sales.ts": "sales"},
		Calls: []Edge{{From: "engine", To: "platform"}, {From: "sales", To: "engine"}, {From: "sales", To: "platform"},
			{From: "purchase", To: "engine"}, {From: "app", To: "sales"}, {From: "app", To: "purchase"}},
		Reads:           []Edge{{From: "engine", To: "sales", Tables: []string{"invoices"}}},
		WriteExceptions: []WriteException{{Package: "internal/purchase", Table: "journals", Reason: "manual journals"}},
	}
	f := Facts{
		Packages: []string{"cmd/api", "internal/db", "internal/ledger", "internal/purchase", "internal/sales"},
		Imports: map[string][]string{"internal/ledger": {"internal/db"}, "internal/sales": {"internal/ledger", "internal/db"},
			"internal/purchase": {"internal/ledger"}, "cmd/api": {"internal/sales", "internal/purchase"}},
		Tables:        []string{"bills", "invoices", "journals"},
		Writes:        map[string][]string{"internal/ledger": {"journals"}, "internal/sales": {"invoices"}, "internal/purchase": {"bills", "journals"}},
		Reads:         map[string][]string{"internal/ledger": {"invoices"}},
		FrontendAreas: []string{"app/page.tsx", "lib/sales.ts"},
	}
	return o, f
}

func kinds(vs []Violation) []string {
	var out []string
	for _, v := range vs {
		out = append(out, v.Kind)
	}
	return out
}

// TestCheckCatchesViolations proves the check passes permitted dependencies and fails each kind
// of violation, on a synthetic project so the real repository is not touched.
func TestCheckCatchesViolations(t *testing.T) {
	if vs := Check(small()); len(vs) != 0 {
		t.Fatalf("permitted dependencies should pass, got %v", vs)
	}
	cases := []struct {
		name   string
		change func(*Ownership, *Facts)
		want   []string
	}{
		{"forbidden edge between business modules", func(o *Ownership, f *Facts) {
			f.Imports["internal/purchase"] = append(f.Imports["internal/purchase"], "internal/sales")
		}, []string{"unlisted-call"}},
		{"listed upward call", func(o *Ownership, f *Facts) {
			o.Calls = append(o.Calls, Edge{From: "engine", To: "sales"})
			f.Imports["internal/ledger"] = append(f.Imports["internal/ledger"], "internal/sales")
		}, []string{"cycle", "upward-call"}},
		{"cycle between modules of one layer", func(o *Ownership, f *Facts) {
			o.Calls = append(o.Calls, Edge{From: "sales", To: "purchase"}, Edge{From: "purchase", To: "sales"})
			f.Imports["internal/sales"] = append(f.Imports["internal/sales"], "internal/purchase")
			f.Imports["internal/purchase"] = append(f.Imports["internal/purchase"], "internal/sales")
		}, []string{"cycle", "upward-call", "upward-call"}},
		{"new package with no owner", func(o *Ownership, f *Facts) {
			f.Packages = append(f.Packages, "internal/fleet")
		}, []string{"unowned-package"}},
		{"new table with no owner", func(o *Ownership, f *Facts) {
			f.Tables = append(f.Tables, "vehicles")
		}, []string{"unowned-table"}},
		{"unreviewed cross-module write", func(o *Ownership, f *Facts) {
			f.Writes["internal/sales"] = append(f.Writes["internal/sales"], "bills")
		}, []string{"unreviewed-write"}},
		{"unlisted cross-module read", func(o *Ownership, f *Facts) {
			f.Reads["internal/sales"] = []string{"bills"}
		}, []string{"unlisted-read"}},
		{"unlisted table on a listed read pair", func(o *Ownership, f *Facts) {
			o.Tables["receipts"] = "sales"
			f.Tables = append(f.Tables, "receipts")
			f.Reads["internal/ledger"] = append(f.Reads["internal/ledger"], "receipts")
		}, []string{"unlisted-read"}},
		{"unreviewed dynamic write target", func(o *Ownership, f *Facts) {
			f.Dynamic = []string{"internal/sales"}
		}, []string{"unreviewed-dynamic-write"}},
		{"exception the code no longer needs", func(o *Ownership, f *Facts) {
			f.Writes["internal/purchase"] = []string{"bills"}
		}, []string{"unused-exception"}},
		{"exception without a reason", func(o *Ownership, f *Facts) {
			o.WriteExceptions[0].Reason = " "
		}, []string{"exception-without-reason"}},
		{"stale ownership entries", func(o *Ownership, f *Facts) {
			o.Packages["internal/old"] = "sales"
			o.Tables["old_rows"] = "sales"
			o.Frontend["lib/old.ts"] = "sales"
		}, []string{"stale-frontend", "stale-package", "stale-table"}},
		{"frontend file with no owner", func(o *Ownership, f *Facts) {
			f.FrontendAreas = append(f.FrontendAreas, "components/fleet/list.tsx")
		}, []string{"unowned-frontend"}},
		{"unknown module", func(o *Ownership, f *Facts) {
			o.Frontend["lib/sales.ts"] = "procurement"
		}, []string{"unknown-module"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			o, f := small()
			c.change(&o, &f)
			got := kinds(Check(o, f))
			if strings.Join(got, ",") != strings.Join(c.want, ",") {
				t.Fatalf("want %v, got %v: %v", c.want, got, Check(o, f))
			}
		})
	}
}

// TestScanReadsSource proves the scanner finds packages, imports, tables and SQL on a made-up tree.
func TestScanReadsSource(t *testing.T) {
	root := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("backend/internal/db/migrations/00001_a.sql", "-- +goose Up\nCREATE TABLE invoices (id int);\nCREATE TABLE IF NOT EXISTS old (id int);\nCREATE TABLE draft (id int);\n-- CREATE TABLE commented (id int);\n-- +goose Down\nDROP TABLE invoices;\n")
	write("backend/internal/db/migrations/00002_b.sql", "-- +goose Up\nDROP TABLE IF EXISTS old;\nALTER TABLE draft RENAME TO bills;\n-- +goose Down\n")
	write("backend/internal/sales/s.go", "package sales\nimport _ \"spjerp/internal/db\"\nconst q = `UPDATE invoices SET x = 1 FROM bills b WHERE true`\nconst r = \"SELECT 1 FROM invoices i JOIN bills b ON true\"\nfunc f(t string) string { return `DELETE FROM ` + t }\n")
	write("backend/internal/sales/s_test.go", "package sales\nconst q2 = `INSERT INTO bills VALUES (1)`\n")
	write("backend/internal/db/db.go", "package db\nconst d = `DELETE FROM bills WHERE x IN (SELECT 1 FROM invoices)`\n")
	write("frontend/src/lib/sales.ts", "export {}\n")
	f, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	check := func(name string, got []string, want string) {
		if strings.Join(got, ",") != want {
			t.Errorf("%s: want %s, got %v", name, want, got)
		}
	}
	check("tables", f.Tables, "bills,invoices")
	check("packages", f.Packages, "internal/db,internal/sales")
	check("imports", f.Imports["internal/sales"], "internal/db")
	check("sales writes", f.Writes["internal/sales"], "invoices")
	check("sales reads", f.Reads["internal/sales"], "bills,invoices")
	check("db writes", f.Writes["internal/db"], "bills")
	check("db reads", f.Reads["internal/db"], "invoices")
	check("dynamic", f.Dynamic, "internal/sales")
	check("frontend", f.FrontendAreas, "lib/sales.ts")
}

// TestScanWriteForms runs real Go source through Scan and then Check (Correction Round 1 of
// PR #42). Purchase owns bills and payments, sales owns invoices. Each unsafe form must fail the
// check, including when only the second TRUNCATE target is another module's; each legitimate form
// must pass.
func TestScanWriteForms(t *testing.T) {
	own := Ownership{
		Modules:  []Module{{ID: "platform", Layer: 0}, {ID: "sales", Layer: 2}, {ID: "purchase", Layer: 2}},
		Packages: map[string]string{"internal/sales": "sales", "internal/purchase": "purchase"},
		Tables:   map[string]string{"invoices": "sales", "bills": "purchase", "payments": "purchase"},
	}
	run := func(t *testing.T, body string) []Violation {
		t.Helper()
		root := t.TempDir()
		write := func(rel, s string) {
			p := filepath.Join(root, rel)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		write("backend/internal/db/migrations/00001_a.sql", "-- +goose Up\nCREATE TABLE invoices (id int);\nCREATE TABLE bills (id int);\nCREATE TABLE payments (id int);\n")
		write("backend/internal/purchase/p.go", "package purchase\nconst own = `UPDATE bills SET id = 1; TRUNCATE payments`\n")
		write("backend/internal/sales/s.go", "package sales\nimport \"fmt\"\nvar _ = fmt.Sprint\n"+body+"\n")
		write("frontend/src/.keep", "")
		f, err := Scan(root)
		if err != nil {
			t.Fatal(err)
		}
		f.FrontendAreas = nil
		return Check(own, f)
	}
	bad := []struct{ name, src, want string }{
		{"bare", "const q = `UPDATE bills SET id=4`", "unreviewed-write"},
		{"quoted", "const q = `UPDATE \"bills\" SET id=4`", "unreviewed-write"},
		{"quoted schema and table", "const q = `INSERT INTO \"public\".\"bills\" (id) VALUES (4)`", "unreviewed-write"},
		{"lowercase", "const q = \"update bills set id=4\"", "unreviewed-write"},
		{"delete only", "const q = `delete from only bills where id=4`", "unreviewed-write"},
		{"merge", "const q = `MERGE INTO bills b USING invoices i ON true WHEN MATCHED THEN DELETE`", "unreviewed-write"},
		{"truncate second target", "const q = `TRUNCATE invoices, payments`", "unreviewed-write"},
		{"truncate table only quoted list", "const q = `truncate table only invoices, \"bills\"`", "unreviewed-write"},
		{"dynamic format verb", "func f(t string) string { return fmt.Sprintf(\"UPDATE %s SET id=4\", t) }", "unreviewed-dynamic-write"},
		{"dynamic quoted format verb", "func f(t string) string { return fmt.Sprintf(`delete from \"%s\" where id=4`, t) }", "unreviewed-dynamic-write"},
		{"dynamic lowercase tail", "func f(t string) string { return \"update \" + t + \" set id=4\" }", "unreviewed-dynamic-write"},
		{"dynamic truncate tail", "func f(t string) string { return \"TRUNCATE \" + t }", "unreviewed-dynamic-write"},
	}
	for _, c := range bad {
		t.Run("fails/"+c.name, func(t *testing.T) {
			got := kinds(run(t, c.src))
			if strings.Join(got, ",") != c.want {
				t.Fatalf("want [%s], got %v", c.want, run(t, c.src))
			}
		})
	}
	good := []struct{ name, src string }{
		{"own table every form", "const q = `UPDATE \"invoices\" SET id=4; update public.invoices set id=5; INSERT INTO \"public\".\"invoices\" VALUES (1); truncate table only invoices; delete from invoices`"},
		{"reads and locks are not writes", "const q = `SELECT id FROM bills JOIN payments p ON true FOR UPDATE`"},
		{"no key update", "const q = `SELECT id FROM invoices FOR NO KEY UPDATE`"},
		{"upsert names no table", "const q = `INSERT INTO invoices (id) VALUES (1) ON CONFLICT (id) DO UPDATE SET id = 2`"},
		{"error message is not SQL", "func f(n string, e error) error { return fmt.Errorf(\"update %s: %w\", n, e) }"},
	}
	for _, c := range good {
		t.Run("passes/"+c.name, func(t *testing.T) {
			vs := run(t, c.src)
			// A read of another module's table is its own finding; this test is about writes.
			var w []Violation
			for _, v := range vs {
				if v.Kind != "unlisted-read" {
					w = append(w, v)
				}
			}
			if len(w) != 0 {
				t.Fatalf("legitimate SQL should pass, got %v", w)
			}
		})
	}
}
