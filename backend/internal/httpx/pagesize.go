package httpx

import (
	"net/http"
	"strconv"
)

// MaxPage is the largest page a View List offers as a row size (Duet D2.6, T-standards).
const MaxPage = 500

// AllRows is what "All" asks for: every row of the list in one page, kept apart from the 500 row
// size. A list longer than this says so and asks for a narrower filter rather than reading
// without any limit.
const AllRows = 10000

// PageSize reads the pageSize of a View List request: the row sizes 5, 10, 15, 20, 25, 50, 100 and
// 500, any custom size from 1 to 500, or "all" (AllRows). Anything else, or nothing, gives def.
func PageSize(r *http.Request, def int) int {
	v := r.URL.Query().Get("pageSize")
	if v == "all" {
		return AllRows
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 {
		return def
	}
	if n > MaxPage {
		return MaxPage
	}
	return n
}
