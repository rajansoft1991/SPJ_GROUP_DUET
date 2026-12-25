-- BOUNCE-01 (Rajan, OD6, 22 Dec 2026, "Bounce ki tareekh"): when an approved receipt or payment is
-- cancelled, because its cheque bounced or for another reason, the reversal posts on the date the
-- cancellation takes effect, not on the original date, so reports for earlier dates do not change.
-- The payment keeps that date and whether the cheque bounced. Rows cancelled before this change were
-- reversed on their own date; they keep a NULL date.
-- +goose Up
ALTER TABLE payments ADD COLUMN cancel_effective_on date;
ALTER TABLE payments ADD COLUMN bounced boolean NOT NULL DEFAULT false;
ALTER TABLE payments ADD CONSTRAINT payments_cancel_effective_check
  CHECK ((cancel_effective_on IS NULL OR (status = 'cancelled' AND cancel_effective_on >= payment_date))
         AND (NOT bounced OR cancel_effective_on IS NOT NULL));
-- +goose Down
ALTER TABLE payments DROP CONSTRAINT IF EXISTS payments_cancel_effective_check;
ALTER TABLE payments DROP COLUMN IF EXISTS bounced;
ALTER TABLE payments DROP COLUMN IF EXISTS cancel_effective_on;
