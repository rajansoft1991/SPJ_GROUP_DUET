package csvimport

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"strings"
)

const maxHorizontalLines = 20

// ExpandHorizontal rewrites a one-row-per-document file into the vertical columns.
// A file that already has the vertical line headings is returned unchanged.
// Horizontal line headings are the line field plus a space and the line number, for example
// "Item 1 code" is not used: the heading is "Item code 1".
func ExpandHorizontal(text string, key string, header, lineFields []string) (string, []Error) {
	text = strings.TrimPrefix(text, "\uFEFF")
	cr := csv.NewReader(strings.NewReader(text))
	cr.FieldsPerRecord = -1
	cr.TrimLeadingSpace = true
	head, err := cr.Read()
	if err != nil {
		return text, nil
	}
	index := map[string]int{}
	for i, h := range head {
		index[strings.ToLower(strings.TrimSpace(h))] = i
	}
	vertical := true
	for _, c := range lineFields {
		if _, ok := index[strings.ToLower(c)]; !ok {
			vertical = false
			break
		}
	}
	if vertical {
		return text, nil
	}
	if _, ok := index[strings.ToLower(lineFields[0]+" 1")]; !ok {
		return text, nil
	}

	need := append([]string{key}, header...)
	for i := 1; i <= maxHorizontalLines; i++ {
		for _, c := range lineFields {
			need = append(need, fmt.Sprintf("%s %d", c, i))
		}
	}
	var errs []Error
	for _, c := range append([]string{key}, header...) {
		if _, ok := index[strings.ToLower(c)]; !ok {
			errs = append(errs, Error{Column: c, Message: fmt.Sprintf("The column %q is missing. Start from the template.", c)})
		}
	}
	if _, ok := index[strings.ToLower(lineFields[0]+" 1")]; !ok {
		errs = append(errs, Error{Column: lineFields[0] + " 1", Message: "Give at least the first line of each document."})
	}
	if len(errs) > 0 {
		return "", errs
	}

	var buf bytes.Buffer
	cw := csv.NewWriter(&buf)
	cols := append([]string{key}, header...)
	cols = append(cols, lineFields...)
	_ = cw.Write(cols)
	n := 1
	docs := 0
	for {
		rec, err := cr.Read()
		if err != nil {
			break
		}
		n++
		if n-1 > MaxRows {
			return "", []Error{{Message: fmt.Sprintf("A file can have up to %d rows. Split it into smaller files.", MaxRows)}}
		}
		field := func(name string) string {
			i, ok := index[strings.ToLower(name)]
			if !ok || i >= len(rec) {
				return ""
			}
			return strings.TrimSpace(rec[i])
		}
		if field(key) == "" {
			blank := true
			for _, c := range header {
				if field(c) != "" {
					blank = false
					break
				}
			}
			if blank {
				continue
			}
			errs = append(errs, Error{Row: n, Column: key, Message: "Give each row the key of its document."})
			continue
		}
		wrote := 0
		for i := 1; i <= maxHorizontalLines; i++ {
			line := make([]string, len(lineFields))
			any := false
			for j, c := range lineFields {
				line[j] = field(fmt.Sprintf("%s %d", c, i))
				if line[j] != "" {
					any = true
				}
			}
			if !any {
				continue
			}
			row := make([]string, 0, len(cols))
			row = append(row, field(key))
			if wrote == 0 {
				for _, c := range header {
					row = append(row, field(c))
				}
			} else {
				for range header {
					row = append(row, "")
				}
			}
			row = append(row, line...)
			_ = cw.Write(row)
			wrote++
		}
		if wrote == 0 {
			errs = append(errs, Error{Row: n, Column: lineFields[0] + " 1", Message: "Give at least one line on this document."})
			continue
		}
		docs++
	}
	cw.Flush()
	if docs == 0 && len(errs) == 0 {
		return "", []Error{{Message: "The file has no rows below the headings."}}
	}
	if docs > MaxDocs {
		errs = append(errs, Error{Message: fmt.Sprintf("A file can have up to %d documents.", MaxDocs)})
	}
	return buf.String(), errs
}
