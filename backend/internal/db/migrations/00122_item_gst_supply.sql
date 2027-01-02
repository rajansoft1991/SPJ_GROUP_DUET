-- +goose Up
-- A saved GST rate of 0 with the default class stays nil-rated. An explicit non-GST,
-- exempt or nil class is left as saved.
-- +goose StatementBegin
CREATE FUNCTION items_gst_supply_default() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.gst_rate = 0 AND NEW.gst_supply = 'taxable' THEN
    NEW.gst_supply := 'nil';
  END IF;
  RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER items_gst_supply BEFORE INSERT OR UPDATE OF gst_rate, gst_supply ON items
  FOR EACH ROW EXECUTE FUNCTION items_gst_supply_default();

UPDATE items SET gst_supply = 'nil' WHERE gst_rate = 0 AND gst_supply = 'taxable';

-- +goose Down
DROP TRIGGER IF EXISTS items_gst_supply ON items;
DROP FUNCTION IF EXISTS items_gst_supply_default();
