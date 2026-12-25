package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/google/uuid"

	"spjerp/internal/audit"
)

// The fixture creates its own disposable database, mail sink and storage.
// Always point maintenance tools at that same fixture, never an operator URL.
func TestF29DataHandling(t *testing.T) {
	t.Setenv("MAINTENANCE_DATABASE_URL", "")
	f := newF25Fixture(t)
	f.cfg.MaintenanceDatabaseURL = f.cfg.DatabaseURL
	f.cfg.PGBin = os.Getenv("SPJ_PG_BIN")
	f.cfg.MFAForAdmins = false // MFA challenges are exercised separately in F25.
	f.cfg.BackupDir = t.TempDir()
	f.restart()
	audit.SetSpoolDir(t.TempDir())
	t.Cleanup(func() { audit.SetSpoolDir("") })
	f.run(`INSERT INTO role_permissions(role_id,resource_id,action_id)
 SELECT ro.id,r.id,a.id FROM roles ro,resources r,actions a WHERE ro.code='F25_CLERK' AND r.code='inventory.item' AND a.code IN ('VIEW','DOWNLOAD')`)
	admin := f.signIn("superadmin", f.password)
	clerk := f.signIn("plain", f.password)
	base := "/c/" + f.company.String()
	inv := base + "/inventory/items"
	backups := base + "/admin/backups"
	t.Run("preview validation rollback permissions and cost filtering", func(t *testing.T) {
		const header = "Code,Name,Kind,HSN/SAC,Unit,Sale price,Purchase price,GST %,Reorder level\n"
		const good = "F29A,Synthetic item,Goods,7306,NOS,55,37.19,18,1"
		count := func() string { return f.one(`SELECT count(*)::text FROM items WHERE code='F29A'`) }
		for _, tc := range []struct {
			user   *http.Client
			text   string
			commit bool
			status int
			ok     bool
			want   string
		}{
			{clerk, header + good, true, 403, false, "0"},
			{admin, header + good, false, 200, true, "0"},
			{admin, header + good + "\nF29B,Bad,Goods,7306,NOS,abc,5,18,1", true, 200, false, "0"},
			{admin, header + good + ",extra", true, 200, false, "0"},
			{admin, header + good, true, 200, true, "1"},
			{admin, header + good, true, 200, false, "1"},
		} {
			hdr := map[string]string(nil)
			if tc.commit {
				hdr = map[string]string{"Idempotency-Key": uuid.NewString()}
			}
			st, raw := call(t, tc.user, f.ts.URL, "POST", inv+"/import", map[string]any{"csv": tc.text, "commit": tc.commit}, hdr)
			m := map[string]any{}
			_ = json.Unmarshal(raw, &m)
			if st != tc.status || (m["ok"] == true) != tc.ok || count() != tc.want {
				t.Fatalf("import status %d code %s success %v persisted %s, expected %d %v %s", st, errCode(m), m["ok"], count(), tc.status, tc.ok, tc.want)
			}
		}
		for _, cl := range []*http.Client{admin, clerk} {
			st, b := call(t, cl, f.ts.URL, "GET", inv+"/export", nil, nil)
			if st != 200 || !bytes.Contains(b, []byte("F29A")) || bytes.Contains(b, []byte("37.19")) != (cl == admin) {
				t.Errorf("wrong CSV or cost visibility, status %d", st)
			}
		}
		role := f.one(`SELECT id::text FROM roles WHERE code='F25_CLERK'`)
		if st, _ := f.call(admin, "PUT", base+"/admin/roles/"+role+"/permissions", map[string]any{"permissions": map[string][]string{"inventory.item": {"VIEW"}}}); st != 200 {
			t.Fatalf("permission change %d", st)
		}
		if st, b := call(t, clerk, f.ts.URL, "GET", inv+"/export", nil, nil); st != 403 || bytes.Contains(b, []byte("F29A")) {
			t.Errorf("download after revocation: %d", st)
		}
	})
	t.Run("expired reset link", func(t *testing.T) {
		addr := "plain2" + f25Domain
		if st, _ := f.call(f.client(), "POST", "/auth/forgot-password", map[string]string{"email": addr}); st != 202 {
			t.Fatal(st)
		}
		links := f.mail.tokens(addr, 1)
		if len(links) != 1 {
			t.Fatal("missing synthetic mail")
		}
		f.run(`UPDATE password_reset_tokens SET expires_at=now()-interval '1 second' WHERE user_id=$1`, f.ids["plain2"])
		if st, _ := f.call(f.client(), "POST", "/auth/reset-password", map[string]string{"token": links[0], "password": "New-Synthetic-F29-Password-9"}); st < 400 || st >= 500 {
			t.Errorf("expired link returned %d", st)
		}
	})
	t.Run("private storage restricted recovery and current download rights", func(t *testing.T) {
		for _, r := range [][2]string{{"GET", "/"}, {"POST", "/"}, {"POST", "/upload?filename=test.dump"}, {"GET", "/test.dump/download"}, {"POST", "/test.dump/restore"}, {"DELETE", "/test.dump"}} {
			if st, _ := f.call(clerk, r[0], backups+r[1], map[string]string{"confirm": "RESTORE"}); st != 403 {
				t.Fatalf("non-admin %s %s: %d", r[0], r[1], st)
			}
		}
		st, m := f.call(admin, "POST", backups+"/", nil)
		if st != 201 {
			t.Fatalf("create %d %s", st, errCode(m))
		}
		name := m["name"].(string)
		raw, err := os.ReadFile(filepath.Join(f.cfg.BackupDir, name))
		if err != nil || !bytes.HasPrefix(raw, []byte("PGDMP")) {
			t.Fatal("expected a custom format backup")
		}
		upload := func(filename string, data []byte) (int, string) {
			req, err := http.NewRequest("POST", f.ts.URL+"/api/v1"+backups+"/upload?filename="+filename, bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("X-Requested-With", "XMLHttpRequest")
			req.Header.Set("Content-Type", "application/octet-stream")
			resp, err := admin.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			var result struct{ Name string }
			_ = json.NewDecoder(resp.Body).Decode(&result)
			return resp.StatusCode, result.Name
		}
		if st, _ := upload("test.csv", raw); st != 422 {
			t.Fatalf("wrong suffix %d", st)
		}
		if st, _ := upload("invalid.dump", []byte("PGDMP-truncated")); st != 422 {
			t.Fatalf("invalid catalogue %d", st)
		}
		st, stored := upload("PRIVATE.dump", raw)
		if st != 201 || !strings.HasPrefix(stored, "uploaded-") || strings.Contains(stored, "PRIVATE") {
			t.Fatalf("opaque storage status %d", st)
		}
		entries, err := os.ReadDir(f.cfg.BackupDir)
		if err != nil || len(entries) != 2 {
			t.Fatal("unexpected files after validation")
		}
		for _, e := range entries {
			info, err := e.Info()
			if err != nil || !info.Mode().IsRegular() || runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
				t.Fatal("expected private regular backup")
			}
		}
		if f.one(`SELECT count(*)::text FROM audit_log WHERE action='backup.uploaded' AND (details::text LIKE '%PRIVATE%' OR entity_id LIKE '%PRIVATE%')`) != "0" {
			t.Fatal("original filename retained")
		}
		path := backups + "/" + stored
		f.run(`ALTER TABLE audit_log ADD CONSTRAINT f29_outage CHECK(action<>'backup.restore_requested') NOT VALID`)
		st, _ = f.call(admin, "POST", path+"/restore", map[string]string{"confirm": "RESTORE"})
		f.run(`ALTER TABLE audit_log DROP CONSTRAINT f29_outage`)
		if st != 503 {
			t.Fatalf("restore without mandatory audit %d", st)
		}
		if after, _ := os.ReadDir(f.cfg.BackupDir); len(after) != 2 {
			t.Fatal("restore started during outage")
		}
		resp, err := admin.Get(f.ts.URL + "/api/v1" + path + "/download")
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != 200 || !bytes.Equal(got, raw) || resp.Header.Get("Cache-Control") != "no-store" {
			t.Fatal("authorized download integrity or cache controls")
		}
		f.run(`UPDATE sessions SET revoked_at=now() WHERE user_id=$1`, f.ids["superadmin"])
		if st, b := call(t, admin, f.ts.URL, "GET", path+"/download", nil, nil); st != 401 || bytes.Contains(b, []byte("PGDMP")) {
			t.Errorf("stale download %d", st)
		}
	})
	// Each attempt must continue to point at its own immutable safety copy.
	// The clock-independent naming check is in TestF29SameSecondNames.
	t.Run("successive restores preserve both audit snapshots", func(t *testing.T) {
		const file = "repeated.dump"
		if err := os.WriteFile(filepath.Join(f.cfg.BackupDir, file), []byte("not a backup"), 0600); err != nil {
			t.Fatal(err)
		}
		client := f.signIn("superadmin", f.password)
		digest := func(name string) [sha256.Size]byte {
			t.Helper()
			raw, err := os.ReadFile(filepath.Join(f.cfg.BackupDir, name))
			if err != nil || !bytes.HasPrefix(raw, []byte("PGDMP")) {
				t.Fatalf("invalid safety file %q: %v", name, err)
			}
			return sha256.Sum256(raw)
		}
		var names, ids, requests [2]string
		var first [sha256.Size]byte
		for i := range names {
			// An incoming request ID can be reused. Group by the server's restore ID.
			st, _, id := callWithRequestID(t, client, f.ts.URL, "POST", backups+"/"+file+"/restore", map[string]string{"confirm": "RESTORE"}, map[string]string{"X-Request-ID": "f29-reused"})
			if len(id) != 26 || id == "f29-reused" || id == requests[0] {
				t.Fatal("expected a fresh server request ID for each restore")
			}
			requests[i] = id
			if st != 422 {
				t.Fatalf("invalid restore %d: HTTP %d", i, st)
			}
			err := f.pool.QueryRow(f.ctx, `SELECT details->>'safetyCopy',details->>'restoreId' FROM audit_log
				WHERE entity_id=$1 AND request_id=$2 AND action='backup.restore_refused' AND result='refused'
				ORDER BY id DESC LIMIT 1`, file, id).Scan(&names[i], &ids[i])
			if err != nil || ids[i] == "" || !strings.HasPrefix(names[i], "before-restore-") || filepath.Base(names[i]) != names[i] {
				t.Fatalf("missing safety copy or restore ID: %v", err)
			}
			if i == 0 {
				first = digest(names[0])
			}
		}
		if digest(names[0]) != first || ids[0] == ids[1] || names[0] == names[1] {
			t.Errorf("two restore attempts must retain separate original files: %v", names)
		}
		if digest(names[1]) == first {
			t.Error("second safety copy must contain the second attempt")
		}
		for i, name := range names {
			// Read only synthetic audit data and never print its contents.
			cmd := exec.CommandContext(t.Context(), filepath.Join(f.cfg.PGBin, "pg_restore"), "--data-only", "--table=audit_log", "--file=-", filepath.Join(f.cfg.BackupDir, name))
			rows, err := cmd.Output()
			if err != nil || !bytes.Contains(rows, []byte(ids[i])) || (i == 0 && bytes.Contains(rows, []byte(ids[1]))) {
				t.Errorf("safety copy %d does not match its own audit attempt: %v", i, err)
			}
		}
	})
	t.Run("failed restores retain an attributable outcome", func(t *testing.T) {
		const file = "invalid.dump"
		if err := os.WriteFile(filepath.Join(f.cfg.BackupDir, file), []byte("not an archive"), 0600); err != nil {
			t.Fatal(err)
		}
		spool := t.TempDir()
		audit.SetSpoolDir(spool)
		for _, tc := range []struct {
			stage, action, result string
			status                int
			outage                bool
		}{
			{"validation", "backup.restore_refused", "refused", 422, false},
			{"validation", "backup.restore_refused", "refused", 422, true},
			{"safety_copy", "backup.restore_failed", "failed", 500, false},
		} {
			req := "f29-" + tc.stage
			if tc.outage {
				req += "-outage"
				f.run(`ALTER TABLE audit_log ADD CONSTRAINT f29_terminal CHECK(action<>'backup.restore_refused') NOT VALID`)
			}
			if tc.stage == "safety_copy" {
				f.cfg.PGBin = filepath.Join(t.TempDir(), "missing-tools")
				f.restart()
			}
			client := f.signIn("superadmin", f.password)
			const state = `SELECT md5(coalesce(string_agg(i::text,',' ORDER BY id),'')) FROM items i`
			before := f.one(state)
			st, _, serverID := callWithRequestID(t, client, f.ts.URL, "POST", backups+"/"+file+"/restore", map[string]string{"confirm": "RESTORE"}, map[string]string{"X-Request-ID": req})
			if len(serverID) != 26 || serverID == req {
				t.Fatal("missing or client-supplied restore request ID")
			}
			if tc.outage {
				f.run(`ALTER TABLE audit_log DROP CONSTRAINT f29_terminal`)
				if n, err := audit.Reconcile(f.ctx, f.pool, spool); err != nil || n != 1 {
					t.Errorf("reconcile outcome: %d, %v", n, err)
				}
				if n, err := audit.Reconcile(f.ctx, f.pool, spool); err != nil || n != 0 {
					t.Errorf("outcome replay: %d, %v", n, err)
				}
			}
			if st != tc.status || before != f.one(state) {
				t.Errorf("%s: status %d or items changed", req, st)
			}
			if f.one(`SELECT count(*)::text FROM audit_log WHERE request_id=$1 AND action LIKE 'backup.%'`, serverID) != "2" ||
				f.one(`SELECT count(*)::text FROM audit_log a JOIN audit_log o USING(request_id,user_id,company_id,entity_id)
				WHERE a.request_id=$1 AND a.user_id=$2 AND a.company_id=$3 AND a.entity_id=$4
				AND a.action='backup.restore_requested' AND a.result='success' AND a.id<o.id
				AND a.details->>'restoreId'<>'' AND a.details->>'restoreId'=o.details->>'restoreId'
				AND o.details->>'actorId'=a.user_id::text AND o.action=$5 AND o.result=$6
				AND o.details->>'stage'=$7 AND o.details->>'committed'='false'`,
					serverID, f.ids["superadmin"], f.company, file, tc.action, tc.result, tc.stage) != "1" {
				t.Errorf("%s: missing or mismatched attempt and outcome", req)
			}
		}
	})
}
