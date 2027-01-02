package main

import (
	"strings"
	"testing"
)

func demoVals() map[string]string {
	return map[string]string{
		"APP_ENV": "development", "SEED_DEMO": "true", "HTTP_ADDR": "127.0.0.1:8091",
		"DATABASE_URL": "postgres://postgres:x@localhost:5433/spj_petro_demo?sslmode=disable",
		"APP_BASE_URL": "http://127.0.0.1:3091", "JWT_SECRET": "s", "PG_BIN": `D:\PostgreSQL-17\pgsql\bin`,
	}
}

func noEnv(string) (string, bool) { return "", false }

// TestPreflight: the demo accepts only its own database on this computer, an API on localhost and
// no environment override; each refusal names its cause and the check changes nothing.
func TestPreflight(t *testing.T) {
	if bad := preflight(demoVals(), noEnv, "http://127.0.0.1:8091"); len(bad) != 0 {
		t.Fatalf("the demo settings were refused: %v", bad)
	}
	same := func(k string) (string, bool) {
		if k == "PG_BIN" {
			return `D:\PostgreSQL-17\pgsql\bin`, true
		}
		return "", false
	}
	if bad := preflight(demoVals(), same, "http://127.0.0.1:8091"); len(bad) != 0 {
		t.Fatalf("an environment value equal to the file's was refused: %v", bad)
	}
	cases := []struct {
		name string
		edit func(v map[string]string)
		env  map[string]string
		api  string
		want string
	}{
		{name: "remote database host", edit: func(v map[string]string) {
			v["DATABASE_URL"] = "postgres://postgres:x@db.example.com:5432/spj_petro_demo"
		}, want: "another computer"},
		{name: "two hosts", edit: func(v map[string]string) {
			v["DATABASE_URL"] = "postgres://postgres:x@localhost:5433,db.example.com:5432/spj_petro_demo"
		}, want: "another computer"},
		{name: "daily database", edit: func(v map[string]string) {
			v["DATABASE_URL"] = "postgres://postgres:x@localhost:5433/spj_group_duet"
		}, want: "another database"},
		{name: "host in the query", edit: func(v map[string]string) {
			v["DATABASE_URL"] = "postgres://postgres:x@localhost:5433/spj_petro_demo?host=db.example.com"
		}, want: `setting "host"`},
		{name: "migration database elsewhere", edit: func(v map[string]string) {
			v["MIGRATION_DATABASE_URL"] = "postgres://postgres:x@db.example.com/spj_petro_demo"
		}, want: "MIGRATION_DATABASE_URL points to another computer"},
		{name: "API on every interface", edit: func(v map[string]string) { v["HTTP_ADDR"] = ":8091" }, want: "this computer only"},
		{name: "API on all addresses", edit: func(v map[string]string) { v["HTTP_ADDR"] = "0.0.0.0:8091" }, want: "this computer only"},
		{name: "daily API port", edit: func(v map[string]string) { v["HTTP_ADDR"] = "127.0.0.1:8080" }, want: "8080"},
		{name: "not development", edit: func(v map[string]string) { v["APP_ENV"] = "production" }, want: "APP_ENV"},
		{name: "mail server", edit: func(v map[string]string) { v["SMTP_HOST"] = "smtp.example.com" }, want: "SMTP_HOST"},
		{name: "public base URL", edit: func(v map[string]string) { v["APP_BASE_URL"] = "https://app.example.com" }, want: "APP_BASE_URL"},
		{name: "database override in the shell", env: map[string]string{"DATABASE_URL": "postgres://p:x@localhost:5433/spj_group_duet"}, want: "environment sets DATABASE_URL"},
		{name: "empty address in the shell", env: map[string]string{"HTTP_ADDR": ""}, want: "environment sets HTTP_ADDR"},
		{name: "PGHOST in the shell", env: map[string]string{"PGHOST": "db.example.com"}, want: "environment sets PGHOST"},
		{name: "remote API address", api: "http://203.0.113.5:8091", want: "API address"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v := demoVals()
			if c.edit != nil {
				c.edit(v)
			}
			lookup := func(k string) (string, bool) {
				val, ok := c.env[k]
				return val, ok
			}
			api := c.api
			if api == "" {
				api = "http://127.0.0.1:8091"
			}
			bad := preflight(v, lookup, api)
			if !strings.Contains(strings.Join(bad, " | "), c.want) {
				t.Fatalf("want a refusal naming %q, got %v", c.want, bad)
			}
			for _, b := range bad {
				if strings.Contains(b, "x@") || strings.Contains(b, "example.com:") {
					t.Fatalf("a refusal shows a connection detail: %s", b)
				}
			}
		})
	}
}
