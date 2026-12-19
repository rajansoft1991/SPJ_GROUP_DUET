package tax

import (
	"encoding/csv"
	"strings"
	"testing"
)

func TestF29CSVCells(t *testing.T) {
	row := []string{"=1+2", "  +3*2", "\t@value", "\ufeff-2+3", "\ntext", "-12.50", "19.99", "ordinary, text", "'=literal"}
	var out strings.Builder
	if err := NewCSVWriter(&out).WriteAll([][]string{row}); err != nil {
		t.Fatal(err)
	}
	got, err := csv.NewReader(strings.NewReader(out.String())).Read()
	if err != nil || len(got) != len(row) || row[0] != "=1+2" {
		t.Fatal("changed input or malformed CSV")
	}
	for i, s := range row {
		want := s
		if i < 5 {
			want = "'" + s
		}
		if got[i] != want || SafeCell(want) != want {
			t.Errorf("cell %d not protected or double escaped", i)
		}
	}
}
