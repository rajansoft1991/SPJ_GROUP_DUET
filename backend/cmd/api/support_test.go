package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"spjerp/internal/httpx"
)

func TestSupportIncident(t *testing.T) {
	var log, bundle, receiver bytes.Buffer
	old := slog.Default()
	t.Cleanup(func() { slog.SetDefault(old) })
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))

	var id string
	h := chi.NewRouter()
	h.Use(httpx.Logger)
	h.Post("/api/v1/c/{company}/admin/backups/{file}/restore", func(w http.ResponseWriter, r *http.Request) {
		id = middleware.GetReqID(r.Context())
		httpx.Internal(w, r, errors.New("private-error"))
	})
	req := httptest.NewRequest("POST", "/api/v1/c/private-tenant/admin/backups/private-file/restore?token=private-query", strings.NewReader("private-body"))
	req.Header.Set("X-Request-ID", "private-header")
	req.Header.Set("Authorization", "Bearer private-bearer")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if id == "" || id != w.Header().Get("X-Request-ID") || id == "private-header" || w.Code != 500 ||
		strings.Count(log.String(), "request_id="+id) != 2 || strings.Contains(w.Body.String(), "private") {
		t.Fatal("incident is not safely traceable across response, handler error and access log")
	}
	if !strings.Contains(log.String(), "request_id="+id+" method=POST path=/api/v1/c/{company}/admin/backups/{file}/restore\n") || strings.Contains(log.String(), "private") {
		t.Fatal("expected the registered route and method without private request data")
	}
	if err := supportBundle(&log, &bundle, &receiver); err != nil {
		t.Fatal(err)
	}
	for _, b := range []*bytes.Buffer{&bundle, &receiver} {
		if strings.Contains(b.String(), "private") || strings.Contains(b.String(), "/api/") || strings.Contains(b.String(), "POST") {
			t.Fatal("sensitive information in support output")
		}
		dec := json.NewDecoder(b)
		for _, kind := range []string{"app_error", "backup_failed"} {
			var e supportEvent
			if err := dec.Decode(&e); err != nil || e.ID != id || e.Kind != kind || e.Status != 500 {
				t.Fatalf("missing %s for response id in support output", kind)
			}
		}
		if dec.Decode(new(supportEvent)) != io.EOF {
			t.Fatal("unexpected extra record")
		}
	}
}

func TestSupportSignals(t *testing.T) {
	const head = "time=2026-12-18T09:20:00.000Z level=INFO msg="
	const id = " request_id=ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	var in, bundle, receiver bytes.Buffer
	for _, line := range []string{
		"http area=signin status=401 ms=8" + id,
		"http area=other status=403 ms=1" + id,
		"http area=other status=200 ms=999" + id,
		"http area=other status=200 ms=1000" + id,
		"http area=readiness status=503 ms=1" + id,
		"pool busy=20 max=20 waits=123 ready=false",
		"pool busy=0 max=20 waits=124 ready=true",
		"pool busy=21 max=20 waits=123 ready=false",
		"http area=other status=500 ms=1" + id + " private-extra",
		"http area=other status=500 ms=1" + id + " method=PRIVATE path=/files/{id}",
		"http area=other status=500 ms=1" + id + " method=GET path=/files/{id}?private=token",
		"http area=other status=500 ms=1" + id + " method=GET path=/files/{id} extra=private",
		"http area=other status=500 ms=1 request_id=private-header",
		"unrelated private-data",
	} {
		in.WriteString(head + line + "\n")
	}
	if err := supportBundle(&in, &bundle, &receiver); err != nil {
		t.Fatal(err)
	}
	for _, check := range []struct {
		out  *bytes.Buffer
		want string
	}{
		{&bundle, "signin_failed access_denied access_denied slow app_error not_ready pool not_ready pool_full pool"},
		{&receiver, "app_error not_ready not_ready pool_full"},
	} {
		if strings.Contains(check.out.String(), "private") {
			t.Fatal("free text in output")
		}
		var kinds []string
		dec := json.NewDecoder(check.out)
		for {
			var e supportEvent
			if err := dec.Decode(&e); err == io.EOF {
				break
			} else if err != nil {
				t.Fatal(err)
			}
			kinds = append(kinds, e.Kind)
		}
		if strings.Join(kinds, " ") != check.want {
			t.Fatalf("unexpected signals %v", kinds)
		}
	}
}

type unavailableReceiver struct{}

func (unavailableReceiver) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestSupportFailsClosed(t *testing.T) {
	for _, line := range []string{"private", strings.Repeat("x", 1<<20), "time=bad level=INFO msg=pool busy=1 max=1 waits=0 ready=false"} {
		if supportBundle(strings.NewReader(line), io.Discard, io.Discard) == nil {
			t.Fatal("invalid input accepted")
		}
	}
	record := "time=2026-12-18T09:20:00Z level=INFO msg=pool busy=1 max=1 waits=0 ready=false"
	if !errors.Is(supportBundle(strings.NewReader(record), io.Discard, unavailableReceiver{}), io.ErrClosedPipe) {
		t.Fatal("alert receiver failure ignored")
	}
}

func TestScheduledBackupAlert(t *testing.T) {
	const head = "time=2026-12-18T09:20:00Z level=ERROR msg=backup_failed source="
	for _, source := range []string{"scheduled", "manual"} {
		for _, stage := range []string{"directory", "dump", "ownership", "publish", "retention"} {
			log := head + source + " stage=" + stage + "\n"
			var report, receiver bytes.Buffer
			if err := supportBundle(strings.NewReader(log+"private details\n"+head+"scheduled stage=dump extra=private\n"), &report, &receiver); err != nil {
				t.Fatal(err)
			}
			var event supportEvent
			if err := json.Unmarshal(report.Bytes(), &event); err != nil || event.Kind != "backup_failed" || event.Source != source || event.Stage != stage || event.ID != "" || report.String() != receiver.String() || strings.Contains(report.String(), "private") {
				t.Fatalf("missing or unsafe alert for %s %s", source, stage)
			}
		}
	}
	const blocked = "time=2026-12-18T09:20:00Z level=INFO msg=http area=backup status=503 ms=1 request_id=ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	var alerts bytes.Buffer
	if err := supportBundle(strings.NewReader(blocked), io.Discard, &alerts); err != nil || strings.Contains(alerts.String(), "backup_failed") || !strings.Contains(alerts.String(), "app_error") {
		t.Fatal("a gate refusal is not a failed dump")
	}
}

// Reproduce the original silent failure with a healthy API sample in the same window.
func TestLegacyBackupWindow(t *testing.T) {
	const pool = "time=2026-12-18T09:20:00Z level=INFO msg=pool busy=2 max=20 waits=1 ready=true\n"
	for _, stamp := range []string{"Fri Dec 18 09:20:00 UTC 2026", "Fri Dec 18 14:50:00 IST 2026"} {
		var alerts bytes.Buffer
		line := "backup FAILED at " + stamp
		err := supportBundle(strings.NewReader(pool+line+" private\n"+line+"\n"), io.Discard, &alerts)
		var e supportEvent
		if err != nil || json.Unmarshal(alerts.Bytes(), &e) != nil || e.Kind != "backup_failed" || e.Source != "legacy" || e.Time.UTC().Format("15:04:05") != "09:20:00" {
			t.Fatal("legacy scheduled failure missing or unsafe")
		}
	}
}

func TestBackupMarkerAfterUnterminatedDiagnostic(t *testing.T) {
	const pool = "time=2026-12-18T09:20:00Z level=INFO msg=pool busy=1 max=20 waits=0 ready=true\n"
	const marker = "time=2026-12-18T09:20:00Z level=ERROR msg=backup_failed source=scheduled stage=dump"
	for _, prefix := range []string{"private diagnostic", "private diagnostic\n", "private diagnostic\r\n"} {
		var report, alerts bytes.Buffer
		input := pool + prefix + marker + "\n" + marker + " trailing-private-text\n"
		if err := supportBundle(strings.NewReader(input), &report, &alerts); err != nil {
			t.Fatal(err)
		}
		var got supportEvent
		if json.Unmarshal(alerts.Bytes(), &got) != nil || got.Kind != "backup_failed" || got.Source != "scheduled" || got.Stage != "dump" {
			t.Fatal("expected exactly one scheduled failure")
		}
		if strings.Contains(report.String()+alerts.String(), "private") || strings.Count(report.String(), "backup_failed") != 1 {
			t.Fatal("unsafe or incomplete report")
		}
	}
}

func TestLegacyBackupSuffix(t *testing.T) {
	const pool = "time=2026-12-18T09:20:00Z level=INFO msg=pool busy=1 max=20 waits=0 ready=true\n"
	const secret = "private-token=synthetic private-path=fixture"
	const utc = "backup FAILED at Fri Dec 18 09:20:00 UTC 2026"
	const ist = "backup FAILED at Fri Dec 18 14:50:00 IST 2026"
	const modern = "time=2026-12-18T09:20:00Z level=ERROR msg=backup_failed source="
	check := func(t *testing.T, input string, sources ...string) {
		t.Helper()
		var report, alerts bytes.Buffer
		if err := supportBundle(strings.NewReader(pool+input), &report, &alerts); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(report.String()+alerts.String(), "private") || strings.Count(report.String(), "backup_failed") != len(sources) {
			t.Fatalf("unsafe or incorrect bundle, expected %d failures, got %d", len(sources), strings.Count(report.String(), "backup_failed"))
		}
		dec := json.NewDecoder(&alerts)
		for _, source := range sources {
			var e supportEvent
			if err := dec.Decode(&e); err != nil || e.Source != source || e.Stage != "dump" || e.Kind != "backup_failed" || e.ID != "" || e.Time.Format("2006-01-02T15:04:05Z07:00") != "2026-12-18T09:20:00Z" {
				t.Fatalf("missing or incorrect %s event", source)
			}
		}
		if dec.Decode(new(supportEvent)) != io.EOF {
			t.Fatal("duplicate or unexpected alert")
		}
	}
	for zone, marker := range map[string]string{"UTC": utc, "IST": ist} {
		t.Run(zone, func(t *testing.T) {
			for _, end := range []string{"\n", "\r\n", ""} {
				check(t, secret+marker+end, "legacy")
				check(t, secret+"\r\n"+marker+end, "legacy")
			}
		})
	}
	for _, bad := range []string{utc + " extra", ist + " ", utc[:len(utc)-1], strings.Replace(utc, "Fri", "Thu", 1), strings.Replace(ist, "IST", "PST", 1), strings.Replace(utc, "09:20", "25:20", 1), strings.Replace(utc, "18", "32", 1), strings.Replace(ist, "14:50", "14:60", 1), "backup FAILED at ", "backup FAIL at Fri Dec 18 09:20:00 UTC 2026"} {
		check(t, secret+bad+"\r\n")
	}
	check(t, secret+modern+"manual stage=dump\r\n"+secret+utc+"\n"+modern+"scheduled stage=dump\n"+secret+ist, "manual", "legacy", "scheduled", "legacy")
}
