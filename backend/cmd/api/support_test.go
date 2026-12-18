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

	"github.com/go-chi/chi/v5/middleware"

	"spjerp/internal/httpx"
)

func TestSupportIncident(t *testing.T) {
	var log, bundle, receiver bytes.Buffer
	old := slog.Default()
	t.Cleanup(func() { slog.SetDefault(old) })
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))

	var id string
	h := httpx.Logger(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id = middleware.GetReqID(r.Context())
		httpx.Internal(w, r, errors.New("private-error"))
	}))
	req := httptest.NewRequest("POST", "/api/v1/c/private-tenant/admin/backups/private-file/restore?token=private-query", strings.NewReader("private-body"))
	req.Header.Set("X-Request-ID", "private-header")
	req.Header.Set("Authorization", "Bearer private-bearer")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if id == "" || id != w.Header().Get("X-Request-ID") || id == "private-header" || w.Code != 500 ||
		strings.Count(log.String(), "request_id="+id) != 2 || strings.Contains(w.Body.String(), "private") {
		t.Fatal("incident is not safely traceable across response, handler error and access log")
	}
	if err := supportBundle(&log, &bundle, &receiver); err != nil {
		t.Fatal(err)
	}
	for _, b := range []*bytes.Buffer{&bundle, &receiver} {
		if strings.Contains(b.String(), "private") {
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
