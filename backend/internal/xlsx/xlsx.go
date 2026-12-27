// Package xlsx turns a report's CSV export into an Excel workbook (Duet D2.6, T-standards): the
// same rows, the same permission check, audit and file name, only the format differs. A route
// answers XLSX when the request asks ?format=xlsx and the export answered CSV; anything else passes
// through untouched. Cells are written as text or plain numbers, never as formulas.
package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ContentType is the media type of a workbook.
const ContentType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"

// number is a plain decimal a spreadsheet may add up. A code with a leading zero stays text.
var number = regexp.MustCompile(`^-?(0|[1-9][0-9]{0,14})(\.[0-9]{1,6})?$`)

// FromCSV reads CSV (with or without a byte-order mark) and returns a one-sheet workbook.
func FromCSV(b []byte, sheet string) ([]byte, error) {
	b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
	r := csv.NewReader(bytes.NewReader(b))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	rows, err := r.ReadAll()
	if err != nil {
		return nil, err
	}
	return Write(rows, sheet)
}

func colName(i int) string {
	s := ""
	for i++; i > 0; i = (i - 1) / 26 {
		s = string(rune('A'+(i-1)%26)) + s
	}
	return s
}

// clean drops characters XML 1.0 cannot carry.
func clean(s string) string {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "")
	}
	return strings.Map(func(r rune) rune {
		if r == 0x9 || r == 0xA || r == 0xD || (r >= 0x20 && r <= 0xD7FF) || (r >= 0xE000 && r <= 0xFFFD) || r >= 0x10000 {
			return r
		}
		return -1
	}, s)
}

func esc(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(clean(s)))
	return b.String()
}

// Write builds a workbook from rows.
func Write(rows [][]string, sheet string) ([]byte, error) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	put := func(name, body string) error {
		w, err := z.Create(name)
		if err != nil {
			return err
		}
		_, err = io.WriteString(w, body)
		return err
	}
	const head = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"
	sheet = esc(strings.NewReplacer("/", " ", "\\", " ", "?", " ", "*", " ", "[", " ", "]", " ", ":", " ").Replace(sheet))
	if r := []rune(sheet); len(r) > 31 {
		sheet = string(r[:31])
	}
	if sheet == "" {
		sheet = "Sheet1"
	}
	var data strings.Builder
	data.WriteString(head + `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	for i, row := range rows {
		data.WriteString(`<row r="` + strconv.Itoa(i+1) + `">`)
		for j, cell := range row {
			ref := colName(j) + strconv.Itoa(i+1)
			if number.MatchString(cell) {
				data.WriteString(`<c r="` + ref + `"><v>` + cell + `</v></c>`)
				continue
			}
			data.WriteString(`<c r="` + ref + `" t="inlineStr"><is><t xml:space="preserve">` + esc(cell) + `</t></is></c>`)
		}
		data.WriteString(`</row>`)
	}
	data.WriteString(`</sheetData></worksheet>`)
	files := []struct{ name, body string }{
		{"[Content_Types].xml", head + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/></Types>`},
		{"_rels/.rels", head + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
		{"xl/workbook.xml", head + `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="` + sheet + `" sheetId="1" r:id="rId1"/></sheets></workbook>`},
		{"xl/_rels/workbook.xml.rels", head + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`},
		{"xl/worksheets/sheet1.xml", data.String()},
	}
	for _, f := range files {
		if err := put(f.name, f.body); err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

type capture struct {
	h      http.Header
	status int
	body   bytes.Buffer
}

func (c *capture) Header() http.Header         { return c.h }
func (c *capture) WriteHeader(code int)        { c.status = code }
func (c *capture) Write(b []byte) (int, error) { return c.body.Write(b) }

// Middleware answers an export as XLSX when the request asks ?format=xlsx and the export answered
// CSV with 200. Every other answer is passed on as it came.
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A backup is streamed and never buffered; only report exports are turned into workbooks.
		if r.URL.Query().Get("format") != "xlsx" || r.Method != http.MethodGet || strings.Contains(r.URL.Path, "/backups") {
			next.ServeHTTP(w, r)
			return
		}
		c := &capture{h: http.Header{}, status: http.StatusOK}
		next.ServeHTTP(c, r)
		pass := func() {
			for k, v := range c.h {
				w.Header()[k] = v
			}
			w.WriteHeader(c.status)
			_, _ = w.Write(c.body.Bytes())
		}
		if c.status != http.StatusOK || !strings.HasPrefix(c.h.Get("Content-Type"), "text/csv") {
			pass()
			return
		}
		name := "export.csv"
		if _, after, ok := strings.Cut(c.h.Get("Content-Disposition"), `filename="`); ok {
			name, _, _ = strings.Cut(after, `"`)
		}
		base := strings.TrimSuffix(name, ".csv")
		book, err := FromCSV(c.body.Bytes(), base)
		if err != nil {
			pass()
			return
		}
		for k, v := range c.h {
			w.Header()[k] = v
		}
		w.Header().Set("Content-Type", ContentType)
		w.Header().Set("Content-Disposition", `attachment; filename="`+base+`.xlsx"`)
		w.Header().Del("Content-Length")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(book)
	})
}
