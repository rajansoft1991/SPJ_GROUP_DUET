package pump

import (
	"bytes"
	"encoding/csv"
	"net/http"
)

// wantsFile reports whether a report was asked for as a file: ?format=csv, or ?format=xlsx, which
// the company router's workbook middleware turns the CSV into.
func wantsFile(r *http.Request) bool {
	f := r.URL.Query().Get("format")
	return f == "csv" || f == "xlsx"
}

// sendCSV answers a report as a CSV download.
func sendCSV(w http.ResponseWriter, name string, rows [][]string) {
	var buf bytes.Buffer
	cw := csv.NewWriter(&buf)
	_ = cw.WriteAll(rows)
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
}

func orDash(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
