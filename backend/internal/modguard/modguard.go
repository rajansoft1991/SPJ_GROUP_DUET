// Package modguard lets a plug-in business module refuse to be switched off while it has work
// in flight (an open day, a document waiting for its check). Switching a module off never deletes
// its records: switched on again, everything posted is there as before. A module registers its
// guard once at start; the company module switch asks every guard of a module it turns off.
package modguard

import (
	"context"
	"sync"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Guard says why the module cannot be switched off for the company now, or "" when it can.
type Guard func(ctx context.Context, tx pgx.Tx, company uuid.UUID) (string, error)

var (
	mu     sync.RWMutex
	guards = map[string]Guard{}
)

// Register sets the guard of a module code.
func Register(code string, g Guard) {
	mu.Lock()
	defer mu.Unlock()
	guards[code] = g
}

// Check runs the guard of a module the switch is turning off. It scopes the transaction to the
// company first, so the module's own tables answer under row-level security.
func Check(ctx context.Context, tx pgx.Tx, company uuid.UUID, code string) (string, error) {
	mu.RLock()
	g := guards[code]
	mu.RUnlock()
	if g == nil {
		return "", nil
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('app.company_ids', $1, true)`, "{"+company.String()+"}"); err != nil {
		return "", err
	}
	return g(ctx, tx, company)
}
