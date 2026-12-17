package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"spjerp/internal/admin"
	"spjerp/internal/db"
)

// errCodeDuplicates makes -code-check exit with status 1 when a scope holds the same code twice.
var errCodeDuplicates = errors.New("codes used twice in one scope are listed above; an owner decides, nothing was changed")

// runCodeCheck is the read-only preflight for CODE-LOCK-01 (B04): it prints one JSON line per
// existing code that a new code could not have today, and per row whose code is used twice in its
// scope, and changes nothing. Codes made under older rules keep working and stay locked; they are
// listed for review only, so they do not change the exit status. Duplicates do.
func runCodeCheck(ctx context.Context, url string) error {
	if err := db.Preflight(ctx, url); err != nil {
		return err
	}
	pool, err := db.Open(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()
	found, err := admin.CodeProblems(ctx, pool)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	dup := false
	for _, f := range found {
		dup = dup || f.Problem == "duplicate"
		if err := enc.Encode(f); err != nil {
			return err
		}
	}
	if dup {
		return errCodeDuplicates
	}
	fmt.Printf("code-check: %d code(s) made under older rules listed for review; no code is used twice in its scope\n", len(found))
	return nil
}
