package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/config"
	"spjerp/internal/release"
	"spjerp/internal/testdb"
)

// TestHierarchyNodeRaces (F16, Correction Round 1 of PR #42, finding 5) races a create of a child
// against a soft delete of its parent through the real API, for category/sub-category and
// sub-category/type, in both orders, on a fresh database it creates on the disposable test server
// and drops afterwards. The parents are unassigned (no company uses them), so the company-based
// commit check has nothing to check and only the row locks inside the two transactions can keep
// the chain valid.
//
// The two requests are put in a fixed order with a third connection that holds a SHARE lock on
// audit_log: both requests write their audit entry last, inside their transaction, so the first one
// stops there holding everything it locked, and the second is started only once the first is
// waiting. The test then waits until the second is waiting too (on the first one's row lock, or on
// the audit lock where nothing serializes them), and releases the gate.
//
// Each run must end with no active child under a deleted parent: either the delete is refused
// (409 in_use, the child exists) or the create is refused (422 on parentId, no row written), with
// the deleted parent kept as history and one audit entry per change that committed.
func TestHierarchyNodeRaces(t *testing.T) {
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	ctx := context.Background()
	su, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer su.Close(ctx)
	name := "f16_race_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	if _, err := su.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	defer su.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "F16 hierarchy races"}); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "f16-hierarchy-race-secret-0123456789abcdef")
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
	jar, _ := cookiejar.New(nil)
	super := &http.Client{Jar: jar}
	if st, body := call(t, super, ts.URL, "POST", "/auth/login", map[string]string{"email": w.superEmail, "password": g7Password}, nil); st != 200 {
		t.Fatalf("login: %d %s", st, body)
	}
	base := fmt.Sprintf("%s/api/v1/c/%s/admin/group", ts.URL, w.co["A"])
	// send is safe to run in a goroutine: it reports errors instead of failing the test.
	send := func(method, path string, body any) (int, string, error) {
		var rd io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rd = bytes.NewReader(b)
		}
		req, err := http.NewRequest(method, base+path, rd)
		if err != nil {
			return 0, "", err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Requested-With", "XMLHttpRequest")
		resp, err := super.Do(req)
		if err != nil {
			return 0, "", err
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b), nil
	}
	type result struct {
		status int
		body   string
		err    error
	}
	start := func(method, path string, body any) chan result {
		ch := make(chan result, 1)
		go func() {
			st, b, err := send(method, path, body)
			ch <- result{st, b, err}
		}()
		return ch
	}
	waiting := func(n int, what string) {
		t.Helper()
		deadline := time.Now().Add(15 * time.Second)
		for {
			var c int
			if err := su.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname = $1 AND wait_event_type = 'Lock'`, name).Scan(&c); err != nil {
				t.Fatal(err)
			}
			if c >= n {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: %d request(s) waiting, want %d", what, c, n)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	newNode := func(level string, parent *uuid.UUID, code string) uuid.UUID {
		t.Helper()
		body := map[string]any{"level": level, "code": code, "name": "Synthetic " + code}
		if parent != nil {
			body["parentId"] = parent
		}
		st, b, err := send("POST", "/nodes", body)
		if err != nil || st != 201 {
			t.Fatalf("create %s %s: %d %s %v", level, code, st, b, err)
		}
		var out struct {
			ID uuid.UUID `json:"id"`
		}
		json.Unmarshal([]byte(b), &out)
		return out.ID
	}
	var category uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT id FROM business_categories WHERE group_id = $1 AND deleted_at IS NULL LIMIT 1`, w.group["G1"]).Scan(&category); err != nil {
		t.Fatal(err)
	}
	invalidChains := func() int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM business_sub_categories s JOIN business_categories k ON k.id = s.category_id
			  WHERE s.deleted_at IS NULL AND k.deleted_at IS NOT NULL) +
			(SELECT count(*) FROM business_types ty JOIN business_sub_categories s ON s.id = ty.sub_category_id
			   JOIN business_categories k ON k.id = s.category_id
			  WHERE ty.deleted_at IS NULL AND (s.deleted_at IS NOT NULL OR k.deleted_at IS NOT NULL))`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := invalidChains(); n != 0 {
		t.Fatalf("seed has %d invalid chain(s)", n)
	}

	cases := []struct{ parentLevel, childLevel, table string }{
		{"category", "subCategory", "business_categories"},
		{"subCategory", "type", "business_sub_categories"},
	}
	run := 0
	for _, c := range cases {
		for _, order := range []string{"create first", "delete first"} {
			run++
			name := fmt.Sprintf("%s delete and %s create, %s", c.parentLevel, c.childLevel, order)
			var parent uuid.UUID
			if c.parentLevel == "category" {
				parent = newNode("category", nil, fmt.Sprintf("RACE_CAT_%d", run))
			} else {
				parent = newNode("subCategory", &category, fmt.Sprintf("RACE_SUB_%d", run))
			}
			childCode := fmt.Sprintf("RACE_CHILD_%d", run)
			var auditBefore int
			pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action IN ('group.node_created', 'group.node_deleted')`).Scan(&auditBefore)

			gate, err := pgx.Connect(ctx, dbURL)
			if err != nil {
				t.Fatal(err)
			}
			gtx, err := gate.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := gtx.Exec(ctx, `LOCK TABLE audit_log IN SHARE MODE`); err != nil {
				t.Fatal(err)
			}
			create := func() chan result {
				return start("POST", "/nodes", map[string]any{"level": c.childLevel, "parentId": parent, "code": childCode, "name": "Synthetic race child"})
			}
			del := func() chan result { return start("DELETE", "/nodes/"+c.parentLevel+"/"+parent.String(), nil) }
			var cr, dr chan result
			if order == "create first" {
				cr = create()
				waiting(1, name+": create holding its locks")
				dr = del()
			} else {
				dr = del()
				waiting(1, name+": delete holding its locks")
				cr = create()
			}
			waiting(2, name+": both requests in flight")
			if err := gtx.Rollback(ctx); err != nil {
				t.Fatal(err)
			}
			gate.Close(ctx)
			cres, dres := <-cr, <-dr
			if cres.err != nil || dres.err != nil {
				t.Fatalf("%s: %v %v", name, cres.err, dres.err)
			}
			var childRows, childLive int
			var parentDeleted bool
			pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE deleted_at IS NULL) FROM `+map[string]string{"subCategory": "business_sub_categories", "type": "business_types"}[c.childLevel]+` WHERE code = $1`, childCode).Scan(&childRows, &childLive)
			if err := pool.QueryRow(ctx, `SELECT deleted_at IS NOT NULL FROM `+c.table+` WHERE id = $1`, parent).Scan(&parentDeleted); err != nil {
				t.Fatalf("%s: parent row gone (history lost): %v", name, err)
			}
			var auditAfter int
			pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action IN ('group.node_created', 'group.node_deleted')`).Scan(&auditAfter)
			if n := invalidChains(); n != 0 {
				t.Errorf("%s: %d active child(ren) under a deleted parent (create %d %s, delete %d %s)", name, n, cres.status, cres.body, dres.status, dres.body)
				pool.Exec(ctx, `UPDATE `+map[string]string{"subCategory": "business_sub_categories", "type": "business_types"}[c.childLevel]+` SET deleted_at = now() WHERE code = $1`, childCode)
				continue
			}
			switch {
			case cres.status == 201 && dres.status == 409 && strings.Contains(dres.body, `"in_use"`):
				if parentDeleted || childLive != 1 || auditAfter != auditBefore+1 {
					t.Fatalf("%s: delete refused but parent deleted %v, live children %d, audit +%d", name, parentDeleted, childLive, auditAfter-auditBefore)
				}
				t.Logf("%s: create committed (201), delete refused with 409 in_use; parent kept, child active, one audit entry", name)
			case dres.status == 204 && cres.status == 422 && strings.Contains(cres.body, `"parentId"`):
				if !parentDeleted || childRows != 0 || auditAfter != auditBefore+1 {
					t.Fatalf("%s: create refused but parent deleted %v, child rows %d, audit +%d", name, parentDeleted, childRows, auditAfter-auditBefore)
				}
				t.Logf("%s: delete committed (204, parent kept in the recycle bin), create refused with 422 on parentId; no child row written, one audit entry", name)
			default:
				t.Fatalf("%s: unexpected outcome: create %d %s, delete %d %s", name, cres.status, cres.body, dres.status, dres.body)
			}
		}
	}

	// Restore from the recycle bin races a delete of the parent the same way: restoring a deleted
	// type while its sub-category is being deleted must not leave the type active under it.
	sub := newNode("subCategory", &category, "RACE_SUB_R")
	ty := newNode("type", &sub, "RACE_TYPE_R")
	if st, b, err := send("DELETE", "/nodes/type/"+ty.String(), nil); err != nil || st != 204 {
		t.Fatalf("delete type: %d %s %v", st, b, err)
	}
	gate, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	gtx, err := gate.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := gtx.Exec(ctx, `LOCK TABLE audit_log IN SHARE MODE`); err != nil {
		t.Fatal(err)
	}
	dr := start("DELETE", "/nodes/subCategory/"+sub.String(), nil)
	waiting(1, "sub-category delete holding its locks")
	rr := start("POST", "/recycle-bin/type/"+ty.String()+"/restore", nil)
	waiting(2, "restore in flight")
	gtx.Rollback(ctx)
	gate.Close(ctx)
	dres, rres := <-dr, <-rr
	if n := invalidChains(); n != 0 {
		t.Errorf("restore race: %d invalid chain(s) (delete %d %s, restore %d %s)", n, dres.status, dres.body, rres.status, rres.body)
	}
	if dres.status != 204 || rres.status != 409 || !strings.Contains(rres.body, "cannot_restore") {
		t.Fatalf("restore race: delete %d %s, restore %d %s", dres.status, dres.body, rres.status, rres.body)
	}
	t.Log("restore of a type while its sub-category is deleted: delete committed (204), restore refused with 409 cannot_restore; the type stays in the recycle bin")
}
