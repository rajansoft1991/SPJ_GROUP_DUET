package xlsx

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWorkbookFromCSV(t *testing.T) {
	csv := "\xEF\xBB\xBFCode,Name,Total\n0042,\"Shree & Sons, \"\"A\"\"\",1250.50\n'=SUM(A1),x,-3\n"
	book, err := FromCSV([]byte(csv), "journals-2026")
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(book), int64(len(book)))
	if err != nil {
		t.Fatal(err)
	}
	var sheet string
	for _, f := range z.File {
		if f.Name == "xl/worksheets/sheet1.xml" {
			rc, _ := f.Open()
			b, _ := io.ReadAll(rc)
			sheet = string(b)
		}
	}
	for _, want := range []string{`<c r="A2" t="inlineStr"><is><t xml:space="preserve">0042</t>`, `Shree &amp; Sons, &#34;A&#34;`, `<c r="C2"><v>1250.50</v>`, `<c r="C3"><v>-3</v>`, `&#39;=SUM(A1)`} {
		if !strings.Contains(sheet, want) {
			t.Errorf("sheet lacks %s:\n%s", want, sheet)
		}
	}
	if strings.Contains(sheet, "<f>") {
		t.Error("a formula was written")
	}
}

func TestMiddleware(t *testing.T) {
	h := Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("deny") != "" {
			http.Error(w, "no", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="orders.csv"`)
		_, _ = io.WriteString(w, "A,B\n1,2\n")
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/x?format=xlsx", nil))
	if rec.Header().Get("Content-Type") != ContentType || !strings.Contains(rec.Header().Get("Content-Disposition"), "orders.xlsx") || !bytes.HasPrefix(rec.Body.Bytes(), []byte("PK")) {
		t.Fatalf("xlsx: %v %q", rec.Header(), rec.Body.String()[:10])
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))
	if rec.Body.String() != "A,B\n1,2\n" {
		t.Fatalf("csv changed: %q", rec.Body.String())
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/x?format=xlsx&deny=1", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("refusal changed: %d", rec.Code)
	}
}
