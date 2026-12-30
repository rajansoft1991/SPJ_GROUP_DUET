-- +goose Up
-- The India package keeps two official villages, panchayats, towns or post offices that share a
-- name under one parent when their source codes differ. Identity stays the source code. Other
-- catalogues keep one live name per parent. Police confidence keeps HIGH, MEDIUM and LOW, and also
-- stores the original numeric score from the source.
DROP INDEX reference_entries_name_key;
CREATE UNIQUE INDEX reference_entries_name_key ON reference_entries
  (group_id, catalogue, COALESCE(parent_id, '00000000-0000-0000-0000-000000000000'::uuid), lower(name))
  WHERE deleted_at IS NULL AND catalogue NOT IN ('village', 'town', 'post_office');

ALTER TABLE reference_entries DROP CONSTRAINT reference_entries_confidence_check;
ALTER TABLE reference_entries ADD CONSTRAINT reference_entries_confidence_allowed
  CHECK (confidence IS NULL OR confidence IN ('HIGH', 'MEDIUM', 'LOW') OR confidence ~ '^[0-9]+(\.[0-9]+)?$');

-- +goose Down
ALTER TABLE reference_entries DROP CONSTRAINT reference_entries_confidence_allowed;
ALTER TABLE reference_entries ADD CONSTRAINT reference_entries_confidence_check
  CHECK (confidence IS NULL OR confidence IN ('HIGH', 'MEDIUM', 'LOW'));
DROP INDEX reference_entries_name_key;
CREATE UNIQUE INDEX reference_entries_name_key ON reference_entries
  (group_id, catalogue, COALESCE(parent_id, '00000000-0000-0000-0000-000000000000'::uuid), lower(name)) WHERE deleted_at IS NULL;
