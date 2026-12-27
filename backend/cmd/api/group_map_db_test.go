//go:build !commononly

package main

import (
	"context"
	"spjerp/internal/plugin"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/testdb"
)

// TestUATGroupMap is the Duet D3 fixture of the approved group map on a synthetic group: four
// categories with their sub-categories and types, on the six fixed levels. The Fuel station module
// is switched on for the two pump types only, so a company of another line of business never gets
// it, and a company with a pump type gets it without anyone switching it on by hand. No real entity
// is named.
func TestUATGroupMap(t *testing.T) {
	ctx := context.Background()
	// The Fuel station module's own schema and module row, as an installed deployment has them.
	if err := plugin.Apply(ctx, testdb.URL(t, "TEST_DATABASE_URL"), "pump"); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(ctx, testdb.URL(t, "TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // a fixture: nothing is kept
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	g := uuid.New()
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Synthetic UAT group')`, g, "U"+strings.ToUpper(strings.ReplaceAll(uuid.NewString(), "-", "")[:3]))
	type sub struct {
		code, name string
		types      [][2]string
	}
	mapping := []struct {
		code, name string
		subs       []sub
	}{
		{"DOMESTIC_TRADE", "Domestic Trade", []sub{
			{"PETROLEUM_TRADING", "Petroleum Trading", [][2]string{{"FIXED_PUMP", "Fixed Pump"}, {"MOVING_PUMP", "Moving Pump"}}},
			{"FERTILIZER_TRADING", "Fertilizer Trading", [][2]string{{"FERT_RETAIL_MFMS", "Retail/MFMS"}, {"FERT_WHOLESALE_MFMS", "Wholesale/MFMS"}, {"FERT_WHOLESALE_DIST", "Wholesale & Distribution"}}},
			{"CEMENT_TRADING", "Cement Trading", [][2]string{{"CEMENT_RETAIL", "Retail"}, {"CEMENT_WHOLESALE", "Wholesale"}}},
		}},
		{"SERVICES", "Services", []sub{
			{"HANDLING_TRANSPORT", "Handling & Transporting", [][2]string{{"HANDLING_TRANSPORT", "Handling & Transporting"}}},
			{"WAREHOUSING", "Warehousing", [][2]string{{"WAREHOUSING", "Warehousing"}}},
			{"LOGISTICS", "Logistics", [][2]string{{"LOGISTICS", "Logistics"}}},
		}},
		{"MANUFACTURING", "Manufacturing", []sub{
			{"RICE_MILL", "Rice Mill", [][2]string{{"RICE_MILL", "Rice Mill"}}},
			{"BUILDING_MATERIAL", "Building Material", [][2]string{{"BUILDING_MATERIAL", "Building Material"}}},
		}},
		{"INTERNATIONAL_TRADE", "International Trade", []sub{
			{"EXPORT", "Export", [][2]string{{"EXPORT", "Export"}}},
			{"IMPORT", "Import", [][2]string{{"IMPORT", "Import"}}},
		}},
	}
	types := map[string]uuid.UUID{}
	for _, c := range mapping {
		cat := uuid.New()
		exec(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, $3, $4)`, cat, g, c.code, c.name)
		exec(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'sales', 'purchase', 'inventory', 'finance', 'reports')`, cat)
		for _, s := range c.subs {
			sc := uuid.New()
			exec(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, $3, $4)`, sc, cat, s.code, s.name)
			for _, ty := range s.types {
				id := uuid.New()
				exec(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, $3, $4)`, id, sc, ty[0], ty[1])
				types[ty[0]] = id
			}
		}
	}
	// The Fuel station module belongs to the pump types only.
	exec(`INSERT INTO business_type_modules (business_type_id, module_id, enabled) SELECT unnest($1::uuid[]), id, true FROM modules WHERE code = 'pump'`,
		[]uuid.UUID{types["FIXED_PUMP"], types["MOVING_PUMP"]})
	var withPump []string
	rows, err := tx.Query(ctx, `SELECT t.code FROM business_type_enabled_modules e JOIN business_types t ON t.id = e.business_type_id JOIN modules m ON m.id = e.module_id
		JOIN business_sub_categories s ON s.id = t.sub_category_id JOIN business_categories c ON c.id = s.category_id
		WHERE m.code = 'pump' AND c.group_id = $1 ORDER BY t.code`, g)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			t.Fatal(err)
		}
		withPump = append(withPump, c)
	}
	rows.Close()
	if len(withPump) != 2 || withPump[0] != "FIXED_PUMP" || withPump[1] != "MOVING_PUMP" {
		t.Fatalf("pump module on: %v", withPump)
	}
	var count int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM business_types t JOIN business_sub_categories s ON s.id = t.sub_category_id JOIN business_categories c ON c.id = s.category_id WHERE c.group_id = $1`, g).Scan(&count); err != nil || count != 14 {
		t.Fatalf("types: %d %v", count, err)
	}
}
