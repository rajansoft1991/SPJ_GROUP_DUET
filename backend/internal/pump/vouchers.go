package pump

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
)

// The vouchers a pump day posted through the shared engines, each with the record it came from,
// so a report row opens the shift and the shift opens its source voucher (MIS drill-down). It
// reads only: every voucher here was made by the shift close, the day close or a dip check.

// dayVoucher is one posted voucher of a pump day.
type dayVoucher struct {
	Kind     string     `json:"kind"`     // invoice, receipt, journal, stock_adjustment
	Resource string     `json:"resource"` // the Common resource whose VIEW opens it
	ID       uuid.UUID  `json:"id"`
	No       *string    `json:"no"`
	Date     string     `json:"date"`
	Amount   string     `json:"amount"`
	Status   string     `json:"status"`
	Shift    *int       `json:"shift"` // the shift that posted it; none for the day's own vouchers
	ShiftID  *uuid.UUID `json:"shiftId"`
	From     string     `json:"from"` // what in the pump posted it, e.g. "Bill lines" or "Tank dip T1"
}

// dayVouchersSQL lists the day's vouchers once each, by the pump record that posted them.
const dayVouchersSQL = `
WITH d AS (SELECT id, branch_id, day FROM pump_days WHERE id = $1),
s AS (SELECT sh.id, sh.shift_no FROM pump_shifts sh JOIN d ON sh.day_id = d.id),
inv AS (
  SELECT DISTINCT b.invoice_id AS id, s.id AS shift_id, s.shift_no, 'Bill lines' AS src FROM pump_shift_bills b JOIN s ON s.id = b.shift_id
  UNION SELECT c.invoice_id, s.id, s.shift_no, 'Counter sale' FROM pump_counter_sales c JOIN s ON s.id = c.shift_id WHERE c.invoice_id IS NOT NULL
  UNION SELECT r.invoice_id, s.id, s.shift_no, 'Summary sale' FROM pump_resolutions r JOIN s ON s.id = r.shift_id WHERE r.invoice_id IS NOT NULL
  UNION SELECT k.invoice_id, s.id, s.shift_no, 'Credit slip ' || k.slip_no FROM pump_credit_slips k JOIN s ON s.id = k.shift_id WHERE k.invoice_id IS NOT NULL
),
pay AS (
  SELECT t.payment_id AS id, s.id AS shift_id, s.shift_no, 'Tender ' || t.mode AS src FROM pump_tenders t JOIN s ON s.id = t.shift_id WHERE t.payment_id IS NOT NULL
  UNION SELECT l.payment_id, s.id, s.shift_no, 'Collection' FROM pump_cash_lines l JOIN s ON s.id = l.shift_id WHERE l.payment_id IS NOT NULL
),
jr AS (
  SELECT j.id, s.id AS shift_id, s.shift_no, 'Shift cash lines' AS src FROM journal_entries j
    JOIN unnest($2::uuid[], $3::uuid[]) AS k(key, shift_id) ON j.source = 'pump.shift' AND j.source_id = k.key JOIN s ON s.id = k.shift_id
  UNION SELECT j.id, s.id, s.shift_no, 'Cash difference' FROM journal_entries j JOIN pump_cash_handovers h ON j.source = 'pump.cashdiff' AND j.source_id = h.id JOIN s ON s.id = h.shift_id
  UNION SELECT j.id, NULL::uuid, NULL::int, 'Settlement' FROM journal_entries j JOIN pump_settlements st ON j.source = 'pump.settlement' AND j.source_id = st.id JOIN d ON st.branch_id = d.branch_id AND st.day = d.day
),
adj AS (
  SELECT p.adjustment_id AS id, 'Tank dip ' || t.code AS src FROM pump_dips p JOIN pump_tanks t ON t.id = p.tank_id JOIN d ON t.branch_id = d.branch_id
   WHERE p.adjustment_id IS NOT NULL AND (p.measured_at AT TIME ZONE 'Asia/Kolkata')::date = d.day
  UNION SELECT r.adjustment_id, 'Tanker receipt' FROM pump_receipts r JOIN d ON r.branch_id = d.branch_id
   WHERE r.adjustment_id IS NOT NULL AND (r.received_at AT TIME ZONE 'Asia/Kolkata')::date = d.day
)
SELECT 'invoice', 'sales.invoice', i.id, i.invoice_no, i.invoice_date::text, i.total::text, i.status, x.shift_no, x.shift_id, x.src
  FROM inv x JOIN sales_invoices i ON i.id = x.id
UNION ALL
SELECT 'receipt', 'finance.payment', p.id, p.payment_no, p.payment_date::text, p.amount::text, p.status, x.shift_no, x.shift_id, x.src
  FROM pay x JOIN payments p ON p.id = x.id
UNION ALL
SELECT 'journal', 'finance.journal', j.id, j.entry_no, j.entry_date::text, j.total::text, j.status, x.shift_no, x.shift_id, x.src
  FROM jr x JOIN journal_entries j ON j.id = x.id
UNION ALL
SELECT 'stock_adjustment', 'inventory.stock_adjustment', k.id, k.doc_no, k.doc_date::text, '0', k.status, NULL::int, NULL::uuid, x.src
  FROM adj x JOIN stock_docs k ON k.id = x.id
ORDER BY 8 NULLS LAST, 1, 4`

// dayVouchers answers GET /pump/days/{dayID}/vouchers.
func (h *Handler) dayVouchers(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "dayID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	q := begin(r)
	out := []dayVoucher{}
	err = h.tx(q, ResDay, authz.View, func(tx pgx.Tx) error {
		var branch uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT branch_id FROM pump_days WHERE id = $1`, id).Scan(&branch); err != nil {
			return err
		}
		if !q.branchAllowed(ResDay, authz.View, branch) {
			return errNoAccess
		}
		// A shift's journal stands under the key of the round that posted it.
		var keys, owners []uuid.UUID
		srows, err := tx.Query(q.ctx, `SELECT id, correction_round FROM pump_shifts WHERE day_id = $1`, id)
		if err != nil {
			return err
		}
		for srows.Next() {
			var sid uuid.UUID
			var round int
			if err := srows.Scan(&sid, &round); err != nil {
				srows.Close()
				return err
			}
			for _, k := range shiftJournalKeys(sid, round) {
				keys, owners = append(keys, k), append(owners, sid)
			}
		}
		srows.Close()
		if err := srows.Err(); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, dayVouchersSQL, id, keys, owners)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (dayVoucher, error) {
			var v dayVoucher
			return v, r.Scan(&v.Kind, &v.Resource, &v.ID, &v.No, &v.Date, &v.Amount, &v.Status, &v.Shift, &v.ShiftID, &v.From)
		})
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"vouchers": out})
}
