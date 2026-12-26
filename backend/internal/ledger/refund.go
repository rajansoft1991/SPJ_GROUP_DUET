package ledger

import "fmt"

// RefundedOf is the SQL for how much of a receipt or payment approved refund vouchers have paid
// back (DUET-FIX 03): the party lines of posted RF vouchers that name it, in rupees. pay is the
// SQL for the payment's id. A cancelled refund no longer counts, so its advance comes back.
func RefundedOf(pay string) string {
	return fmt.Sprintf(`COALESCE((SELECT sum(rl.debit + rl.credit) FROM journal_entries re JOIN journal_lines rl ON rl.entry_id = re.id
		 WHERE re.refund_payment_id = %s AND re.status = 'posted' AND re.deleted_at IS NULL AND rl.party_type IS NOT NULL), 0)`, pay)
}
