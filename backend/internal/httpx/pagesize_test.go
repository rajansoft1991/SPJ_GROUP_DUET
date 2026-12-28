package httpx

import (
	"net/http/httptest"
	"testing"
)

func TestPageSize(t *testing.T) {
	for q, want := range map[string]int{"": 25, "pageSize=5": 5, "pageSize=500": 500, "pageSize=9000": 500, "pageSize=0": 25, "pageSize=x": 25, "pageSize=37": 37, "pageSize=all": AllRows} {
		if got := PageSize(httptest.NewRequest("GET", "/x?"+q, nil), 25); got != want {
			t.Errorf("%q: %d, want %d", q, got, want)
		}
	}
}
