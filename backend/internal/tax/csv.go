package tax

import (
	"encoding/csv"
	"io"
	"regexp"
	"strings"
	"unicode"
)

// Preserve plain negative amounts as numbers. Other leading operators in
// free text require a literal prefix, even after invisible spacing.
var negativeAmount = regexp.MustCompile(`^-[0-9]+(\.[0-9]+)?$`)

func SafeCell(s string) string {
	if s == "" {
		return ""
	}
	head := strings.TrimLeftFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) })
	if (head != "" && strings.ContainsRune("=+-@", rune(head[0])) && !negativeAmount.MatchString(s)) || strings.ContainsAny(s[:len(s)-len(head)], "\t\r\n") {
		return "'" + s
	}
	return s
}

// CSVWriter protects every cell at the output boundary, including labels
// from other modules. Never change the stored record or the caller's row.
type CSVWriter struct{ out *csv.Writer }

func NewCSVWriter(w io.Writer) *CSVWriter { return &CSVWriter{out: csv.NewWriter(w)} }
func (w *CSVWriter) Write(row []string) error {
	cells := row
	for i, v := range row {
		if safe := SafeCell(v); safe != v {
			cells = append([]string(nil), row...)
			for j := i; j < len(cells); j++ {
				cells[j] = SafeCell(cells[j])
			}
			break
		}
	}
	return w.out.Write(cells)
}
func (w *CSVWriter) Flush()       { w.out.Flush() }
func (w *CSVWriter) Error() error { return w.out.Error() }
func (w *CSVWriter) WriteAll(rows [][]string) error {
	for _, row := range rows {
		if err := w.Write(row); err != nil {
			return err
		}
	}
	w.Flush()
	return w.Error()
}
