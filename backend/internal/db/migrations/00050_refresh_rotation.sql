-- +goose Up
-- A legacy previous token has no trustworthy rotation time. Its grace has ended.
ALTER TABLE sessions ADD COLUMN rotated_at timestamptz;

-- +goose Down
ALTER TABLE sessions DROP COLUMN rotated_at;
