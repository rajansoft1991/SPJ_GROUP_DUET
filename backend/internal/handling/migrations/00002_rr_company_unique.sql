-- +goose Up
-- One railway receipt (RR) is one rake in the whole company, not only at a branch. A database from
-- an earlier H&T demo may already hold the same live RR at two branches: then nothing changes, and
-- the upgrade stops with the list, so those rakes are looked at (one cancelled, or its RR corrected)
-- before it is run again.
-- +goose StatementBegin
DO $$
DECLARE
  dup text;
BEGIN
  SELECT string_agg(format('RR %s: %s', r.rr, r.rakes), '; ' ORDER BY r.rr) INTO dup
    FROM (SELECT upper(j.rr_no) AS rr,
                 string_agg(format('rake %s at branch %s', j.job_no, b.code), ', ' ORDER BY b.code, j.job_no) AS rakes
            FROM handling_jobs j JOIN branches b ON b.id = j.branch_id
           WHERE j.status <> 'cancelled'
           GROUP BY j.company_id, upper(j.rr_no) HAVING count(*) > 1) r;
  IF dup IS NOT NULL THEN
    RAISE EXCEPTION 'H&T upgrade stopped: the same railway receipt is on more than one live rake (%). Cancel the wrong rake or correct its RR number, then run the upgrade again; nothing was changed.', dup;
  END IF;
END
$$;
-- +goose StatementEnd
DROP INDEX handling_jobs_rr_key;
CREATE UNIQUE INDEX handling_jobs_rr_key ON handling_jobs (company_id, upper(rr_no)) WHERE status <> 'cancelled';

-- +goose Down
DROP INDEX handling_jobs_rr_key;
CREATE UNIQUE INDEX handling_jobs_rr_key ON handling_jobs (branch_id, upper(rr_no)) WHERE status <> 'cancelled';
