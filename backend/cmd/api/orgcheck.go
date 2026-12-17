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

// errOrgProblems makes -org-check exit with status 1 when it lists a company.
var errOrgProblems = errors.New("companies without exactly one valid primary type of business are listed above")

// runOrgCheck is the read-only preflight for F16: it prints one JSON line per company that
// breaks the primary type rule and changes nothing.
func runOrgCheck(ctx context.Context, url string) error {
	if err := db.Preflight(ctx, url); err != nil {
		return err
	}
	pool, err := db.Open(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()
	problems, err := admin.PrimaryTypeProblems(ctx, pool)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	for _, p := range problems {
		if err := enc.Encode(p); err != nil {
			return err
		}
	}
	if len(problems) > 0 {
		return errOrgProblems
	}
	fmt.Println("org-check: every company has exactly one valid primary type of business")
	return nil
}
