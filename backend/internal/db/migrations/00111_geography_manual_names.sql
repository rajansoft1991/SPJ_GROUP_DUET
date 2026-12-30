-- +goose Up
-- Same official names stay allowed only for verified source rows with distinct stable source ids.
-- A manual village, town or post office still has one live name per parent. source_id is the
-- package source id when the row has one; an LGD code is the stable id when source_id is empty.
ALTER TABLE reference_entries
  ADD COLUMN source_id text CHECK (source_id IS NULL OR (char_length(source_id) BETWEEN 1 AND 80 AND source_id = btrim(source_id)));

CREATE UNIQUE INDEX reference_entries_source_id_key ON reference_entries (group_id, catalogue, source_id)
  WHERE source_id IS NOT NULL AND deleted_at IS NULL;

DROP INDEX reference_entries_name_key;
CREATE UNIQUE INDEX reference_entries_name_key ON reference_entries
  (group_id, catalogue, COALESCE(parent_id, '00000000-0000-0000-0000-000000000000'::uuid), lower(name))
  WHERE deleted_at IS NULL AND source_id IS NULL AND lgd_code IS NULL;

-- +goose Down
DROP INDEX reference_entries_name_key;
CREATE UNIQUE INDEX reference_entries_name_key ON reference_entries
  (group_id, catalogue, COALESCE(parent_id, '00000000-0000-0000-0000-000000000000'::uuid), lower(name))
  WHERE deleted_at IS NULL AND catalogue NOT IN ('village', 'town', 'post_office');
DROP INDEX reference_entries_source_id_key;
ALTER TABLE reference_entries DROP COLUMN source_id;
