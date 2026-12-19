package csvimport

import (
	"strings"
	"testing"
)

func TestF29CSVBoundary(t *testing.T) {
	cols := []string{"Code", "Name"}
	for _, txt := range []string{"Code,Name,code\nA,B,C", "Code,Name\nA,B,C", "Code,Name\nA,B\x00", "Code,Name\nA,\xff", "Code,Name\nA,B\nC,D", "Code,Name\nA,\"B", "Code,Name\nA," + strings.Repeat("x", 1<<20)} {
		if rows, errs := ReadRows(txt, cols, 1); rows != nil || len(errs) == 0 {
			t.Errorf("invalid CSV accepted, bytes=%d", len(txt))
		}
	}
	rows, errs := ReadRows("\ufeffName,Code\r\n\"B,C\",A\r\n", cols, 1)
	if len(errs) != 0 || len(rows) != 1 || rows[0].Fields["Name"] != "B,C" {
		t.Error("valid UTF-8 template rejected")
	}
}
