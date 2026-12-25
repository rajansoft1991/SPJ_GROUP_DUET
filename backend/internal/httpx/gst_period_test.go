package httpx

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestFiledGSTPeriodIsConflict(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/c/x/sales/invoices/y/cancel", nil)
	rec := httptest.NewRecorder()
	Internal(rec, req, &pgconn.PgError{Message: "GST period is filed for this company and GSTIN"})
	if rec.Code != http.StatusConflict {
		t.Fatalf("status %d", rec.Code)
	}
	var body map[string]Error
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["error"].Code != "gst_period_filed" {
		t.Fatalf("code %q", body["error"].Code)
	}
}

func TestOtherDatabaseErrorStaysInternal(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/c/x/sales/invoices", nil)
	rec := httptest.NewRecorder()
	Internal(rec, req, errors.New("connection reset"))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status %d", rec.Code)
	}
}
