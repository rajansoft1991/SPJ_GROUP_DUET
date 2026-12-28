package pump

import (
	"context"
	"net/http"
	"sync"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ---------- Contracts the Fuel station needs from Common (Duet D3; see docs/handoffs/DUET-D3.md) ----------

// C-HOLD-1, party credit hold. Rajan's D4 decision blocks billing a party on credit (a manual block,
// the credit limit exceeded, or a bill overdue more than 60 days, with an override for one bill).
// Common does not have it yet. The Fuel station asks before it books a delivery order and before it
// bills a credit delivery slip; until Common registers its check here, nothing is held. Common
// registers one function and the module needs no change.

// PartyHoldFunc says why a party may not be billed on credit now ("" when it may).
type PartyHoldFunc func(ctx context.Context, tx pgx.Tx, company, customer uuid.UUID) (string, error)

var (
	holdMu     sync.RWMutex
	partyHold_ PartyHoldFunc
)

// SetPartyHold registers Common's party credit hold check (nil removes it).
func SetPartyHold(f PartyHoldFunc) {
	holdMu.Lock()
	defer holdMu.Unlock()
	partyHold_ = f
}

func partyHold(q *req, tx pgx.Tx, customer uuid.UUID) error {
	holdMu.RLock()
	f := partyHold_
	holdMu.RUnlock()
	if f == nil || customer == uuid.Nil {
		return nil
	}
	msg, err := f(q.ctx, tx, q.company, customer)
	if err != nil {
		return err
	}
	if msg != "" {
		return problem(http.StatusConflict, "party_held", msg)
	}
	return nil
}

// C-PAY-1, payroll recovery. A salesman's shift shortage and a handover shortage recovered from an
// employee are owed under Salary advances; Common's payroll recovers them only as a typed "other
// deduction". Until payroll reads them per employee, recoverables lists each employee's amount for the
// month for the payroll clerk (Fuel station › Shortages), and the payroll draft takes it as typed.
