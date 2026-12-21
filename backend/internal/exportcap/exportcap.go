// Package exportcap keeps a download from publishing a partial file.
package exportcap

import (
	"net/http"

	"spjerp/internal/httpx"
)

// Limit is the most rows one export may contain.
const Limit = 20000

// ErrTooLarge is returned before any file is written when the selection is larger than Limit.
var ErrTooLarge = &httpx.Problem{
	Status:  http.StatusUnprocessableEntity,
	Code:    "export_too_large",
	Message: "This export matches more than 20000 rows. Narrow the filters and export again. No file was written.",
}

// Over reports whether a fetch of Limit+1 rows found more than the limit.
func Over(n int) bool { return n > Limit }
