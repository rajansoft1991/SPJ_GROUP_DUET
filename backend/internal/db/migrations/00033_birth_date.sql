-- +goose Up
-- Date of birth: the EPS pension share stops once a member is 58.
ALTER TABLE employees ADD COLUMN birth_date date,
  ADD CONSTRAINT employees_birth_before_joining CHECK (birth_date IS NULL OR birth_date < joining_date);

-- +goose Down
ALTER TABLE employees DROP CONSTRAINT employees_birth_before_joining, DROP COLUMN birth_date;
