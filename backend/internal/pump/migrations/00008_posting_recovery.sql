-- Fixed Pump FPR-03 (Rajan's review of 1 Jan 2027): an upgrade guard for shifts reopened under an
-- earlier version. Forward only.
--
-- Up to schema 7 (d1d374e and before), reopening a closed shift for correction cancelled what its
-- close had posted: its receipts and invoices were cancelled through Common, its journal reversed,
-- the links to them cleared, and the round's record kept them under before.cancelled. The reclose
-- then posted the corrected shift again. From FPR-01 a reopen keeps every posting (the round's record
-- says before.vouchersKept), and the reclose posts nothing, while settlement, the tank book and the
-- reports count a shift in correction as posted.
--
-- A shift still in correction from the old reopen therefore has nothing posted, yet would count as
-- posted and could reclose without postings. Such a round is told apart by its own audited record:
-- only a round whose record says vouchersKept is a retained-posting correction. Any other shift in
-- correction (the record shows the old cancellation, or says neither) reads recovery: it is kept out
-- of every posted total, and it neither recloses, nor is settled against, nor lets the branch open a
-- new shift or close its day. Nothing else changes: the shift, its day, rows, round history, voucher
-- numbers, cancelled documents and reversed journals all stay as they are. Putting its postings back
-- is a financial change and waits on the approved Common contract (C-AMEND-1).
--
-- The trigger applies the same rule to a reopen made later by an older build against this schema
-- (a rolling deploy or a rollback of the binary), so such a shift never reads as posted either.

-- +goose Up
ALTER TABLE pump_shifts DROP CONSTRAINT pump_shifts_status_check;
ALTER TABLE pump_shifts ADD CONSTRAINT pump_shifts_status_check CHECK (status IN ('open', 'closed', 'reversed', 'correction', 'recovery'));
ALTER TABLE pump_shifts
  ADD COLUMN recovery_cause text CHECK (recovery_cause IN ('legacy_reversed', 'unproven')),
  ADD COLUMN recovery_since timestamptz;
ALTER TABLE pump_shifts ADD CONSTRAINT pump_shifts_recovery
  CHECK (status <> 'recovery' OR (recovery_cause IS NOT NULL AND recovery_since IS NOT NULL));

-- +goose StatementBegin
CREATE FUNCTION pump_shift_recovery_check() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  rec jsonb;
BEGIN
  SELECT c.before INTO rec FROM pump_shift_corrections c WHERE c.shift_id = NEW.id AND c.round = NEW.correction_round;
  IF rec IS NULL OR rec -> 'vouchersKept' IS DISTINCT FROM 'true'::jsonb THEN
    NEW.status := 'recovery';
    NEW.recovery_cause := CASE WHEN rec ? 'cancelled' THEN 'legacy_reversed' ELSE 'unproven' END;
    NEW.recovery_since := now();
  END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd

CREATE TRIGGER pump_shift_recovery BEFORE INSERT OR UPDATE OF status ON pump_shifts
  FOR EACH ROW WHEN (NEW.status = 'correction') EXECUTE FUNCTION pump_shift_recovery_check();

UPDATE pump_shifts s
   SET status = 'recovery',
       recovery_cause = CASE WHEN c.before ? 'cancelled' THEN 'legacy_reversed' ELSE 'unproven' END,
       recovery_since = now()
  FROM pump_shifts x LEFT JOIN pump_shift_corrections c ON c.shift_id = x.id AND c.round = x.correction_round
 WHERE s.id = x.id AND s.status = 'correction'
   AND (c.before IS NULL OR c.before -> 'vouchersKept' IS DISTINCT FROM 'true'::jsonb);

-- +goose Down
-- A shift in recovery would read as posted again under schema 7, so the step back is refused while
-- one stands; with none, it removes only what Up added.
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pump_shifts WHERE status = 'recovery') THEN
    RAISE EXCEPTION 'pump shifts in recovery: schema 7 would count them as posted; recover them before stepping back';
  END IF;
END
$$;
-- +goose StatementEnd
DROP TRIGGER IF EXISTS pump_shift_recovery ON pump_shifts;
DROP FUNCTION IF EXISTS pump_shift_recovery_check();
ALTER TABLE pump_shifts DROP CONSTRAINT IF EXISTS pump_shifts_recovery;
ALTER TABLE pump_shifts DROP COLUMN IF EXISTS recovery_since, DROP COLUMN IF EXISTS recovery_cause;
ALTER TABLE pump_shifts DROP CONSTRAINT pump_shifts_status_check;
ALTER TABLE pump_shifts ADD CONSTRAINT pump_shifts_status_check CHECK (status IN ('open', 'closed', 'reversed', 'correction'));
