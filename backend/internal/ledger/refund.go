package ledger

import "fmt"

// RefundedOf is the SQL for how much of a receipt or payment approved refund vouchers have paid
// back (DUET-FIX 03), in rupees: every posted RF voucher that names it, at any branch, also one the
// user's branch rights hide (payment_refunds, 00086). pay is the SQL for the payment's id. A
// cancelled refund no longer counts, so its advance comes back.
func RefundedOf(pay string) string {
	return fmt.Sprintf(`(SELECT refunded FROM payment_refunds(%s))`, pay)
}

// RefundsOf is the SQL for how many approved refund vouchers name the receipt or payment, at any
// branch (00086).
func RefundsOf(pay string) string {
	return fmt.Sprintf(`(SELECT refunds FROM payment_refunds(%s))`, pay)
}
