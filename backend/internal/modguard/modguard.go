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

// A business module can also refuse the cancelling of a voucher it posted, from the screen that
// would otherwise cancel it: a sales invoice, a receipt or a stock document that a closed pump
// shift stands on cannot be cancelled behind the shift's back.

// Voucher kinds a cancel guard is asked about.
const (
	SalesInvoice = "sales_invoice"
	Payment      = "payment"
	StockDoc     = "stock_doc"
	PurchaseBill = "purchase_bill" // an expense bill a business module posted (H&T gang, truck, railway)
)

// CancelGuard says why a voucher of the kind cannot be cancelled, or "" when it can.
type CancelGuard func(ctx context.Context, tx pgx.Tx, kind string, id uuid.UUID) (string, error)

var cancelGuards []CancelGuard

// RegisterCancel adds a cancel guard.
func RegisterCancel(g CancelGuard) {
	mu.Lock()
	defer mu.Unlock()
	cancelGuards = append(cancelGuards, g)
}

// CheckCancel asks every cancel guard about a voucher; the first refusal wins. It runs in the
// cancelling transaction, already scoped to the company.
func CheckCancel(ctx context.Context, tx pgx.Tx, kind string, id uuid.UUID) (string, error) {
	mu.RLock()
	list := append([]CancelGuard(nil), cancelGuards...)
	mu.RUnlock()
	for _, g := range list {
		if msg, err := g(ctx, tx, kind, id); err != nil || msg != "" {
			return msg, err
		}
	}
	return "", nil
}
