package httpx

import (
	"net/http"
	"strconv"
)

// MaxPage is the most rows one page of a View List returns (Duet D2.6, T-standards). "All" in a
// list is paged at this size, so no row is dropped and no request reads without a limit.
const MaxPage = 500

// PageSize reads the pageSize of a View List request: the row sizes 5, 10, 15, 20, 25, 50, 100 and
// 500, or any custom size from 1 to 500. Anything else, or nothing, gives def.
func PageSize(r *http.Request, def int) int {
	n, err := strconv.Atoi(r.URL.Query().Get("pageSize"))
	if err != nil || n < 1 {
		return def
	}
	if n > MaxPage {
		return MaxPage
	}
	return n
}
