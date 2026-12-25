package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/auth"
	"spjerp/internal/config"
	"spjerp/internal/g7rehearsal"
	"spjerp/internal/release"
	"spjerp/internal/testdb"
)

// TestG7Rehearsal (F15) rehearses Rajan's approved G7 design (docs/G7_LOCATIONS_DESIGN.md, Option A)
// on a fresh database it creates for itself on the disposable test server, with the synthetic
// example of the design's section 4, and drops afterwards. It proves:
//   - today's shared model: an edit of one company's branch changes the other company's (the bug);
//   - ambiguous records stop a conversion with nothing changed;
//   - an interrupted conversion (an error, or the connection ended mid-way) leaves the database
//     exactly as it was, and a retry succeeds;
//   - the conversion splits shared locations, keeps every branch id and reference, reconciles per
//     company, leaves the second group untouched, and a second run creates nothing;
//   - the reversal returns the database (schema and data) exactly to its start;
//   - after conversion, each company's code, name, address, status, GSTIN and access change through
//     the real API without touching the other company, same-address records included;
//   - codes are unique per company with closed codes reserved, at the database level;
//   - a reversal after such edits is refused with nothing changed.
//
// Rehearsal only: the conversion runs only on a disposable test database, from this test.
func TestG7Rehearsal(t *testing.T) {
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	name := "g7_rehearsal_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
	u, err := url.Parse(adminURL)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	dbURL := u.String()
	if err := testdb.Check(dbURL); err != nil {
		t.Fatal(err)
	}
	pc, err := pgx.ParseConfig(dbURL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "F15 G7 rehearsal"}); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "f15-g7-rehearsal-secret-0123456789abcdef")
	t.Setenv("APP_ENV", "development")
	t.Setenv("BACKUP_DIR", t.TempDir())
	cfg, err := config.Load("does-not-exist.env")
	if err != nil {
		t.Fatal(err)
	}
	cfg.MFAForAdmins = false // admin two-step sign-in (on by default since B05 F25) is covered by f25_signin_db_test.go
	srv, err := newServer(cfg, pool, time.Minute, "")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.router)
	defer ts.Close()

	w := seedG7World(t, pool)
	login := func(email string) *http.Client {
		jar, _ := cookiejar.New(nil)
		cl := &http.Client{Jar: jar}
		if st, body := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": email, "password": g7Password}, nil); st != 200 {
			t.Fatalf("login %s: %d %s", email, st, body)
		}
		return cl
	}
	super := login(w.superEmail)
	editBranch := func(company, branch uuid.UUID, body map[string]any) {
		t.Helper()
		if st, b := call(t, super, ts.URL, "PUT", fmt.Sprintf("/c/%s/admin/branches/%s", company, branch), body, nil); st != 204 {
			t.Fatalf("edit branch %s: %d %s", branch, st, b)
		}
	}
	branch := func(id uuid.UUID) (code, name, addr string, active bool, gstin string, loc uuid.UUID) {
		t.Helper()
		var g *string
		if err := pool.QueryRow(ctx, `SELECT code, name, address::text, is_active, gstin, location_id FROM branches WHERE id = $1`, id).
			Scan(&code, &name, &addr, &active, &g, &loc); err != nil {
			t.Fatal(err)
		}
		if g != nil {
			gstin = *g
		}
		return
	}

	// 1. Today's shared model: editing Beta's Ranchi address changes Alpha's too.
	editBranch(w.co["B"], w.br["B-RNC"], map[string]any{"name": "Ranchi", "kind": "head_office",
		"address": map[string]string{"line1": "1A Main Road", "city": "Ranchi", "state": "Jharkhand", "postalCode": "834001"}})
	_, _, aAddr, _, _, _ := branch(w.br["A-RNC"])
	if !strings.Contains(aAddr, "1A Main Road") {
		t.Fatalf("expected today's shared model to copy Beta's address to Alpha, got %s", aAddr)
	}
	t.Logf("before conversion (today's shared model): editing Beta Fuels' Ranchi address also changed Alpha Traders' to %s", aAddr)

	start := g7State(t, pool)
	history := expectHistory(t, pool, w, "before conversion")
	for _, h := range history {
		t.Logf("history before conversion: %s", h)
	}

	// 2. Preflight is read-only and reports the design's counts.
	rep, _, err := g7rehearsal.Preflight(ctx, pool, w.group["G1"])
	if err != nil {
		t.Fatal(err)
	}
	if rep.Locations != 6 || rep.Branches != 7 || rep.Owned != 3 || rep.Shared != 2 || rep.Unlinked != 1 || len(rep.Blocking) != 0 {
		t.Fatalf("preflight: %+v", rep)
	}
	t.Logf("preflight Synthetic Group: %d locations, %d branches, %d owned by one company, %d shared, %d unlinked, %d blocking",
		rep.Locations, rep.Branches, rep.Owned, rep.Shared, rep.Unlinked, len(rep.Blocking))
	expectState(t, pool, start, "after preflight")

	// 3. Ambiguous records stop the conversion before any change.
	_, err = g7rehearsal.Convert(ctx, pool, w.group["G3"], g7rehearsal.Options{Actor: "f15-test"})
	var amb g7rehearsal.ErrAmbiguous
	if !errors.As(err, &amb) || len(amb.Findings) != 2 {
		t.Fatalf("ambiguous group: want 2 findings, got %v", err)
	}
	kinds := []string{amb.Findings[0].Kind, amb.Findings[1].Kind}
	sort.Strings(kinds)
	if kinds[0] != "deleted_in_use" || kinds[1] != "drift" {
		t.Fatalf("ambiguous kinds %v", kinds)
	}
	t.Logf("ambiguous group stopped with nothing changed: %v", strings.ReplaceAll(err.Error(), "\n", " "))
	expectState(t, pool, start, "after the ambiguous stop")

	// 4. Interruptions: an error at a stage, then the connection ended mid-conversion.
	for _, s := range []string{"schema", "split", "reconciled"} {
		_, err := g7rehearsal.Convert(ctx, pool, w.group["G1"], g7rehearsal.Options{Actor: "f15-test", Stage: func(at string, _ pgx.Tx) error {
			if at == s {
				return errors.New("simulated failure at " + at)
			}
			return nil
		}})
		if err == nil || !strings.Contains(err.Error(), "simulated failure") {
			t.Fatalf("failure at %s: %v", s, err)
		}
		expectState(t, pool, start, "after a failure at stage "+s)
	}
	t.Log("an error at each stage (schema, split, reconciled) left the database exactly as it was")
	// A change slipped into the transaction (here a document number of Beta's closed Gaya branch)
	// is caught by the per-company reconciliation and rolled back.
	_, err = g7rehearsal.Convert(ctx, pool, w.group["G1"], g7rehearsal.Options{Actor: "f15-test", Stage: func(at string, tx pgx.Tx) error {
		if at == "split" {
			_, err := tx.Exec(ctx, `UPDATE number_series SET next_no = next_no + 1 WHERE branch_id = $1`, w.br["B-GYA"])
			return err
		}
		return nil
	}})
	if err == nil || !strings.Contains(err.Error(), "reconciliation failed") || !strings.Contains(err.Error(), "number_series") {
		t.Fatalf("reconciliation did not catch a changed reference: %v", err)
	}
	expectState(t, pool, start, "after the reconciliation stop")
	t.Log("a reference changed inside the conversion (Beta's Gaya number series) was caught by the reconciliation; nothing was changed")
	// Intentional mismatches in the seeded history: a total on the closed Gaya branch's invoice and a
	// stock quantity on the repointed Ranchi branch, each changed inside the conversion.
	for _, m := range []struct{ what, table, sql string }{
		{"Gaya invoice total", "sales_invoices", `UPDATE sales_invoices SET total = total + 1 WHERE invoice_no = 'GYA/2526/0007'`},
		{"Ranchi stock quantity", "stock_moves", `UPDATE stock_moves SET qty = qty - 1 WHERE doc_no = 'RNC/2627/0003'`},
		{"Gaya invoice moved to Ranchi", "sales_invoices", `UPDATE sales_invoices SET branch_id = '` + w.br["B-RNC"].String() + `' WHERE invoice_no = 'GYA/2526/0007'`},
	} {
		_, err = g7rehearsal.Convert(ctx, pool, w.group["G1"], g7rehearsal.Options{Actor: "f15-test", Stage: func(at string, tx pgx.Tx) error {
			if at == "split" {
				_, err := tx.Exec(ctx, m.sql)
				return err
			}
			return nil
		}})
		if err == nil || !strings.Contains(err.Error(), "reconciliation failed") || !strings.Contains(err.Error(), m.table) {
			t.Fatalf("reconciliation did not catch %s: %v", m.what, err)
		}
		expectState(t, pool, start, "after the "+m.what+" stop")
		expectHistory(t, pool, w, "after the "+m.what+" stop")
		t.Logf("intentional mismatch (%s) caught by the reconciliation on %s; nothing was changed", m.what, m.table)
	}
	reached, release := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := g7rehearsal.Convert(ctx, pool, w.group["G1"], g7rehearsal.Options{Actor: "f15-test", Stage: func(at string, _ pgx.Tx) error {
			if at == "reconciled" {
				close(reached)
				<-release
			}
			return nil
		}})
		done <- err
	}()
	<-reached
	var pid int
	if err := admin.QueryRow(ctx, `SELECT pid FROM pg_locks WHERE locktype = 'advisory' AND granted AND database = (SELECT oid FROM pg_database WHERE datname = $1)`, name).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `SELECT pg_terminate_backend($1)`, pid); err != nil {
		t.Fatal(err)
	}
	close(release)
	if err := <-done; err == nil {
		t.Fatal("a conversion whose connection was ended reported success")
	}
	expectState(t, pool, start, "after the connection was ended mid-conversion")
	t.Log("ending the database connection after the split and reconciliation, before commit, left the database exactly as it was")

	// 5. The conversion (a retry after the interruptions).
	before := g7Fingerprints(t, pool, w)
	res, err := g7rehearsal.Convert(ctx, pool, w.group["G1"], g7rehearsal.Options{Actor: "f15-test"})
	if err != nil {
		t.Fatal(err)
	}
	if res.AlreadyConverted || len(res.Splits) != 4 {
		t.Fatalf("conversion: %+v", res)
	}
	var total, retired, owned, unassigned, newRows int
	if err := pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE retired_at IS NOT NULL), count(*) FILTER (WHERE company_id IS NOT NULL),
		count(*) FILTER (WHERE company_id IS NULL AND retired_at IS NULL), count(*) FILTER (WHERE original_location_id IS NOT NULL)
		FROM locations WHERE group_id = $1`, w.group["G1"]).Scan(&total, &retired, &owned, &unassigned, &newRows); err != nil {
		t.Fatal(err)
	}
	if total != 10 || retired != 2 || owned != 7 || unassigned != 1 || newRows != 4 {
		t.Fatalf("after conversion: %d rows, %d retired, %d owned, %d unassigned, %d new", total, retired, owned, unassigned, newRows)
	}
	t.Logf("conversion: %d location rows (6 original, %d new), %d company-owned, %d retired, %d unassigned; 7 branches, ids unchanged; 4 branches repointed",
		total, newRows, owned, retired, unassigned)
	for _, co := range []string{"A", "B"} {
		var keys []string
		for k := range res.Before[w.co[co]] {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if res.Before[w.co[co]][k] != res.After[w.co[co]][k] {
				t.Fatalf("reconcile %s %s", co, k)
			}
			v := res.Before[w.co[co]][k]
			if i := strings.LastIndex(v, " "); strings.HasPrefix(k, "branches") {
				v = strings.TrimSuffix(v[:i], ",")
			} else {
				v = strings.SplitN(v, " rows", 2)[0] + " rows"
			}
			t.Logf("reconciled %s %s: %s, fingerprint equal before and after", w.coName[co], k, v)
		}
	}
	expectHistory(t, pool, w, "after conversion")
	var gyaLoc, rncLoc, rncFrom uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT location_id FROM branches WHERE id = $1`, w.br["B-GYA"]).Scan(&gyaLoc); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT m.from_location_id, b.location_id FROM g7_branch_moves m JOIN branches b ON b.id = m.branch_id WHERE m.branch_id = $1`, w.br["B-RNC"]).Scan(&rncFrom, &rncLoc); err != nil {
		t.Fatal(err)
	}
	var gyaOwner, rncOwner uuid.UUID
	pool.QueryRow(ctx, `SELECT company_id FROM locations WHERE id = $1`, gyaLoc).Scan(&gyaOwner)
	pool.QueryRow(ctx, `SELECT company_id FROM locations WHERE id = $1`, rncLoc).Scan(&rncOwner)
	if gyaOwner != w.co["B"] || rncOwner != w.co["B"] || rncLoc == rncFrom {
		t.Fatalf("history branches: Gaya location owned by %s, Ranchi repointed %v and owned by %s", gyaOwner, rncLoc != rncFrom, rncOwner)
	}
	t.Log("history after conversion: both invoices, their lines and stock moves keep company Beta, their branch, ids, amounts, quantities and links; Gaya stays closed on a location now owned by Beta; Ranchi was repointed to Beta's own copy")
	after := g7Fingerprints(t, pool, w)
	for _, k := range []string{"branch ids", "branch rows without location", "references to branches", "second group", "ambiguous group", "audit before conversion", "business tables"} {
		if before[k] != after[k] {
			t.Fatalf("conversion changed %s", k)
		}
	}
	t.Log("unchanged by the conversion: branch ids, branch rows apart from location_id, every reference to a branch, the second group, the ambiguous group, earlier audit entries, every business table")
	for _, sp := range res.Splits {
		_, _, _, _, _, loc := branch(sp.Branches[0])
		if loc != sp.New {
			t.Fatalf("branch %s not at its company's copy", sp.Branches[0])
		}
	}
	review, err := g7rehearsal.Review(ctx, pool, w.group["G1"])
	if err != nil {
		t.Fatal(err)
	}
	var rk []string
	for _, f := range review {
		rk = append(rk, f.Code+" "+f.Kind)
	}
	if strings.Join(rk, ", ") != "DTG shared_split, HZB unlinked, RNC shared_split" {
		t.Fatalf("review list %v", rk)
	}
	t.Logf("review list for an administrator: %s", strings.Join(rk, ", "))
	var auditN int
	pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action LIKE 'g7.%'`).Scan(&auditN)
	if auditN != 3 {
		t.Fatalf("audit entries %d", auditN)
	}
	t.Log("audit: one entry per split location (2) and one for the conversion")

	// 6. A second run creates nothing.
	mid := g7State(t, pool)
	res2, err := g7rehearsal.Convert(ctx, pool, w.group["G1"], g7rehearsal.Options{Actor: "f15-test"})
	if err != nil || !res2.AlreadyConverted {
		t.Fatalf("second run: %+v %v", res2, err)
	}
	expectState(t, pool, mid, "after the second run")
	expectHistory(t, pool, w, "after the second run")
	t.Log("second run: already converted, no row added or changed")

	// 7. Reversal returns schema and data exactly to the start.
	if err := g7rehearsal.Reverse(ctx, pool, w.group["G1"], "f15-test"); err != nil {
		t.Fatal(err)
	}
	expectState(t, pool, start, "after the reversal")
	expectHistory(t, pool, w, "after the reversal")
	t.Log("history after the second run and after the reversal: equal to the seeded values")
	if err := g7rehearsal.Reverse(ctx, pool, w.group["G1"], "f15-test"); !errors.Is(err, g7rehearsal.ErrNotConverted) {
		t.Fatalf("second reversal: %v", err)
	}
	t.Log("reversal: schema and every table equal to the start (only the rehearsal's own audit entries added); a second reversal is refused")

	// 7b. Two groups converted, one reversed: the other stays converted and the schema stays; a
	// branch moved after the conversion blocks the reversal.
	gState := func(group uuid.UUID) string {
		var v string
		if err := pool.QueryRow(ctx, `SELECT md5(concat(
			(SELECT string_agg(concat_ws('|', l.id, l.code, l.name, l.address, l.created_at, l.deleted_at), ',' ORDER BY l.id) FROM locations l WHERE l.group_id = $1),
			(SELECT string_agg(b::text, ',' ORDER BY b.id) FROM branches b JOIN companies c ON c.id = b.company_id WHERE c.group_id = $1)))`, group).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	g1Start := gState(w.group["G1"])
	for _, g := range []string{"G1", "G2"} {
		if _, err := g7rehearsal.Convert(ctx, pool, w.group[g], g7rehearsal.Options{Actor: "f15-test"}); err != nil {
			t.Fatal(err)
		}
	}
	// A-RNC's original (retired) location and its company copy.
	var original, copyLoc uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT from_location_id, to_location_id FROM g7_branch_moves WHERE branch_id = $1`, w.br["A-RNC"]).Scan(&original, &copyLoc); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE branches SET location_id = $2 WHERE id = $1`, w.br["A-RNC"], original); err != nil {
		t.Fatal(err)
	}
	var movedErr g7rehearsal.ErrEdited
	if err := g7rehearsal.Reverse(ctx, pool, w.group["G1"], "f15-test"); !errors.As(err, &movedErr) || movedErr.Findings[0].Kind != "moved" {
		t.Fatalf("reversal with a moved branch: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE branches SET location_id = $2 WHERE id = $1`, w.br["A-RNC"], copyLoc); err != nil {
		t.Fatal(err)
	}
	t.Log("a branch moved after the conversion blocks the reversal")
	if err := g7rehearsal.Reverse(ctx, pool, w.group["G1"], "f15-test"); err != nil {
		t.Fatal(err)
	}
	var g2Done, retiredG1 int
	pool.QueryRow(ctx, `SELECT count(*) FROM g7_conversions WHERE group_id = $1`, w.group["G2"]).Scan(&g2Done)
	pool.QueryRow(ctx, `SELECT count(*) FROM locations WHERE group_id = $1 AND (retired_at IS NOT NULL OR company_id IS NOT NULL)`, w.group["G1"]).Scan(&retiredG1)
	if gState(w.group["G1"]) != g1Start || g2Done != 1 || retiredG1 != 0 {
		t.Fatalf("partial reversal: G1 equal %v, G2 converted %d, G1 rows still marked %d", gState(w.group["G1"]) == g1Start, g2Done, retiredG1)
	}
	if err := g7rehearsal.Reverse(ctx, pool, w.group["G2"], "f15-test"); err != nil {
		t.Fatal(err)
	}
	expectState(t, pool, start, "after reversing both groups")
	t.Log("two groups converted, the first reversed alone: it is back to its start while the second stays converted; reversing the second returns the whole database to its start")

	// F25 throttles activity updates. A slow run crosses the one-second
	// threshold while a fast run may leave last_used_at unchanged.
	screenSession := func() (string, time.Time) {
		t.Helper()
		var fingerprint string
		var used time.Time
		err := pool.QueryRow(ctx, `SELECT
  md5(string_agg((CASE WHEN u.email=$1 THEN to_jsonb(s)-'last_used_at' ELSE to_jsonb(s) END)::text, ',' ORDER BY s.id)),
  CASE WHEN count(*) FILTER (WHERE u.email=$1)=1 THEN max(s.last_used_at) FILTER (WHERE u.email=$1) END
  FROM sessions s JOIN users u ON u.id=s.user_id`, w.superEmail).Scan(&fingerprint, &used)
		if err != nil {
			t.Fatal(err)
		}
		return fingerprint, used
	}
	beforeState, beforeUsed := screenSession()
	var stepStart time.Time
	if err := pool.QueryRow(ctx, `SELECT now()`).Scan(&stepStart); err != nil {
		t.Fatal(err)
	}
	// 7c. The retired original of a split has no branches, so today's location screens let an
	// administrator edit or delete it. Reversal must then be refused with nothing changed, never
	// reopen it under a branch; the same for missing or changed rows of the rehearsal's own records.
	if _, err := g7rehearsal.Convert(ctx, pool, w.group["G1"], g7rehearsal.Options{Actor: "f15-test"}); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT from_location_id, to_location_id FROM g7_branch_moves WHERE branch_id = $1`, w.br["A-RNC"]).Scan(&original, &copyLoc); err != nil {
		t.Fatal(err)
	}
	var origRow string
	if err := pool.QueryRow(ctx, `SELECT l::text FROM locations l WHERE id = $1`, original).Scan(&origRow); err != nil {
		t.Fatal(err)
	}
	restoreOriginal := func() {
		t.Helper()
		if _, err := pool.Exec(ctx, `UPDATE locations l SET code = o.code, name = o.name, address = o.address, deleted_at = o.deleted_at, deleted_by = o.deleted_by,
			retired_at = o.retired_at, company_id = o.company_id, group_id = o.group_id FROM (SELECT (($2)::locations).*) o WHERE l.id = $1`, original, origRow); err != nil {
			t.Fatal(err)
		}
	}
	groupPath := func(path string) string { return fmt.Sprintf("/c/%s/admin/group%s", w.co["A"], path) }
	refused := func(what, wantKind string, change func(), undo func()) {
		t.Helper()
		change()
		state := g7State(t, pool)
		err := g7rehearsal.Reverse(ctx, pool, w.group["G1"], "f15-test")
		var e g7rehearsal.ErrEdited
		if !errors.As(err, &e) {
			t.Fatalf("%s: reversal not refused: %v", what, err)
		}
		var got []string
		for _, f := range e.Findings {
			got = append(got, f.Kind)
		}
		if !strings.Contains(","+strings.Join(got, ",")+",", ","+wantKind+",") {
			t.Fatalf("%s: want finding %s, got %v", what, wantKind, got)
		}
		expectState(t, pool, state, "after the refused reversal ("+what+")")
		var conv int
		pool.QueryRow(ctx, `SELECT count(*) FROM g7_conversions WHERE group_id = $1`, w.group["G1"]).Scan(&conv)
		if conv != 1 {
			t.Fatalf("%s: conversion record lost", what)
		}
		undo()
		t.Logf("%s: reversal refused (%s), nothing changed", what, strings.Join(got, ", "))
	}
	// Since the G7 build (00071) the location screens no longer reach a retired original at all:
	// editing or deleting it is refused as not found, and nothing changes.
	{
		state := g7State(t, pool)
		if st, b := call(t, super, ts.URL, "PUT", groupPath("/locations/"+original.String()), map[string]any{"code": "RNC", "name": "Ranchi Renamed",
			"address": map[string]string{"line1": "1 Main Road", "city": "Ranchi", "state": "Jharkhand", "postalCode": "834001"}}, nil); st != 404 {
			t.Fatalf("edit retired original: want 404, got %d %s", st, b)
		}
		if st, b := call(t, super, ts.URL, "DELETE", groupPath("/locations/"+original.String()), nil, nil); st != 404 {
			t.Fatalf("delete retired original: want 404, got %d %s", st, b)
		}
		after := g7State(t, pool)
		delete(state, "sessions") // the two requests touch the caller's session, nothing else
		delete(after, "sessions")
		if diff := changed(state, after); len(diff) > 0 {
			t.Fatalf("after the refused edit and delete of the retired original: changed %v", diff)
		}
		t.Logf("retired Ranchi original: edit and delete through the location screen refused as not found, nothing changed")
	}
	refused("retired Ranchi original reopened", "original_changed", func() {
		if _, err := pool.Exec(ctx, `UPDATE locations SET retired_at = NULL WHERE id = $1`, original); err != nil {
			t.Fatal(err)
		}
	}, restoreOriginal)
	refused("retired Ranchi original given to a company of the second group", "original_changed", func() {
		if _, err := pool.Exec(ctx, `UPDATE locations SET company_id = $2 WHERE id = $1`, original, w.co["C"]); err != nil {
			t.Fatal(err)
		}
	}, restoreOriginal)
	refused("retired Ranchi original moved to the second group", "original_changed", func() {
		if _, err := pool.Exec(ctx, `UPDATE locations SET group_id = $2 WHERE id = $1`, original, w.group["G2"]); err != nil {
			t.Fatal(err)
		}
	}, restoreOriginal)
	ghost := uuid.New()
	refused("split record whose original row is missing", "original_missing", func() {
		pool.Exec(ctx, `UPDATE g7_splits SET original_location_id = $2 WHERE new_location_id = $1`, copyLoc, ghost)
	}, func() {
		pool.Exec(ctx, `UPDATE g7_splits SET original_location_id = $2 WHERE new_location_id = $1`, copyLoc, original)
	})
	refused("split record whose company copy is missing", "copy_missing", func() {
		pool.Exec(ctx, `INSERT INTO g7_splits (new_location_id, original_location_id, group_id, company_id, code, name, address)
			SELECT $1, original_location_id, group_id, company_id, code, name, address FROM g7_splits WHERE new_location_id = $2`, ghost, copyLoc)
	}, func() { pool.Exec(ctx, `DELETE FROM g7_splits WHERE new_location_id = $1`, ghost) })
	refused("moved branch that no longer exists", "branch_missing", func() {
		pool.Exec(ctx, `INSERT INTO g7_branch_moves (branch_id, group_id, from_location_id, to_location_id) VALUES ($1, $2, $3, $4)`,
			ghost, w.group["G1"], original, copyLoc)
	}, func() { pool.Exec(ctx, `DELETE FROM g7_branch_moves WHERE branch_id = $1`, ghost) })
	if err := g7rehearsal.Reverse(ctx, pool, w.group["G1"], "f15-test"); err != nil {
		t.Fatal(err)
	}
	var badBranches int
	pool.QueryRow(ctx, `SELECT count(*) FROM branches b JOIN companies c ON c.id = b.company_id LEFT JOIN locations l ON l.id = b.location_id
		WHERE c.group_id = $1 AND (l.id IS NULL OR l.deleted_at IS NOT NULL OR l.group_id <> c.group_id)`, w.group["G1"]).Scan(&badBranches)
	if badBranches != 0 {
		t.Fatalf("%d branch(es) on a missing, deleted or other group's location", badBranches)
	}
	// Only the two screen requests can touch the admin's activity clock.
	// Keep the complete session fingerprint for every conversion/reversal above.
	screenAfter := g7State(t, pool)
	nowState, nowUsed := screenSession()
	if nowState != beforeState || nowUsed.Before(beforeUsed) {
		t.Fatal("session changed beyond the administrator's activity timestamp")
	}
	if nowUsed.After(beforeUsed) {
		if nowUsed.Before(stepStart) {
			t.Fatal("session touched before screen requests")
		}
		screenAfter["sessions"] = start["sessions"]
	}
	// The screens refuse the retired original as not found since the G7 build, so they add no entry.
	if diff := changed(start, screenAfter); len(diff) != 0 {
		t.Fatalf("after the clean reversal following the refusals: changed %v", diff)
	}
	var screenAudit, otherAudit int
	if err := pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE action IN ('group.location_updated', 'group.location_deleted') AND entity_id = $1),
		count(*) FILTER (WHERE action NOT LIKE 'g7.%' AND action NOT IN ('group.location_updated', 'group.location_deleted', 'auth.login'))
		FROM audit_log WHERE at >= $2`, original.String(), stepStart).Scan(&screenAudit, &otherAudit); err != nil {
		t.Fatal(err)
	}
	if screenAudit != 0 || otherAudit != 0 {
		t.Fatalf("audit during the refusals: %d location screen entries (want 0), %d others", screenAudit, otherAudit)
	}
	t.Log("after the edits were undone the reversal ran cleanly: every branch on an open location of its own group, every table equal to its start apart from an optional admin activity touch")

	// 8. Convert again and edit each company independently through the real API.
	if _, err := g7rehearsal.Convert(ctx, pool, w.group["G1"], g7rehearsal.Options{Actor: "f15-test"}); err != nil {
		t.Fatal(err)
	}
	ac, an, aa, aact, ag, aloc := branch(w.br["A-RNC"])
	// CODE-LOCK-01 (B04) reconciles B03's F15 step: a code is locked after creation, so Beta's
	// try to change its Ranchi code (RNC to RNB) is refused at the code field and changes nothing
	// at either company; the same edit without a new code saves the name, address and GSTIN. The
	// B03 record of Rajan's approval of independent per-company edits stands; only the code part
	// of the edit is now refused.
	bc0, bn0, ba0, bact0, bg0, bloc0 := branch(w.br["B-RNC"])
	rnb := map[string]any{"code": "RNB", "name": "Ranchi Fuel Depot", "kind": "head_office", "gstin": "20AAAAA0000A1ZG",
		"address": map[string]string{"line1": "7 Depot Road", "city": "Ranchi", "state": "Jharkhand", "postalCode": "834002"}}
	st, b := call(t, super, ts.URL, "PUT", fmt.Sprintf("/c/%s/admin/branches/%s", w.co["B"], w.br["B-RNC"]), rnb, nil)
	if st != 422 || !strings.Contains(string(b), `"code":"Code is locked after creation."`) {
		t.Fatalf("Beta's code change: %d %s", st, b)
	}
	if c, n, a, act, g, l := branch(w.br["B-RNC"]); c != bc0 || n != bn0 || a != ba0 || act != bact0 || g != bg0 || l != bloc0 {
		t.Fatalf("Beta's Ranchi changed by a refused code edit: %s %s %s", c, n, a)
	}
	if c2, n2, a2, act2, g2, l2 := branch(w.br["A-RNC"]); c2 != ac || n2 != an || a2 != aa || act2 != aact || g2 != ag || l2 != aloc {
		t.Fatalf("Alpha changed by Beta's refused code edit: %s %s %s", c2, n2, a2)
	}
	rnb["code"] = bc0
	editBranch(w.co["B"], w.br["B-RNC"], rnb)
	bc, bn, ba, _, bg, bloc := branch(w.br["B-RNC"])
	if bc != "RNC" || bn != "Ranchi Fuel Depot" || !strings.Contains(ba, "7 Depot Road") || bg != "20AAAAA0000A1ZG" || bloc == aloc {
		t.Fatalf("Beta's edit not saved: %s %s %s %s", bc, bn, ba, bg)
	}
	if c2, n2, a2, act2, g2, l2 := branch(w.br["A-RNC"]); c2 != ac || n2 != an || a2 != aa || act2 != aact || g2 != ag || l2 != aloc {
		t.Fatalf("Alpha changed by Beta's edit: %s %s %s", c2, n2, a2)
	}
	t.Log("Beta Fuels' try to change its Ranchi code (RNC to RNB) was refused (code locked) and changed nothing at either company; its name, address and GSTIN edit was saved; Alpha Traders' Ranchi branch is unchanged")
	// Same address: Alpha's two Palamu records (PLM and PLF) share one address and stay independent.
	pc1, pn1, pa1, _, _, _ := branch(w.br["A-PLM"])
	editBranch(w.co["A"], w.br["A-PLF"], map[string]any{"name": "Palamu Fertilizer Godown", "kind": "warehouse",
		"address": map[string]string{"line1": "5 Station Road", "city": "Palamu", "state": "Jharkhand", "postalCode": "822101"}})
	if c, n, a, _, _, _ := branch(w.br["A-PLM"]); c != pc1 || n != pn1 || a != pa1 {
		t.Fatal("Alpha's Palamu head office changed by an edit of its fertilizer location at the same address")
	}
	t.Log("same address: renaming Alpha's Palamu fertilizer location left its Palamu head office at the same address unchanged")
	// Status: reopen Beta's closed Daltonganj branch; Alpha's stays as it was.
	_, _, _, adAct, _, _ := branch(w.br["A-DTG"])
	editBranch(w.co["B"], w.br["B-DTG"], map[string]any{"name": "Daltonganj", "kind": "branch", "isActive": true,
		"address": map[string]string{"line1": "9 Bazaar", "city": "Daltonganj", "state": "Jharkhand", "postalCode": "822102"}})
	if _, _, _, act, _, _ := branch(w.br["B-DTG"]); !act {
		t.Fatal("Beta's Daltonganj not reopened")
	}
	if _, _, _, act, _, _ := branch(w.br["A-DTG"]); act != adAct {
		t.Fatal("Alpha's Daltonganj changed")
	}
	t.Log("status: reopening Beta's closed Daltonganj branch (an explicit action) left Alpha's Daltonganj unchanged")
	// Alpha's side: Alpha changes its Daltonganj code, name and address and closes it; Beta's
	// Daltonganj, just reopened, is unchanged.
	bdc, bdn, bda, bdAct, bdg, _ := branch(w.br["B-DTG"])
	adc0, adn0, ada0, adact0, _, _ := branch(w.br["A-DTG"])
	dta := map[string]any{"code": "DTA", "name": "Daltonganj Retail", "kind": "branch", "isActive": false,
		"address": map[string]string{"line1": "11 Bazaar", "city": "Daltonganj", "state": "Jharkhand", "postalCode": "822102"}}
	if st, b := call(t, super, ts.URL, "PUT", fmt.Sprintf("/c/%s/admin/branches/%s", w.co["A"], w.br["A-DTG"]), dta, nil); st != 422 ||
		!strings.Contains(string(b), `"code":"Code is locked after creation."`) {
		t.Fatalf("Alpha's code change: %d %s", st, b)
	}
	if c, n, a, act, _, _ := branch(w.br["A-DTG"]); c != adc0 || n != adn0 || a != ada0 || act != adact0 {
		t.Fatal("Alpha's Daltonganj changed by a refused code edit")
	}
	delete(dta, "code") // omitted keeps the stored code
	editBranch(w.co["A"], w.br["A-DTG"], dta)
	if c, n, a, act, _, _ := branch(w.br["A-DTG"]); c != "DTG" || n != "Daltonganj Retail" || !strings.Contains(a, "11 Bazaar") || act {
		t.Fatalf("Alpha's Daltonganj edit not saved: %s %s %s %v", c, n, a, act)
	}
	if c, n, a, act, g, _ := branch(w.br["B-DTG"]); c != bdc || n != bdn || a != bda || act != bdAct || g != bdg {
		t.Fatal("Beta's Daltonganj changed by Alpha's edit")
	}
	t.Log("Alpha Traders' try to change its Daltonganj code (DTG to DTA) was refused and changed nothing; with the code left out its name and address edit and the close were saved; Beta Fuels' Daltonganj is unchanged and still open")
	// Access: a branch grant at Beta's Ranchi gives nothing at Alpha's Ranchi.
	if st, b := call(t, super, ts.URL, "POST", fmt.Sprintf("/c/%s/admin/grants", w.co["B"]), map[string]any{"userId": w.user, "roleId": w.role,
		"level": "branch", "targetId": w.br["B-RNC"]}, nil); st != 201 && st != 200 {
		t.Fatalf("grant: %d %s", st, b)
	}
	uc := login(w.userEmail)
	st, b = call(t, uc, ts.URL, "GET", fmt.Sprintf("/c/%s/me/permissions", w.co["B"]), nil, nil)
	var perms struct {
		BranchPermissions map[string]any `json:"branchPermissions"`
	}
	json.Unmarshal(b, &perms)
	if st != 200 || perms.BranchPermissions[w.br["B-RNC"].String()] == nil || perms.BranchPermissions[w.br["A-RNC"].String()] != nil {
		t.Fatalf("Beta permissions: %d %s", st, b)
	}
	if st, b := call(t, uc, ts.URL, "GET", fmt.Sprintf("/c/%s/me/permissions", w.co["A"]), nil, nil); st != 403 {
		t.Fatalf("Alpha permissions for a Beta-only grant: %d %s", st, b)
	}
	t.Log("access: a branch grant at Beta's Ranchi opens that branch only; the same user is refused at Alpha (403)")
	if st, b := call(t, super, ts.URL, "POST", fmt.Sprintf("/c/%s/admin/grants", w.co["A"]), map[string]any{"userId": w.user, "roleId": w.role,
		"level": "branch", "targetId": w.br["A-PLF"]}, nil); st != 201 && st != 200 {
		t.Fatalf("grant at Alpha: %d %s", st, b)
	}
	permsOf := func(company uuid.UUID) map[string]any {
		st, b := call(t, uc, ts.URL, "GET", fmt.Sprintf("/c/%s/me/permissions", company), nil, nil)
		var p struct {
			BranchPermissions map[string]any `json:"branchPermissions"`
		}
		if st != 200 || json.Unmarshal(b, &p) != nil {
			t.Fatalf("permissions %s: %d %s", company, st, b)
		}
		return p.BranchPermissions
	}
	pa, pb := permsOf(w.co["A"]), permsOf(w.co["B"])
	if len(pa) != 1 || pa[w.br["A-PLF"].String()] == nil || len(pb) != 1 || pb[w.br["B-RNC"].String()] == nil {
		t.Fatalf("branch permissions after Alpha's grant: Alpha %v, Beta %v", pa, pb)
	}
	t.Log("access: a later grant at Alpha's Palamu fertilizer location opens only that branch at Alpha; the user's Beta access is unchanged")
	var otherGrants int
	pool.QueryRow(ctx, `SELECT count(*) FROM role_assignments WHERE branch_id = $1`, w.br["A-RNC"]).Scan(&otherGrants)
	if otherGrants != 1 {
		t.Fatalf("Alpha's Ranchi grants changed: %d", otherGrants)
	}

	// 9. Codes: unique per company, closed codes reserved (database rule after conversion).
	try := func(company uuid.UUID, code string) error {
		_, err := pool.Exec(ctx, `INSERT INTO locations (id, group_id, code, name, company_id) VALUES ($1, $2, $3, 'Synthetic code check', $4)`,
			uuid.New(), w.group["G1"], code, company)
		return err
	}
	// Since CODE-LOCK-01 a new location code is exactly 4 letters or digits, so the old 3-letter
	// codes cannot be added again at all (code_format) ...
	for _, c := range []struct {
		co   string
		code string
	}{{"B", "GYA"}, {"A", "RNC"}, {"B", "PLM"}} {
		if err := try(w.co[c.co], c.code); err == nil || !strings.Contains(err.Error(), "must match") {
			t.Fatalf("new 3-letter code %s accepted: %v", c.code, err)
		}
	}
	// ... and with codes that meet the rule the rehearsed G7 rule holds: unique per company, a
	// closed (deleted) code stays reserved, and another company may use the same code.
	if err := try(w.co["B"], "PLM1"); err != nil {
		t.Fatalf("Beta could not add PLM1: %v", err)
	}
	if err := try(w.co["A"], "PLM1"); err != nil {
		t.Fatalf("Alpha could not use Beta's code PLM1: %v", err)
	}
	if err := try(w.co["B"], "PLM1"); err == nil || !strings.Contains(err.Error(), "already in use") {
		t.Fatalf("Beta reused its own code PLM1: %v", err)
	}
	pool.Exec(ctx, `UPDATE locations SET deleted_at = now() WHERE name = 'Synthetic code check' AND company_id = $1`, w.co["B"])
	if err := try(w.co["B"], "plm1 "); err == nil {
		t.Fatal("Beta reused its closed code PLM1 (compared trimmed and case-insensitively)")
	}
	pool.Exec(ctx, `DELETE FROM locations WHERE name = 'Synthetic code check'`)
	t.Log("codes: new 3-letter codes (GYA, RNC, PLM) are refused by the CODE-LOCK-01 rule; with 4-character codes Beta cannot reuse its own or its closed PLM1, and Alpha may use PLM1 (unique per company)")

	// 10. A reversal after edits is refused with nothing changed.
	edited := g7State(t, pool)
	err = g7rehearsal.Reverse(ctx, pool, w.group["G1"], "f15-test")
	var ed g7rehearsal.ErrEdited
	if !errors.As(err, &ed) {
		t.Fatalf("reversal after edits: %v", err)
	}
	expectState(t, pool, edited, "after the refused reversal")
	t.Logf("reversal after edits refused, nothing changed: %s", strings.ReplaceAll(err.Error(), "\n", " "))

	// 11. The G7 build (00071): the screens keep every company's locations its own.
	callOut := func(method, path string, body, out any) (int, []byte) {
		t.Helper()
		st, b := call(t, super, ts.URL, method, path, body, nil)
		if out != nil && st < 300 {
			if err := json.Unmarshal(b, out); err != nil {
				t.Fatalf("%s %s: %v %s", method, path, err, b)
			}
		}
		return st, b
	}
	addr := map[string]string{"line1": "1 New Road", "city": "Ranchi", "state": "Jharkhand", "postalCode": "834001"}
	owner := func(loc uuid.UUID) string {
		t.Helper()
		var co *uuid.UUID
		if err := pool.QueryRow(ctx, `SELECT company_id FROM locations WHERE id = $1`, loc).Scan(&co); err != nil {
			t.Fatal(err)
		}
		if co == nil {
			return "none"
		}
		return co.String()
	}
	addBranch := func(company uuid.UUID, code string) (int, uuid.UUID, []byte) {
		t.Helper()
		var out struct {
			ID uuid.UUID `json:"id"`
		}
		st, b := callOut("POST", fmt.Sprintf("/c/%s/admin/branches", company),
			map[string]any{"code": code, "name": "Synthetic " + code, "kind": "branch", "address": addr}, &out)
		return st, out.ID, b
	}
	// The same new code at two companies: each gets its own location.
	stA, brA, b := addBranch(w.co["A"], "NEW1")
	if stA != 201 {
		t.Fatalf("Alpha NEW1: %d %s", stA, b)
	}
	stB, brB, b := addBranch(w.co["B"], "NEW1")
	if stB != 201 {
		t.Fatalf("Beta NEW1: %d %s", stB, b)
	}
	_, _, _, _, _, locA := branch(brA)
	_, _, _, _, _, locB := branch(brB)
	if locA == locB || owner(locA) != w.co["A"].String() || owner(locB) != w.co["B"].String() {
		t.Fatalf("NEW1 locations: Alpha %s (%s), Beta %s (%s)", locA, owner(locA), locB, owner(locB))
	}
	if st, _, b := addBranch(w.co["A"], "NEW1"); st != 422 || !strings.Contains(string(b), `"code"`) {
		t.Fatalf("Alpha NEW1 twice: %d %s", st, b)
	}
	editBranch(w.co["B"], brB, map[string]any{"name": "Beta New Depot", "kind": "branch", "address": map[string]string{"line1": "2 Depot Road", "city": "Ranchi", "state": "Jharkhand", "postalCode": "834002"}})
	if _, n, a, _, _, _ := branch(brA); n != "Synthetic NEW1" || !strings.Contains(a, "1 New Road") {
		t.Fatalf("Alpha's NEW1 changed by Beta's edit: %s %s", n, a)
	}
	t.Log("build: Alpha and Beta both added NEW1, each on its own location; Alpha cannot add NEW1 twice; Beta's edit left Alpha's NEW1 as it was")

	// A location added for two companies is two independent rows; another company cannot join one.
	var created struct {
		IDs []uuid.UUID `json:"ids"`
	}
	if st, b := callOut("POST", groupPath("/locations"), map[string]any{"code": "TWO1", "name": "Synthetic Two", "address": addr,
		"companyIds": []uuid.UUID{w.co["A"], w.co["B"]}}, &created); st != 201 || len(created.IDs) != 2 {
		t.Fatalf("location for two companies: %d %s", st, b)
	}
	owners := map[string]bool{owner(created.IDs[0]): true, owner(created.IDs[1]): true}
	if !owners[w.co["A"].String()] || !owners[w.co["B"].String()] {
		t.Fatalf("TWO1 owners: %v", owners)
	}
	aTwo := created.IDs[0]
	if owner(aTwo) != w.co["A"].String() {
		aTwo = created.IDs[1]
	}
	if st, b := callOut("PUT", groupPath("/locations/"+aTwo.String()+"/companies"), map[string]any{"companyIds": []uuid.UUID{w.co["A"], w.co["B"]}}, nil); st != 422 ||
		!strings.Contains(string(b), "companyIds") {
		t.Fatalf("Beta added to Alpha's TWO1: %d %s", st, b)
	}
	var groupOut struct {
		Locations []struct {
			ID        uuid.UUID  `json:"id"`
			CompanyID *uuid.UUID `json:"companyId"`
		} `json:"locations"`
	}
	if st, b := callOut("GET", groupPath("/"), nil, &groupOut); st != 200 {
		t.Fatalf("group: %d %s", st, b)
	}
	listed := map[uuid.UUID]*uuid.UUID{}
	for _, l := range groupOut.Locations {
		listed[l.ID] = l.CompanyID
	}
	if _, ok := listed[original]; ok {
		t.Fatal("the retired Ranchi original is listed")
	}
	if c := listed[aTwo]; c == nil || *c != w.co["A"] {
		t.Fatalf("Alpha's TWO1 listed with company %v", c)
	}
	t.Log("build: TWO1 for Alpha and Beta made two independent rows; adding Beta to Alpha's is refused; the group list shows each owner and no retired original")

	// An unassigned location goes to the first company that takes it, and only to that one.
	var una struct {
		ID uuid.UUID `json:"id"`
	}
	if st, b := callOut("POST", groupPath("/locations"), map[string]any{"code": "UNA1", "name": "Synthetic Unassigned", "address": addr,
		"companyIds": []uuid.UUID{}}, &una); st != 201 || owner(una.ID) != "none" {
		t.Fatalf("unassigned location: %d %s", st, b)
	}
	openLocs := func(company uuid.UUID) []uuid.UUID {
		rows, err := pool.Query(ctx, `SELECT location_id FROM branches WHERE company_id = $1 AND is_active`, company)
		if err != nil {
			t.Fatal(err)
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			t.Fatal(err)
		}
		return ids
	}
	if st, b := callOut("PUT", groupPath(fmt.Sprintf("/companies/%s/locations", w.co["A"])), map[string]any{"locationIds": append(openLocs(w.co["A"]), una.ID)}, nil); st != 204 {
		t.Fatalf("Alpha takes UNA1: %d %s", st, b)
	}
	if owner(una.ID) != w.co["A"].String() {
		t.Fatalf("UNA1 owner after Alpha took it: %s", owner(una.ID))
	}
	betaBefore := openLocs(w.co["B"])
	if st, b := callOut("PUT", groupPath(fmt.Sprintf("/companies/%s/locations", w.co["B"])), map[string]any{"locationIds": append(betaBefore, una.ID)}, nil); st != 422 {
		t.Fatalf("Beta takes Alpha's UNA1: %d %s", st, b)
	}
	if len(openLocs(w.co["B"])) != len(betaBefore) {
		t.Fatal("Beta's open locations changed by a refused change")
	}
	t.Log("build: an unassigned location became Alpha's when Alpha took it; Beta's try to take it was refused and changed nothing")

	// A new company may start at an unassigned location, never at another company's.
	var typ uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT business_type_id FROM company_business_types WHERE company_id = $1 AND is_primary`, w.co["A"]).Scan(&typ); err != nil {
		t.Fatal(err)
	}
	var una2 struct {
		ID uuid.UUID `json:"id"`
	}
	if st, b := callOut("POST", groupPath("/locations"), map[string]any{"code": "UNA2", "name": "Synthetic Unassigned Two", "address": addr,
		"companyIds": []uuid.UUID{}}, &una2); st != 201 {
		t.Fatalf("second unassigned location: %d %s", st, b)
	}
	newCompany := func(code string, loc uuid.UUID) (int, []byte) {
		return callOut("POST", groupPath("/companies"), map[string]any{"code": code, "shortName": "Synthetic " + code,
			"legalName": "Synthetic " + code + " Private Limited", "taxId": "", "fiscalYearStart": 4, "typeIds": []string{typ.String()},
			"primaryTypeId": typ.String(), "headOffice": map[string]any{"locationId": loc}}, nil)
	}
	if st, b := newCompany("ZETA", locA); st != 422 || !strings.Contains(string(b), "headOffice.locationId") {
		t.Fatalf("new company at Alpha's location: %d %s", st, b)
	}
	if st, b := newCompany("ETAC", una2.ID); st != 201 {
		t.Fatalf("new company at an unassigned location: %d %s", st, b)
	}
	var etac uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT id FROM companies WHERE code = 'ETAC'`).Scan(&etac); err != nil {
		t.Fatal(err)
	}
	if owner(una2.ID) != etac.String() || owner(locA) != w.co["A"].String() {
		t.Fatalf("owners after the new company: UNA2 %s, Alpha NEW1 %s", owner(una2.ID), owner(locA))
	}
	t.Log("build: a new company could not start at Alpha's location; it started at an unassigned one, which became its own")
}

const g7Password = "Synthetic-G7-Pass-1"

type g7World struct {
	group      map[string]uuid.UUID
	co         map[string]uuid.UUID
	coName     map[string]string
	br         map[string]uuid.UUID
	superEmail string
	userEmail  string
	user, role uuid.UUID
}

// seedG7World makes the synthetic example of docs/G7_LOCATIONS_DESIGN.md section 4 in group G1,
// a second group G2 with its own shared location, and a group G3 with an ambiguous record of each
// kind. Synthetic names only.
func seedG7World(t *testing.T, pool *pgxpool.Pool) g7World {
	t.Helper()
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	w := g7World{group: map[string]uuid.UUID{}, co: map[string]uuid.UUID{}, coName: map[string]string{}, br: map[string]uuid.UUID{}}
	// The world stands for data made before CODE-LOCK-01 (3-letter location codes such as RNC, as
	// in Rajan's own branches), so its rows go in with the new-code check off; see withLegacyCodes.
	types := map[string]uuid.UUID{}
	locs := map[string]uuid.UUID{}
	withLegacyCodes(t, pool, func() {
		for _, g := range []struct{ key, code, name string }{{"G1", "SYN", "Synthetic Group"}, {"G2", "SYN2", "Second Synthetic Group"}, {"G3", "SYN3", "Ambiguous Synthetic Group"}} {
			w.group[g.key] = uuid.New()
			exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, $3)`, w.group[g.key], g.code, g.name)
			cat, sub := uuid.New(), uuid.New()
			exec(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRD', 'Trading and fuels')`, cat, w.group[g.key])
			exec(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'GEN', 'General')`, sub, cat)
			for _, ty := range []string{"Trading", "Petroleum", "Fertilizer"} {
				id := uuid.New()
				types[g.key+ty] = id
				exec(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, $3, $4)`, id, sub, strings.ToUpper(ty[:3]), ty)
			}
		}
		for _, c := range []struct{ key, group, code, name, primary, other string }{
			{"A", "G1", "ALPHA", "Alpha Traders", "Trading", "Fertilizer"},
			{"B", "G1", "BETA", "Beta Fuels", "Petroleum", ""},
			{"C", "G2", "GAMMA", "Gamma Stores", "Trading", ""},
			{"D", "G2", "DELTA", "Delta Agro", "Fertilizer", ""},
			{"E", "G3", "EPS", "Epsilon Mills", "Trading", ""},
		} {
			w.co[c.key], w.coName[c.key] = uuid.New(), c.name
			insertCompany(t, pool, w.co[c.key], w.group[c.group], c.code, c.name, types[c.group+c.primary])
			exec(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('admin', 'inventory')`, w.co[c.key])
			if c.other != "" {
				exec(`INSERT INTO company_business_types (company_id, business_type_id) VALUES ($1, $2)`, w.co[c.key], types[c.group+c.other])
			}
		}
		addr := func(line, city, pin string) string {
			b, _ := json.Marshal(map[string]string{"line1": line, "line2": "", "city": city, "state": "Jharkhand", "postalCode": pin})
			return string(b)
		}
		for _, l := range []struct{ key, group, code, name, addr string }{
			{"L1", "G1", "RNC", "Ranchi", addr("1 Main Road", "Ranchi", "834001")},
			{"L2", "G1", "PLM", "Palamu", addr("5 Station Road", "Palamu", "822101")},
			{"L3", "G1", "PLF", "Palamu Fertilizer", addr("5 Station Road", "Palamu", "822101")},
			{"L4", "G1", "DTG", "Daltonganj", addr("9 Bazaar", "Daltonganj", "822102")},
			{"L5", "G1", "GYA", "Gaya", addr("3 Ring Road", "Gaya", "823001")},
			{"L6", "G1", "HZB", "Hazaribagh", addr("2 Lake Road", "Hazaribagh", "825301")},
			{"M1", "G2", "RNC", "Ranchi", addr("1 Main Road", "Ranchi", "834001")},
			{"N1", "G3", "BKR", "Bokaro", addr("4 Sector Road", "Bokaro", "827001")},
			{"N2", "G3", "JSR", "Jamshedpur", addr("6 Steel Road", "Jamshedpur", "831001")},
		} {
			locs[l.key] = uuid.New()
			exec(`INSERT INTO locations (id, group_id, code, name, address) VALUES ($1, $2, $3, $4, $5)`, locs[l.key], w.group[l.group], l.code, l.name, l.addr)
		}
		for _, b := range []struct {
			key, co, loc, kind, ty string
			active                 bool
		}{
			{"A-RNC", "A", "L1", "branch", "Trading", true},
			{"B-RNC", "B", "L1", "head_office", "Petroleum", true},
			{"A-PLM", "A", "L2", "head_office", "Trading", true},
			{"A-PLF", "A", "L3", "warehouse", "Fertilizer", true},
			{"A-DTG", "A", "L4", "branch", "Trading", true},
			{"B-DTG", "B", "L4", "branch", "Petroleum", false},
			{"B-GYA", "B", "L5", "branch", "Petroleum", false},
			{"C-RNC", "C", "M1", "branch", "Trading", true},
			{"D-RNC", "D", "M1", "branch", "Fertilizer", true},
			{"E-BKR", "E", "N1", "branch", "Trading", true},
			{"E-JSR", "E", "N2", "branch", "Trading", true},
		} {
			w.br[b.key] = uuid.New()
			group := map[string]string{"A": "G1", "B": "G1", "C": "G2", "D": "G2", "E": "G3"}[b.co]
			exec(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address, is_active)
				SELECT $1, $2, l.id, l.code, l.name, $3, l.address, $4 FROM locations l WHERE l.id = $5`, w.br[b.key], w.co[b.co], b.kind, b.active, locs[b.loc])
			exec(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) VALUES ($1, $2, $3)`, w.br[b.key], w.co[b.co], types[group+b.ty])
			exec(`INSERT INTO number_series (company_id, branch_id, doc_type, fiscal_year, next_no) VALUES ($1, $2, 'sales_invoice', 2026, 17)`, w.co[b.co], w.br[b.key])
		}
	})
	// Ambiguous records in G3: a drifted branch name and a deleted location still in use.
	exec(`UPDATE branches SET name = 'Bokaro Old Name' WHERE id = $1`, w.br["E-BKR"])
	exec(`UPDATE locations SET deleted_at = now() WHERE id = $1`, locs["N2"])

	hash, err := auth.HashPassword(g7Password)
	if err != nil {
		t.Fatal(err)
	}
	super, user := uuid.New(), uuid.New()
	w.superEmail, w.userEmail, w.user = "g7.super@example.invalid", "g7.user@example.invalid", user
	exec(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, $2, 'Synthetic G7 admin', $3, true)`, super, w.superEmail, hash)
	exec(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Synthetic G7 user', $3)`, user, w.userEmail, hash)
	w.role = uuid.New()
	exec(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, 'G7VIEW', 'Synthetic viewer')`, w.role, w.group["G1"])
	exec(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = 'inventory.item' AND a.code = 'VIEW'`, w.role)
	// History: a past grant at Alpha's Ranchi and at Beta's closed Gaya branch.
	other := uuid.New()
	exec(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, 'g7.past@example.invalid', 'Synthetic past user', $2)`, other, hash)
	exec(`INSERT INTO role_assignments (id, user_id, role_id, branch_id) VALUES ($1, $2, $3, $4), ($5, $2, $3, $6)`,
		uuid.New(), other, w.role, w.br["A-RNC"], uuid.New(), w.br["B-GYA"])
	// History: posted invoices and stock at Beta's closed Gaya branch and at Beta's Ranchi branch,
	// which the split repoints to a new location (Correction Round 1 of PR #42, finding 4).
	cust, item := uuid.New(), uuid.New()
	exec(`INSERT INTO customers (id, company_id, code, name, state_code, address) VALUES ($1, $2, 'SYNC1', 'Synthetic Customer', '20', '{"city": "Gaya"}')`, cust, w.co["B"])
	exec(`INSERT INTO items (id, company_id, code, name, hsn_code, unit, sale_price, gst_rate) VALUES ($1, $2, 'SYNLUB', 'Synthetic Lubricant', '2710', 'LTR', 20, 18)`, item, w.co["B"])
	for _, h := range g7HistorySeed {
		inv := uuid.NewSHA1(uuid.NameSpaceOID, []byte(h.invoiceNo))
		exec(`INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_no, invoice_date, due_date, customer_id, customer,
				place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by, posted_by, posted_at)
			VALUES ($1, $2, $3, $4, $5, $6, $6::date + 30, $7, '{"name": "Synthetic Customer"}', '20', 'intra', $8, $9, $9, 0, 0, $10, 'posted', $11, $11, $6::date)`,
			inv, w.co["B"], w.br[h.branch], types["G1Petroleum"], h.invoiceNo, h.date, cust, h.subtotal, h.tax, h.total, super)
		exec(`INSERT INTO sales_invoice_lines (invoice_id, line_no, company_id, item_id, description, hsn_code, quantity, unit, rate, taxable, gst_rate, cgst, sgst, igst, total)
			VALUES ($1, 1, $2, $3, 'Synthetic Lubricant', '2710', $4, 'LTR', $5, $6, 18, $7, $7, 0, $8)`, inv, w.co["B"], item, h.qty, h.rate, h.subtotal, h.tax, h.total)
		exec(`INSERT INTO stock_moves (company_id, branch_id, item_id, move_date, doc_type, doc_id, doc_no, line_no, qty, rate, narration, created_by)
			VALUES ($1, $2, $3, $4::date - 10, 'inventory.stock_adjustment', $5, $6, 1, $7, $8, 'Synthetic opening stock', $9)`,
			w.co["B"], w.br[h.branch], item, h.date, uuid.NewSHA1(uuid.NameSpaceOID, []byte("open-"+h.invoiceNo)), "OPEN-"+h.invoiceNo, h.opening, h.rate, super)
		exec(`INSERT INTO stock_moves (company_id, branch_id, item_id, move_date, doc_type, doc_id, doc_no, line_no, qty, rate, narration, created_by)
			VALUES ($1, $2, $3, $4, 'sales.invoice', $5, $6, 1, -($7::numeric), $8, 'Synthetic Customer', $9)`, w.co["B"], w.br[h.branch], item, h.date, inv, h.invoiceNo, h.qty, h.rate, super)
	}
	return w
}

// g7HistorySeed is the synthetic history of Beta's closed Gaya branch and its Ranchi branch.
var g7HistorySeed = []struct {
	branch, invoiceNo, date         string
	qty, rate, subtotal, tax, total string
	opening                         string
}{
	{"B-GYA", "GYA/2526/0007", "2026-01-15", "50.000", "20.00", "1000.00", "90.00", "1180.00", "200.000"},
	{"B-RNC", "RNC/2627/0003", "2026-05-10", "12.500", "96.00", "1200.00", "108.00", "1416.00", "100.000"},
}

// g7History lists, in plain words, Beta's invoices and stock at the two branches with their company,
// branch, document ids, amounts, quantities, links and the branch's status, so that the test can
// compare them before and after each step and against the values that were seeded.
func g7History(t *testing.T, pool *pgxpool.Pool, w g7World) []string {
	t.Helper()
	rows, err := pool.Query(context.Background(), `
		SELECT concat_ws(' ', i.invoice_no, 'company', co.code, 'branch', b.code, CASE WHEN b.is_active THEN 'open' ELSE 'closed' END,
		         'branch-company-match', b.company_id = i.company_id, 'id', i.id, 'date', i.invoice_date, i.status,
		         'subtotal', i.subtotal, 'tax', i.cgst + i.sgst, 'total', i.total, 'line', l.quantity, l.unit, 'x', l.rate, '=', l.total,
		         'stock', (SELECT string_agg(concat_ws(':', m.doc_type, m.doc_no, m.qty, m.doc_id = i.id OR m.doc_no = 'OPEN-' || i.invoice_no, m.branch_id = i.branch_id), ' ' ORDER BY m.move_date)
		                     FROM stock_moves m WHERE m.company_id = i.company_id AND (m.doc_id = i.id OR m.doc_no = 'OPEN-' || i.invoice_no)),
		         'balance', (SELECT sum(m.qty) FROM stock_moves m WHERE m.branch_id = i.branch_id AND m.item_id = l.item_id))
		  FROM sales_invoices i JOIN sales_invoice_lines l ON l.invoice_id = i.id JOIN branches b ON b.id = i.branch_id JOIN companies co ON co.id = i.company_id
		 WHERE i.branch_id IN ($1, $2) ORDER BY i.invoice_no`, w.br["B-GYA"], w.br["B-RNC"])
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// expectHistory checks g7History against the seeded values.
func expectHistory(t *testing.T, pool *pgxpool.Pool, w g7World, when string) []string {
	t.Helper()
	got := g7History(t, pool, w)
	want := []string{
		"GYA/2526/0007 company BETA branch GYA closed branch-company-match t id " + uuid.NewSHA1(uuid.NameSpaceOID, []byte("GYA/2526/0007")).String() +
			" date 2026-01-15 posted subtotal 1000.00 tax 180.00 total 1180.00 line 50.000 LTR x 20.00 = 1180.00" +
			" stock inventory.stock_adjustment:OPEN-GYA/2526/0007:200.000:t:t sales.invoice:GYA/2526/0007:-50.000:t:t balance 150.000",
		"RNC/2627/0003 company BETA branch RNC open branch-company-match t id " + uuid.NewSHA1(uuid.NameSpaceOID, []byte("RNC/2627/0003")).String() +
			" date 2026-05-10 posted subtotal 1200.00 tax 216.00 total 1416.00 line 12.500 LTR x 96.00 = 1416.00" +
			" stock inventory.stock_adjustment:OPEN-RNC/2627/0003:100.000:t:t sales.invoice:RNC/2627/0003:-12.500:t:t balance 87.500",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("%s: invoice and stock history\n got: %v\nwant: %v", when, got, want)
	}
	return got
}

// g7State fingerprints the schema and every table, leaving out only the rehearsal's own audit entries.
func g7State(t *testing.T, pool *pgxpool.Pool) map[string]string {
	t.Helper()
	ctx := context.Background()
	s := snapshot(t, pool)
	delete(s, "audit_log")
	var a, schema string
	if err := pool.QueryRow(ctx, `SELECT COALESCE(md5(string_agg(x::text, ',' ORDER BY x.id)), '') FROM audit_log x WHERE action NOT LIKE 'g7.%'`).Scan(&a); err != nil {
		t.Fatal(err)
	}
	s["audit_log (without g7 entries)"] = a
	if err := pool.QueryRow(ctx, `SELECT md5(concat(
		(SELECT string_agg(format('%s.%s %s %s %s', table_name, column_name, data_type, is_nullable, column_default), ',' ORDER BY table_name, ordinal_position)
		   FROM information_schema.columns WHERE table_schema = 'public'),
		(SELECT string_agg(indexdef, ',' ORDER BY indexdef) FROM pg_indexes WHERE schemaname = 'public'),
		(SELECT string_agg(conname || ' ' || pg_get_constraintdef(oid), ',' ORDER BY conname) FROM pg_constraint WHERE connamespace = 'public'::regnamespace)))`).Scan(&schema); err != nil {
		t.Fatal(err)
	}
	s["schema"] = schema
	return s
}

func expectState(t *testing.T, pool *pgxpool.Pool, want map[string]string, when string) {
	t.Helper()
	if diff := changed(want, g7State(t, pool)); len(diff) > 0 {
		t.Fatalf("%s: changed %v", when, diff)
	}
}

// g7Fingerprints fingerprints what the conversion must not change.
func g7Fingerprints(t *testing.T, pool *pgxpool.Pool, w g7World) map[string]string {
	t.Helper()
	ctx := context.Background()
	out := map[string]string{}
	q := map[string]string{
		"branch ids":                   `SELECT md5(string_agg(id::text, ',' ORDER BY id)) FROM branches`,
		"branch rows without location": `SELECT md5(string_agg(concat_ws('|', id, company_id, code, name, kind, address, is_active, gstin), ',' ORDER BY id)) FROM branches`,
		"second group": `SELECT md5(concat((SELECT string_agg(concat_ws('|', l.id, l.code, l.name, l.address), ',' ORDER BY l.id) FROM locations l WHERE group_id = '` + w.group["G2"].String() + `'),
			(SELECT string_agg(b::text, ',' ORDER BY b.id) FROM branches b JOIN companies c ON c.id = b.company_id WHERE c.group_id = '` + w.group["G2"].String() + `')))`,
		"ambiguous group": `SELECT md5(concat((SELECT string_agg(concat_ws('|', l.id, l.code, l.name, l.address, l.deleted_at), ',' ORDER BY l.id) FROM locations l WHERE group_id = '` + w.group["G3"].String() + `'),
			(SELECT string_agg(b::text, ',' ORDER BY b.id) FROM branches b JOIN companies c ON c.id = b.company_id WHERE c.group_id = '` + w.group["G3"].String() + `')))`,
		"audit before conversion": `SELECT md5(string_agg(x::text, ',' ORDER BY x.id)) FROM audit_log x WHERE action NOT LIKE 'g7.%'`,
	}
	for k, s := range q {
		var v *string
		if err := pool.QueryRow(ctx, s).Scan(&v); err != nil {
			t.Fatalf("%s: %v", k, err)
		}
		if v != nil {
			out[k] = *v
		}
	}
	var refs []string
	rows, err := pool.Query(ctx, `SELECT c.conrelid::regclass::text, a.attname FROM pg_constraint c JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = c.conkey[1]
		WHERE c.confrelid = 'branches'::regclass AND c.contype = 'f' ORDER BY 1, 2`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var tb, col string
		rows.Scan(&tb, &col)
		refs = append(refs, tb)
	}
	rows.Close()
	snap := snapshot(t, pool)
	var all, biz []string
	for _, tb := range refs {
		all = append(all, tb+"="+snap[tb])
	}
	out["references to branches"] = strings.Join(all, ",")
	for k, v := range snap {
		if k != "locations" && k != "branches" && k != "audit_log" && !strings.HasPrefix(k, "g7_") {
			biz = append(biz, k+"="+v)
		}
	}
	sort.Strings(biz)
	out["business tables"] = strings.Join(biz, ",")
	return out
}
