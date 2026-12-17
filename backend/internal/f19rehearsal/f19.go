// Package f19rehearsal rehearses the F19 design (docs/F19_DEPARTMENT_DEFINITIONS.md): Department and
// Designation are group-level definitions with stable ids, a status and a change history, kept apart
// from the dated assignments that place an employment in a department, company and branch, and from
// reporting lines. It follows Rajan's owner policy of 2026-12-17 (docs/B04_OWNER_POLICY.md) and the
// F18 glossary (docs/F18_DEPARTMENTS_GLOSSARY.md).
//
// Rehearsal only. Apply refuses any database that is not a plainly disposable test database on this
// machine (internal/testdb), so it cannot run against a real database. No migration, start-up step,
// -release step or API route reaches it. Review reads the free-text department and designation on
// employees and lists them for an administrator; it never changes an employee row.
package f19rehearsal

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/testdb"
)

// Schema is the rehearsed design. Rules are in the database so every write path meets them.
const Schema = `
CREATE TABLE departments (
  id          uuid PRIMARY KEY,
  group_id    uuid NOT NULL REFERENCES company_groups(id),
  code        text NOT NULL CHECK (code ~ '^[A-Z][A-Z0-9_]{1,29}$'),
  name        text NOT NULL CHECK (btrim(name) <> ''),
  status      text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'inactive')),
  created_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (group_id, code)
);

CREATE TABLE designations (
  id             uuid PRIMARY KEY,
  group_id       uuid NOT NULL REFERENCES company_groups(id),
  department_id  uuid REFERENCES departments(id),   -- NULL: general, usable in any department
  code           text NOT NULL CHECK (code ~ '^[A-Z][A-Z0-9_]{1,29}$'),
  name           text NOT NULL CHECK (btrim(name) <> ''),
  status         text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'inactive')),
  created_at     timestamptz NOT NULL DEFAULT now(),
  UNIQUE (group_id, code)
);

CREATE TABLE definition_history (
  id          bigserial PRIMARY KEY,
  entity      text NOT NULL,
  entity_id   uuid NOT NULL,
  field       text NOT NULL,
  old_value   text,
  new_value   text,
  changed_at  timestamptz NOT NULL DEFAULT now()
);

-- One dated row per department membership of an employment (an employees row is one employment
-- with one employer company). The company and branch say where the work is done; a company other
-- than the employer is a shared-service placement. A row is never rewritten: only its end date may
-- be set, once, so history stays as it was.
CREATE TABLE employee_assignments (
  id              uuid PRIMARY KEY,
  employee_id     uuid NOT NULL REFERENCES employees(id),
  kind            text NOT NULL CHECK (kind IN ('primary', 'additional')),
  department_id   uuid NOT NULL REFERENCES departments(id),
  designation_id  uuid REFERENCES designations(id),
  company_id      uuid NOT NULL REFERENCES companies(id),
  branch_id       uuid REFERENCES branches(id),
  valid_from      date NOT NULL,
  valid_to        date,
  created_at      timestamptz NOT NULL DEFAULT now(),
  CHECK (valid_to IS NULL OR valid_to >= valid_from)
);

CREATE TABLE reporting_lines (
  id           uuid PRIMARY KEY,
  employee_id  uuid NOT NULL REFERENCES employees(id),
  manager_id   uuid NOT NULL REFERENCES employees(id),
  kind         text NOT NULL CHECK (kind IN ('primary', 'functional')),
  valid_from   date NOT NULL,
  valid_to     date,
  CHECK (employee_id <> manager_id),
  CHECK (valid_to IS NULL OR valid_to >= valid_from)
);

-- Free text found on employees, waiting for an administrator. A suggestion is never applied by
-- itself: every row starts in review.
CREATE TABLE legacy_text_review (
  id            uuid PRIMARY KEY,
  employee_id   uuid NOT NULL REFERENCES employees(id),
  field         text NOT NULL CHECK (field IN ('department', 'designation')),
  legacy_text   text NOT NULL,
  finding       text NOT NULL CHECK (finding IN ('one_match', 'ambiguous', 'no_match')),
  suggested_id  uuid,
  state         text NOT NULL DEFAULT 'review' CHECK (state IN ('review', 'confirmed', 'rejected')),
  decided_id    uuid,
  UNIQUE (employee_id, field)
);

CREATE FUNCTION f19_definition_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'DELETE' THEN
    RAISE EXCEPTION '% are never deleted; mark them inactive', TG_TABLE_NAME USING ERRCODE = '23514';
  END IF;
  IF NEW.id <> OLD.id OR NEW.group_id <> OLD.group_id OR NEW.code <> OLD.code THEN
    RAISE EXCEPTION 'the id, group and code of a % row are fixed', TG_TABLE_NAME USING ERRCODE = '23514';
  END IF;
  IF NEW.name <> OLD.name THEN
    INSERT INTO definition_history (entity, entity_id, field, old_value, new_value) VALUES (TG_TABLE_NAME, OLD.id, 'name', OLD.name, NEW.name);
  END IF;
  IF NEW.status <> OLD.status THEN
    INSERT INTO definition_history (entity, entity_id, field, old_value, new_value) VALUES (TG_TABLE_NAME, OLD.id, 'status', OLD.status, NEW.status);
  END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER departments_guard BEFORE UPDATE OR DELETE ON departments FOR EACH ROW EXECUTE FUNCTION f19_definition_guard();
CREATE TRIGGER designations_guard BEFORE UPDATE OR DELETE ON designations FOR EACH ROW EXECUTE FUNCTION f19_definition_guard();

CREATE FUNCTION f19_designation_check() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.department_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM departments WHERE id = NEW.department_id AND group_id = NEW.group_id) THEN
    RAISE EXCEPTION 'a designation can only be limited to a department of its own group' USING ERRCODE = '23514';
  END IF;
  IF TG_OP = 'UPDATE' AND NEW.department_id IS DISTINCT FROM OLD.department_id THEN
    RAISE EXCEPTION 'the department of a designation is fixed; make a new designation' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER designations_check BEFORE INSERT OR UPDATE ON designations FOR EACH ROW EXECUTE FUNCTION f19_designation_check();

CREATE FUNCTION f19_assignment_check() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  emp_group uuid; emp_from date; emp_to date;
  dep departments%ROWTYPE; des designations%ROWTYPE;
BEGIN
  IF TG_OP = 'DELETE' THEN
    RAISE EXCEPTION 'assignments are never deleted; end them with a date' USING ERRCODE = '23514';
  END IF;
  IF TG_OP = 'UPDATE' THEN
    IF (NEW.id, NEW.employee_id, NEW.kind, NEW.department_id, NEW.designation_id, NEW.company_id, NEW.branch_id, NEW.valid_from)
       IS DISTINCT FROM (OLD.id, OLD.employee_id, OLD.kind, OLD.department_id, OLD.designation_id, OLD.company_id, OLD.branch_id, OLD.valid_from)
       OR OLD.valid_to IS NOT NULL THEN
      RAISE EXCEPTION 'an assignment is history: only an open one may be given an end date' USING ERRCODE = '23514';
    END IF;
    SELECT e.leaving_date INTO emp_to FROM employees e WHERE e.id = NEW.employee_id;
    IF emp_to IS NOT NULL AND (NEW.valid_to IS NULL OR NEW.valid_to > emp_to) THEN
      RAISE EXCEPTION 'an assignment must fall inside the employment''s dates' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
  END IF;
  -- Lock the employment so two parallel inserts cannot both pass the overlap check.
  SELECT c.group_id, e.joining_date, e.leaving_date INTO emp_group, emp_from, emp_to
    FROM employees e JOIN companies c ON c.id = e.company_id WHERE e.id = NEW.employee_id FOR UPDATE OF e;
  SELECT * INTO dep FROM departments WHERE id = NEW.department_id;
  IF dep.group_id <> emp_group OR NOT EXISTS (SELECT 1 FROM companies WHERE id = NEW.company_id AND group_id = emp_group) THEN
    RAISE EXCEPTION 'an assignment cannot cross into another group' USING ERRCODE = '23514';
  END IF;
  IF NEW.branch_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM branches WHERE id = NEW.branch_id AND company_id = NEW.company_id) THEN
    RAISE EXCEPTION 'the branch must belong to the assignment''s company' USING ERRCODE = '23514';
  END IF;
  IF dep.status <> 'active' THEN
    RAISE EXCEPTION 'department % is inactive and cannot take new assignments', dep.code USING ERRCODE = '23514';
  END IF;
  IF NEW.designation_id IS NOT NULL THEN
    SELECT * INTO des FROM designations WHERE id = NEW.designation_id;
    IF des.group_id <> emp_group THEN
      RAISE EXCEPTION 'an assignment cannot cross into another group' USING ERRCODE = '23514';
    END IF;
    IF des.status <> 'active' THEN
      RAISE EXCEPTION 'designation % is inactive and cannot take new assignments', des.code USING ERRCODE = '23514';
    END IF;
    IF des.department_id IS NOT NULL AND des.department_id <> NEW.department_id THEN
      RAISE EXCEPTION 'designation % belongs to another department', des.code USING ERRCODE = '23514';
    END IF;
  END IF;
  IF NEW.valid_from < emp_from OR (emp_to IS NOT NULL AND (NEW.valid_to IS NULL OR NEW.valid_to > emp_to)) THEN
    RAISE EXCEPTION 'an assignment must fall inside the employment''s dates' USING ERRCODE = '23514';
  END IF;
  IF NEW.kind = 'primary' AND EXISTS (
       SELECT 1 FROM employee_assignments a WHERE a.employee_id = NEW.employee_id AND a.kind = 'primary'
         AND daterange(a.valid_from, a.valid_to, '[]') && daterange(NEW.valid_from, NEW.valid_to, '[]')) THEN
    RAISE EXCEPTION 'an employment has one primary department at a time' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER employee_assignments_check BEFORE INSERT OR UPDATE OR DELETE ON employee_assignments FOR EACH ROW EXECUTE FUNCTION f19_assignment_check();

-- A reporting line is history, like an assignment: it is never deleted or rewritten, and only an
-- open line may be given an end date, once. A line must fall inside the employment of both people.
CREATE FUNCTION f19_line_inside(emp uuid, from_d date, to_d date) RETURNS boolean LANGUAGE sql STABLE AS $$
  SELECT from_d >= e.joining_date AND (e.leaving_date IS NULL OR (to_d IS NOT NULL AND to_d <= e.leaving_date))
    FROM employees e WHERE e.id = emp
$$;

CREATE FUNCTION f19_reporting_check() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE g1 uuid; g2 uuid;
BEGIN
  IF TG_OP = 'DELETE' THEN
    RAISE EXCEPTION 'reporting lines are never deleted; end them with a date' USING ERRCODE = '23514';
  END IF;
  IF NEW.valid_to IS NOT NULL AND NEW.valid_to < NEW.valid_from THEN
    RAISE EXCEPTION 'the end date (valid_to) of a reporting line cannot be before its start' USING ERRCODE = '23514';
  END IF;
  IF NOT f19_line_inside(NEW.employee_id, NEW.valid_from, NEW.valid_to) THEN
    RAISE EXCEPTION 'a reporting line must fall inside the employee''s employment' USING ERRCODE = '23514';
  END IF;
  IF NOT f19_line_inside(NEW.manager_id, NEW.valid_from, NEW.valid_to) THEN
    RAISE EXCEPTION 'a reporting line must fall inside the manager''s employment' USING ERRCODE = '23514';
  END IF;
  IF TG_OP = 'UPDATE' THEN
    IF (NEW.id, NEW.employee_id, NEW.manager_id, NEW.kind, NEW.valid_from) IS DISTINCT FROM (OLD.id, OLD.employee_id, OLD.manager_id, OLD.kind, OLD.valid_from)
       OR OLD.valid_to IS NOT NULL THEN
      RAISE EXCEPTION 'a reporting line is history: only an open one may be given an end date' USING ERRCODE = '23514';
    END IF;
    -- Ending a line only shortens it, so it cannot add a second primary manager or a circle.
    RETURN NEW;
  END IF;
  -- One lock for all reporting changes of the database keeps the cycle check safe under concurrency.
  PERFORM pg_advisory_xact_lock(hashtextextended('f19 reporting lines', 19));
  SELECT c.group_id INTO g1 FROM employees e JOIN companies c ON c.id = e.company_id WHERE e.id = NEW.employee_id;
  SELECT c.group_id INTO g2 FROM employees e JOIN companies c ON c.id = e.company_id WHERE e.id = NEW.manager_id;
  IF g1 <> g2 THEN
    RAISE EXCEPTION 'a reporting line cannot cross into another group' USING ERRCODE = '23514';
  END IF;
  IF NEW.kind = 'primary' AND EXISTS (
       SELECT 1 FROM reporting_lines r WHERE r.employee_id = NEW.employee_id AND r.kind = 'primary' AND r.id <> NEW.id
         AND daterange(r.valid_from, r.valid_to, '[]') && daterange(NEW.valid_from, NEW.valid_to, '[]')) THEN
    RAISE EXCEPTION 'an employee has one primary manager at a time' USING ERRCODE = '23514';
  END IF;
  -- Refuse a line whose manager already reports, directly or through others, to the employee on
  -- some day of the new line. The days carried up the chain are the intersection of every line on
  -- the way, so links that never hold on the same day do not make a circle.
  IF EXISTS (
    WITH RECURSIVE up(emp, during) AS (
      SELECT NEW.manager_id, daterange(NEW.valid_from, NEW.valid_to, '[]')
      UNION
      SELECT r.manager_id, up.during * daterange(r.valid_from, r.valid_to, '[]')
        FROM reporting_lines r JOIN up ON r.employee_id = up.emp
       WHERE up.during && daterange(r.valid_from, r.valid_to, '[]'))
    SELECT 1 FROM up WHERE emp = NEW.employee_id) THEN
    RAISE EXCEPTION 'this reporting line would make a circle' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER reporting_lines_check BEFORE INSERT OR UPDATE OR DELETE ON reporting_lines FOR EACH ROW EXECUTE FUNCTION f19_reporting_check();

-- An employment whose assignments an administrator has finished. A historic import stays out of
-- this list until it is resolved, so no primary department is forced on it. Once listed, every day
-- of the employment has exactly one primary department, checked at commit so a move inside the
-- employment (end one, start the next) can be made in one transaction.
CREATE TABLE assignment_finalisations (
  employee_id   uuid PRIMARY KEY REFERENCES employees(id),
  finalised_at  timestamptz NOT NULL DEFAULT now()
);

CREATE FUNCTION f19_finalisation_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  RAISE EXCEPTION 'a finalisation is never removed or changed' USING ERRCODE = '23514';
END $$;
CREATE TRIGGER assignment_finalisations_guard BEFORE UPDATE OR DELETE ON assignment_finalisations FOR EACH ROW EXECUTE FUNCTION f19_finalisation_guard();

CREATE FUNCTION f19_primary_cover(emp uuid) RETURNS void LANGUAGE plpgsql AS $$
DECLARE j date; l date; got datemultirange;
BEGIN
  IF NOT EXISTS (SELECT 1 FROM assignment_finalisations WHERE employee_id = emp) THEN
    RETURN;
  END IF;
  SELECT joining_date, leaving_date INTO j, l FROM employees WHERE id = emp;
  SELECT coalesce(range_agg(daterange(valid_from, valid_to, '[]')), '{}') INTO got
    FROM employee_assignments WHERE employee_id = emp AND kind = 'primary';
  IF got <> datemultirange(daterange(j, l, '[]')) THEN
    RAISE EXCEPTION 'a finalised employment needs exactly one primary department on every day of its dates' USING ERRCODE = '23514';
  END IF;
END $$;

CREATE FUNCTION f19_cover_after() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  PERFORM f19_primary_cover(NEW.employee_id);
  RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER assignment_finalisations_cover AFTER INSERT ON assignment_finalisations
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION f19_cover_after();
CREATE CONSTRAINT TRIGGER employee_assignments_cover AFTER INSERT OR UPDATE ON employee_assignments
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION f19_cover_after();

-- When an employment's own dates change, its assignments and the reporting lines of both people
-- must still fall inside them, and a finalised one keeps its primary department on every day.
-- Checked at commit, so ending an assignment and the employment can be done in one transaction.
CREATE FUNCTION f19_employment_dates() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF EXISTS (SELECT 1 FROM employee_assignments a WHERE a.employee_id = NEW.id
               AND (a.valid_from < NEW.joining_date OR (NEW.leaving_date IS NOT NULL AND (a.valid_to IS NULL OR a.valid_to > NEW.leaving_date)))) THEN
    RAISE EXCEPTION 'an assignment must fall inside the employment''s dates' USING ERRCODE = '23514';
  END IF;
  IF EXISTS (SELECT 1 FROM reporting_lines r WHERE (r.employee_id = NEW.id OR r.manager_id = NEW.id)
               AND NOT f19_line_inside(NEW.id, r.valid_from, r.valid_to)) THEN
    RAISE EXCEPTION 'a reporting line must fall inside both employments; end it first' USING ERRCODE = '23514';
  END IF;
  PERFORM f19_primary_cover(NEW.id);
  RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER employees_f19_dates AFTER UPDATE OF joining_date, leaving_date ON employees
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION f19_employment_dates();
`

// Disposable refuses a pool that is not a plainly disposable local test database.
func Disposable(pool *pgxpool.Pool) error {
	if err := testdb.Check(pool.Config().ConnString()); err != nil {
		return fmt.Errorf("f19 rehearsal runs only on a disposable test database: %w", err)
	}
	return nil
}

// Apply adds the rehearsed schema to a disposable test database, in one transaction.
func Apply(ctx context.Context, pool *pgxpool.Pool) error {
	if err := Disposable(pool); err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, Schema)
		return err
	})
}

// ReviewItem is one free-text value found on an employee.
type ReviewItem struct {
	Employee  uuid.UUID  `json:"employee"`
	Field     string     `json:"field"`
	Text      string     `json:"text"`
	Finding   string     `json:"finding"`
	Suggested *uuid.UUID `json:"suggested,omitempty"`
}

// Review lists the free-text department and designation of every employee of the group against the
// group's active definitions, matched by code or name, trimmed and case-insensitively. One match is
// only a suggestion; none is applied. Rows already listed are kept as they are. Employees are
// never changed.
func Review(ctx context.Context, pool *pgxpool.Pool, group uuid.UUID) ([]ReviewItem, error) {
	if err := Disposable(pool); err != nil {
		return nil, err
	}
	var items []ReviewItem
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
WITH texts AS (
  SELECT e.id, f.field, btrim(f.txt) AS txt
    FROM employees e JOIN companies c ON c.id = e.company_id
   CROSS JOIN LATERAL (VALUES ('department', e.department), ('designation', e.designation)) AS f(field, txt)
   WHERE c.group_id = $1 AND btrim(f.txt) <> ''),
defs AS (
  SELECT 'department' AS field, id, code, name FROM departments WHERE group_id = $1 AND status = 'active'
  UNION ALL
  SELECT 'designation', id, code, name FROM designations WHERE group_id = $1 AND status = 'active')
SELECT t.id, t.field, t.txt,
       (SELECT array_agg(d.id ORDER BY d.code) FROM defs d WHERE d.field = t.field AND (upper(d.code) = upper(t.txt) OR upper(btrim(d.name)) = upper(t.txt)))
  FROM texts t ORDER BY t.id, t.field`, group)
		if err != nil {
			return err
		}
		for rows.Next() {
			var it ReviewItem
			var ids []uuid.UUID
			if err := rows.Scan(&it.Employee, &it.Field, &it.Text, &ids); err != nil {
				return err
			}
			switch len(ids) {
			case 0:
				it.Finding = "no_match"
			case 1:
				it.Finding = "one_match"
				id := ids[0]
				it.Suggested = &id
			default:
				it.Finding = "ambiguous"
			}
			items = append(items, it)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for _, it := range items {
			if _, err := tx.Exec(ctx, `INSERT INTO legacy_text_review (id, employee_id, field, legacy_text, finding, suggested_id)
VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (employee_id, field) DO NOTHING`, uuid.New(), it.Employee, it.Field, it.Text, it.Finding, it.Suggested); err != nil {
				return err
			}
		}
		return nil
	})
	return items, err
}
