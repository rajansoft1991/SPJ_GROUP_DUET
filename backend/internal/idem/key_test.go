package idem

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
)

func TestCommitKey(t *testing.T) {
	good := uuid.NewString()
	req := func(vals ...string) *http.Request {
		r, _ := http.NewRequest(http.MethodPost, "/", nil)
		for _, v := range vals {
			r.Header.Add("Idempotency-Key", v)
		}
		return r
	}
	if k, msg := CommitKey(req(good)); msg != "" || k.String() != good {
		t.Fatalf("valid key: %s %q", k, msg)
	}
	for _, tc := range []struct {
		name string
		vals []string
	}{
		{"missing", nil},
		{"blank", []string{"  "}},
		{"malformed", []string{"not-a-key"}},
		{"zero", []string{uuid.Nil.String()}},
		{"duplicate", []string{good, uuid.NewString()}},
	} {
		if _, msg := CommitKey(req(tc.vals...)); msg == "" {
			t.Errorf("%s key was accepted", tc.name)
		}
	}
}

func TestCreateKey(t *testing.T) {
	good := uuid.NewString()
	req := func(vals ...string) *http.Request {
		r, _ := http.NewRequest(http.MethodPost, "/", nil)
		for _, v := range vals {
			r.Header.Add("Idempotency-Key", v)
		}
		return r
	}
	if k, msg := CreateKey(req(good)); msg != "" || k.String() != good {
		t.Fatalf("valid key: %s %q", k, msg)
	}
	for _, tc := range []struct {
		name string
		vals []string
	}{
		{"missing", nil},
		{"blank", []string{"  "}},
		{"malformed", []string{"not-a-key"}},
		{"zero", []string{uuid.Nil.String()}},
		{"duplicate", []string{good, uuid.NewString()}},
	} {
		if _, msg := CreateKey(req(tc.vals...)); msg == "" {
			t.Errorf("%s key was accepted", tc.name)
		}
	}
	if HashOp("/sales/invoices", []byte(`{"a":1}`)) == HashOp("/finance/journals", []byte(`{"a":1}`)) {
		t.Fatal("the same body on two operations shared one identity")
	}
}
