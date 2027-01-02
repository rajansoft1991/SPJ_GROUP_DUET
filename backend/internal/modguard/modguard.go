// Package modguard lets a plug-in business module refuse to be switched off while it has work
// in flight, and refuse a direct cancel of a voucher the module owns.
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

// ResetForTest clears guards. Tests only.
func ResetForTest() {
	mu.Lock()
	defer mu.Unlock()
	guards = map[string]Guard{}
	cancelGuards = nil
}

// Check runs the guard of a module the switch is turning off.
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

// Voucher kinds a cancel guard is asked about.
const (
	SalesInvoice = "sales_invoice"
	Payment      = "payment"
	PurchaseBill = "purchase_bill"
	StockDoc     = "stock_doc"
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

// CheckCancel asks every cancel guard about a voucher; the first refusal wins.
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
