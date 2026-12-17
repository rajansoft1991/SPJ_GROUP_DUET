package main

import (
	"context"
	"fmt"

	"spjerp/internal/auth"
	"spjerp/internal/config"
	"spjerp/internal/db"
)

// runMFAReset is the controlled emergency recovery from the server console (B05 F25): it lets a
// privileged user who lost both the authenticator app and the recovery codes sign in again and set
// two-step sign-in up afresh, without anyone turning the requirement off.
func runMFAReset(ctx context.Context, cfg config.Config, email, operator, reason string) error {
	if err := db.Preflight(ctx, cfg.DatabaseURL); err != nil {
		return err
	}
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := auth.NewService(pool, cfg, auth.NewMailer(cfg)).EmergencyResetMFA(ctx, email, operator, reason); err != nil {
		return fmt.Errorf("mfa-reset: %w", err)
	}
	fmt.Println("mfa-reset: done; the account is signed out everywhere and must set up two-step sign-in at the next sign-in")
	return nil
}
