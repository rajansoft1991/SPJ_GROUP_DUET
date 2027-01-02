package main

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
)

// pumpDayBody is a Day Start for a test: the next EOD number, a synthetic manager, a window that
// starts the next minute (so every rate set during the test is in force) and runs to the minute
// before it the next date, the given shift count and the rate in force of each product.
func pumpDayBody(t *testing.T, w *billingWorld, branch, day string, shifts int) map[string]any {
	t.Helper()
	ctx := context.Background()
	var manager string
	if err := w.pool.QueryRow(ctx, `SELECT id::text FROM employees WHERE company_id = $1 ORDER BY code LIMIT 1`, w.co).Scan(&manager); err != nil {
		manager = uuid.NewString()
		w.run(`INSERT INTO employees (id, company_id, branch_id, code, name, joining_date, created_by)
			VALUES ($1, $2, $3, 'DM01', 'Synthetic day manager', '2020-04-01', (SELECT id FROM users ORDER BY created_at LIMIT 1))`, manager, w.co, branch)
	}
	var eod int
	if err := w.pool.QueryRow(ctx, `SELECT COALESCE(max(eod_no), 0) + 1 FROM pump_days WHERE branch_id = $1`, branch).Scan(&eod); err != nil {
		t.Fatal(err)
	}
	ist := time.FixedZone("IST", 5*3600+1800)
	start := time.Now().In(ist).Add(time.Minute)
	if start.Format("2006-01-02") != day {
		start = time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, ist) // the test runs past midnight
	}
	rates := map[string]any{}
	rows, err := w.pool.Query(ctx, `SELECT DISTINCT ON (item_id) item_id::text, rate::text FROM pump_rates WHERE branch_id = $1 ORDER BY item_id, effective_from DESC`, branch)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id, rate string
		if err := rows.Scan(&id, &rate); err != nil {
			t.Fatal(err)
		}
		rates[id] = rate
	}
	rows.Close()
	return map[string]any{"branchId": branch, "day": day, "eodNo": eod, "managerId": manager,
		"startTime": start.Format("15:04"), "endTime": start.Add(-time.Minute).Format("15:04"), "shifts": shifts, "rates": rates}
}

// pumpSup is a synthetic shift supervisor (an employee of the world's company).
func pumpSup(t *testing.T, w *billingWorld) string {
	t.Helper()
	var id string
	if err := w.pool.QueryRow(context.Background(), `SELECT id::text FROM employees WHERE company_id = $1 AND code = 'SV01'`, w.co).Scan(&id); err == nil {
		return id
	}
	id = uuid.NewString()
	w.run(`INSERT INTO employees (id, company_id, branch_id, code, name, joining_date, created_by)
		VALUES ($1, $2, $3, 'SV01', 'Synthetic shift supervisor', '2020-04-01', (SELECT id FROM users ORDER BY created_at LIMIT 1))`, id, w.co, w.br)
	return id
}

// shiftVersion is a shift's version as the screen reads it, for a form that names it.
func shiftVersion(t *testing.T, w *billingWorld, base, shift string) int {
	t.Helper()
	var v struct{ Version int }
	if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+shift, nil), &v); err != nil {
		t.Fatal(err)
	}
	return v.Version
}

// closeBody is a shift close's body: the shift's saved version, which a close must name (FPR-09).
func closeBody(t *testing.T, w *billingWorld, base, shift string) map[string]any {
	t.Helper()
	return map[string]any{"version": shiftVersion(t, w, base, shift)}
}
