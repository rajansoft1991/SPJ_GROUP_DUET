// Package csvimport reads document import files: a CSV with one row per document line, where
// rows that share a key column make one document. It checks the headings, groups the rows and
// reports mistakes by file row and column, so a screen can list them all at once.
package csvimport

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"spjerp/internal/tax"
)

const (
	MaxRows = 3000
	MaxDocs = 500
)

// Error is one mistake in the file. Row counts the heading as row 1; 0 means the whole file.
type Error struct {
	Row     int    `json:"row"`
	Column  string `json:"column,omitempty"`
	Message string `json:"message"`
}

// Row is one data row, by column heading.
type Row struct {
	N      int
	Fields map[string]string
}

// Group is one document of the file: the rows that share its key, in file order.
type Group struct {
	Key  string
	Rows []Row
}

// Template writes the headings and example rows, with a byte order mark so Excel reads UTF-8.
func Template(columns []string, examples ...[]string) []byte {
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF})
	cw := csv.NewWriter(&buf)
	_ = cw.Write(columns)
	for _, e := range examples {
		_ = cw.Write(e)
	}
	cw.Flush()
	return buf.Bytes()
}

// ReadRows parses the file into its rows, checking the headings. A row with nothing in any
// column of skipBlank (all columns when it is empty) is skipped.
func ReadRows(text string, columns []string, maxRows int, skipBlank ...string) ([]Row, []Error) {
	if len(text) > 1<<20 || !utf8.ValidString(text) || strings.ContainsRune(text, 0) || strings.ContainsRune(text, utf8.RuneError) {
		return nil, []Error{{Message: "Use a UTF-8 CSV without binary data or decoding errors, up to 1 MiB."}}
	}
	text = strings.TrimPrefix(text, "\uFEFF")
	cr := csv.NewReader(strings.NewReader(text))
	cr.FieldsPerRecord = -1
	cr.TrimLeadingSpace = true
	head, err := cr.Read()
	if err != nil {
		return nil, []Error{{Message: "The file is empty or is not a CSV file."}}
	}
	index := map[string]int{}
	for i, h := range head {
		key := strings.ToLower(strings.TrimSpace(h))
		if _, seen := index[key]; seen || key == "" {
			return nil, []Error{{Row: 1, Message: "Use distinct, nonempty column headings."}}
		}
		index[key] = i
	}
	var errs []Error
	for _, c := range columns {
		if _, ok := index[strings.ToLower(c)]; !ok {
			errs = append(errs, Error{Column: c, Message: fmt.Sprintf("The column %q is missing. Start from the template.", c)})
		}
	}
	if len(errs) > 0 {
		return nil, errs
	}
	if len(skipBlank) == 0 {
		skipBlank = columns
	}
	var rows []Row
	n := 1
	for {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		n++
		if err != nil {
			return nil, []Error{{Row: n, Message: "This row cannot be read: " + err.Error()}}
		}
		if len(rec) > len(head) {
			return nil, []Error{{Row: n, Message: "This row contains more fields than the header."}}
		}
		if n-1 > maxRows {
			return nil, []Error{{Message: fmt.Sprintf("A file can have up to %d rows. Split it into smaller files.", maxRows)}}
		}
		row := Row{N: n, Fields: map[string]string{}}
		for _, c := range columns {
			if i := index[strings.ToLower(c)]; i < len(rec) {
				row.Fields[c] = strings.TrimSpace(rec[i])
			}
		}
		blank := true
		for _, c := range skipBlank {
			if row.Fields[c] != "" {
				blank = false
				break
			}
		}
		if !blank {
			rows = append(rows, row)
		}
	}
	if len(rows) == 0 {
		return nil, []Error{{Message: "The file has no rows below the headings."}}
	}
	return rows, nil
}

// Read parses the file into documents; columns[0] is the key column. A row with nothing but a
// key is skipped.
func Read(text string, columns []string) ([]*Group, []Error) {
	keyCol := columns[0]
	rows, errs := ReadRows(text, columns, MaxRows, columns[1:]...)
	if rows == nil {
		return nil, errs
	}
	var groups []*Group
	byKey := map[string]*Group{}
	for _, row := range rows {
		key := row.Fields[keyCol]
		if key == "" {
			errs = append(errs, Error{Row: row.N, Column: keyCol, Message: "Give each row the key of its document."})
			continue
		}
		g := byKey[key]
		if g == nil {
			g = &Group{Key: key}
			byKey[key] = g
			groups = append(groups, g)
		}
		g.Rows = append(g.Rows, row)
	}
	if len(groups) > MaxDocs {
		errs = append(errs, Error{Message: fmt.Sprintf("A file can have up to %d documents.", MaxDocs)})
	}
	return groups, errs
}

// Usable reports whether the file can be checked row by row.
func Usable(groups []*Group) bool { return len(groups) > 0 && len(groups) <= MaxDocs }

// SameHeader reports later rows of a document whose header columns differ from its first row.
func SameHeader(g *Group, columns []string) []Error {
	var errs []Error
	first := g.Rows[0]
	for _, r := range g.Rows[1:] {
		for _, c := range columns {
			if v := r.Fields[c]; v != "" && v != first.Fields[c] {
				errs = append(errs, Error{Row: r.N, Column: c,
					Message: fmt.Sprintf("Differs from row %d of the same document; leave it blank or repeat %q.", first.N, first.Fields[c])})
			}
		}
	}
	return errs
}

// Date reads YYYY-MM-DD, DD-MM-YYYY or DD/MM/YYYY and answers YYYY-MM-DD.
func Date(s string) (string, bool) {
	s = strings.TrimSpace(s)
	for _, layout := range []string{"2006-01-02", "02-01-2006", "02/01/2006", "2/1/2006", "2-1-2006", "02.01.2006"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Format("2006-01-02"), true
		}
	}
	return "", false
}

// Yes reads a yes/no column: Y, Yes, True or 1 are yes.
func Yes(s string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "y", "yes", "true", "1":
		return true, true
	case "", "n", "no", "false", "0":
		return false, true
	}
	return false, false
}

// FieldErrors maps a form's field errors ("supplierId", "lines.2.rate") onto file rows and
// columns, with columnOf naming the CSV column of each form field.
func FieldErrors(g *Group, fields map[string]string, columnOf map[string]string, onlyLines bool) []Error {
	var errs []Error
	for k, msg := range fields {
		row, col := g.Rows[0].N, ""
		if strings.HasPrefix(k, "lines.") {
			var i int
			var f string
			if _, err := fmt.Sscanf(k, "lines.%d.%s", &i, &f); err == nil && i < len(g.Rows) {
				row, col = g.Rows[i].N, columnOf[f]
			}
		} else if onlyLines {
			continue
		} else {
			col = columnOf[k]
		}
		errs = append(errs, Error{Row: row, Column: col, Message: msg})
	}
	return errs
}

// Sorted orders the mistakes by row and column and keeps the first 200.
func Sorted(errs []Error) []Error {
	sort.SliceStable(errs, func(i, j int) bool {
		if errs[i].Row != errs[j].Row {
			return errs[i].Row < errs[j].Row
		}
		return errs[i].Column < errs[j].Column
	})
	if len(errs) > 200 {
		errs = errs[:200]
	}
	return errs
}

// State reads a place of supply given as a GST state code ("20", "9") or a state name
// ("Jharkhand") and answers the two-digit code.
func State(v string) (string, bool) {
	v = strings.TrimSpace(v)
	switch {
	case tax.StateName(v) != "":
		return v, true
	case len(v) == 1 && tax.StateName("0"+v) != "":
		return "0" + v, true
	case tax.StateCodeOf(v) != "":
		return tax.StateCodeOf(v), true
	}
	return "", false
}
