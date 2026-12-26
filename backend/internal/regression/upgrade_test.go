package regression

// Upgrade mode: the previous release seeds the demo and records synthetic documents first; the API
// under test then starts on that same database, applies its migrations and backfills, and the whole
// suite runs on the upgraded data. TestUpgradeKeepsPreviousReleaseData checks the old records.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// upgradeFacts are what the previous release recorded before the upgrade.
type upgradeFacts struct {
	invoiceID     string
	invoiceNumber string
	invoiceTotal  string
	reportTotal   string
	versionBefore int64
	users         int64
	companies     int64
}

// The previous release's invoice is dated here so that no later test's document falls on that day.
const upgradeDate = "2026-04-02"

func preparePrevious() error {
	// Since F09 a build runs migrations and the demo seed only in its release step, so a previous
	// release from F09 on (PR #41 main, the B03 comparison) is released first. Older previous
	// releases migrate at start, and their runs are unchanged.
	if os.Getenv("SPJ_REGRESSION_PREVIOUS_RELEASE") == "1" {
		if out, err := releaseAPI(env.previous, env.dbURL); err != nil {
			return fmt.Errorf("release step: %w\n%s", err, out)
		}
	}
	p, err := startAPI(env.previous, env.dbURL, true, nil)
	if err != nil {
		if p != nil {
			fmt.Println(p.logTail())
		}
		return err
	}
	defer p.stop()
	h := &setupClient{base: p.base}
	if err := h.init(); err != nil {
		return err
	}
	if _, err := h.call("POST", "/auth/login", map[string]string{"email": "admin@spj.local", "password": demoPassword}, 200); err != nil {
		return err
	}
	me, err := h.call("GET", "/me", nil, 200)
	if err != nil {
		return err
	}
	var company, branch string
	for _, c := range me.P("companies").Arr() {
		if c.P("code").S() == "SPJT" {
			company = c.P("id").S()
			// Previous releases seed SPJT head office as HO. A new install since
			// CODE-LOCK-01 seeds HOMB. This lookup accepts either code and does not
			// change the stored branch. The assertion below still requires an id.
			branch = c.P("branches").Find("code", "HO").P("id").S()
			if branch == "" {
				branch = c.P("branches").Find("code", "HOMB").P("id").S()
			}
		}
	}
	if company == "" || branch == "" {
		return fmt.Errorf("the previous release has no SPJT head office")
	}
	pre := "/c/" + company
	cust, err := h.call("GET", pre+"/sales/customers", nil, 200)
	if err != nil {
		return err
	}
	items, err := h.call("GET", pre+"/inventory/items", nil, 200)
	if err != nil {
		return err
	}
	customer := cust.P("items").Find("code", "C0002").P("id").S()
	item := items.P("items").Find("code", "ITM006").P("id").S()
	inv, err := h.call("POST", pre+"/sales/invoices", map[string]any{
		"branchId": branch, "customerId": customer, "invoiceDate": upgradeDate, "dueDate": "2026-05-02",
		"lines": []map[string]any{{"itemId": item, "description": "Basmati rice (previous release)", "hsn": "1006",
			"unit": "BAG", "quantity": "3", "rate": "2400", "gstRate": "5"}},
	}, 201)
	if err != nil {
		return err
	}
	id := inv.P("id").S()
	ap, err := h.call("POST", pre+"/sales/invoices/"+id+"/approve", map[string]any{"version": 1}, 200)
	if err != nil {
		return err
	}
	got, err := h.call("GET", pre+"/sales/invoices/"+id, nil, 200)
	if err != nil {
		return err
	}
	rep, err := h.call("GET", pre+"/reports/sales?from="+upgradeDate+"&to="+upgradeDate, nil, 200)
	if err != nil {
		return err
	}
	env.upgrade = upgradeFacts{invoiceID: id, invoiceNumber: ap.P("number").S(),
		invoiceTotal: got.P("invoice.total").S(), reportTotal: rep.P("report.total").S()}
	if env.upgrade.invoiceTotal == "" {
		env.upgrade.invoiceTotal = got.P("total").S()
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, env.dbURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := pool.QueryRow(ctx, "SELECT max(version_id) FROM goose_db_version WHERE is_applied").Scan(&env.upgrade.versionBefore); err != nil {
		return err
	}
	_ = pool.QueryRow(ctx, "SELECT count(*) FROM users").Scan(&env.upgrade.users)
	_ = pool.QueryRow(ctx, "SELECT count(*) FROM companies").Scan(&env.upgrade.companies)
	return nil
}

// setupClient is a tiny HTTP client for use before any test runs.
type setupClient struct {
	base string
	hc   *http.Client
}

func (s *setupClient) init() error {
	jar, _ := cookiejar.New(nil)
	s.hc = &http.Client{Jar: jar, Timeout: 60 * time.Second}
	return nil
}

func (s *setupClient) call(method, path string, body any, want int) (J, error) {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, s.base+path, rd)
	req.Header.Set("X-Requested-With", "regression")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if method == "POST" && needsRequestIdentity(path) {
		req.Header.Set("Idempotency-Key", uuid.NewString())
	}
	resp, err := s.hc.Do(req)
	if err != nil {
		return J{}, err
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		return J{}, fmt.Errorf("%s %s: got %d, want %d: %s", method, path, resp.StatusCode, want, clip(out))
	}
	var v any
	d := json.NewDecoder(bytes.NewReader(out))
	d.UseNumber()
	if len(bytes.TrimSpace(out)) > 0 {
		if err := d.Decode(&v); err != nil {
			return J{}, err
		}
	}
	return J{v}, nil
}

func TestUpgradeKeepsPreviousReleaseData(t *testing.T) {
	need(t)
	if env.mode != "upgrade" {
		notApplicable(t, "runs only on a database made by the previous release (upgrade mode)")
	}
	u := env.upgrade
	p := dbPool(t)
	after := scalar[int64](t, p, "SELECT max(version_id) FROM goose_db_version WHERE is_applied")
	if after < u.versionBefore {
		t.Fatalf("schema version went back from %d to %d", u.versionBefore, after)
	}
	t.Logf("schema version %d before, %d after the upgrade", u.versionBefore, after)
	if n := scalar[int64](t, p, "SELECT count(*) FROM users"); n < u.users {
		t.Errorf("users: %d before, %d after", u.users, n)
	}
	if n := scalar[int64](t, p, "SELECT count(*) FROM companies"); n < u.companies {
		t.Errorf("companies: %d before, %d after", u.companies, n)
	}
	a := login(t, "admin@spj.local")
	inv := a.get(co("SPJT") + "/sales/invoices/" + u.invoiceID)
	total := inv.P("invoice.total").S()
	if total == "" {
		total = inv.P("total").S()
	}
	if total != u.invoiceTotal {
		t.Errorf("invoice total %q before, %q after", u.invoiceTotal, total)
	}
	if n := inv.P("invoice.number").S() + inv.P("number").S(); n != u.invoiceNumber {
		t.Errorf("invoice number %q before, %q after", u.invoiceNumber, n)
	}
	rep := a.get(co("SPJT") + "/reports/sales?from=" + upgradeDate + "&to=" + upgradeDate)
	if got := rep.P("report.total").S(); got != u.reportTotal {
		t.Errorf("sales report total for %s: %q before, %q after", upgradeDate, u.reportTotal, got)
	}
	// The ledger backfill posts approved documents once: one journal per invoice, never two.
	if n := scalar[int64](t, p, "SELECT count(*) FROM journal_entries WHERE source_id = $1", u.invoiceID); n != 1 {
		t.Errorf("journal entries for the previous release's invoice: %d, want 1", n)
	}
}
