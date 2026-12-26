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

var errVoucherPreflight = errors.New("voucher rewrite collisions are listed above; nothing was changed")

// runVoucherPreflight is the read-only numbering check. It prints one JSON line per stored
// number whose rewrite would collide inside the named company, and changes nothing.
func runVoucherPreflight(ctx context.Context, url, group, company string) error {
	if company == "" {
		return errors.New("voucher-preflight needs -company with the company id, or the company code together with -group")
	}
	if err := db.Preflight(ctx, url); err != nil {
		return err
	}
	pool, err := db.Open(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()
	found, err := admin.VoucherPreflight(ctx, pool, group, company)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	for _, f := range found {
		if err := enc.Encode(f); err != nil {
			return err
		}
	}
	if len(found) > 0 {
		return errVoucherPreflight
	}
	fmt.Printf("voucher-preflight: company %s has no rewrite collision in its stored numbers\n", company)
	return nil
}
