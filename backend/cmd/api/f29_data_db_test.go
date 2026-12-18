package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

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
			st, m := f.call(tc.user, "POST", inv+"/import", map[string]any{"csv": tc.text, "commit": tc.commit})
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
}
