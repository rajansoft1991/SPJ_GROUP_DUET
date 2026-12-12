-- +goose Up
-- Organisation tree:
-- group -> category -> sub-category -> type of business -> company (one or more types) -> branch
CREATE TABLE company_groups (
  id          uuid PRIMARY KEY,
  code        text UNIQUE NOT NULL,
  name        text NOT NULL,
  status      text NOT NULL DEFAULT 'active' CHECK (status IN ('active','inactive')),
  created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE business_categories (
  id          uuid PRIMARY KEY,
  group_id    uuid NOT NULL REFERENCES company_groups(id),
  code        text NOT NULL,
  name        text NOT NULL,
  sort_order  int NOT NULL DEFAULT 0,
  UNIQUE (group_id, code)
);

CREATE TABLE business_sub_categories (
  id           uuid PRIMARY KEY,
  category_id  uuid NOT NULL REFERENCES business_categories(id),
  code         text NOT NULL,
  name         text NOT NULL,
  sort_order   int NOT NULL DEFAULT 0,
  UNIQUE (category_id, code)
);

CREATE TABLE business_types (
  id               uuid PRIMARY KEY,
  sub_category_id  uuid NOT NULL REFERENCES business_sub_categories(id),
  code             text NOT NULL,
  name             text NOT NULL,
  sort_order       int NOT NULL DEFAULT 0,
  UNIQUE (sub_category_id, code)
);

CREATE TABLE companies (
  id                uuid PRIMARY KEY,
  group_id          uuid NOT NULL REFERENCES company_groups(id),
  code              text NOT NULL,
  legal_name        text NOT NULL,
  short_name        text NOT NULL,
  tax_id            text,
  base_currency     char(3) NOT NULL,
  fiscal_year_start smallint NOT NULL CHECK (fiscal_year_start BETWEEN 1 AND 12),
  status            text NOT NULL DEFAULT 'active' CHECK (status IN ('active','inactive')),
  created_at        timestamptz NOT NULL DEFAULT now(),
  UNIQUE (group_id, code)
);

-- A company has one or more types of business; exactly one is primary.
CREATE TABLE company_business_types (
  company_id        uuid REFERENCES companies(id) ON DELETE CASCADE,
  business_type_id  uuid REFERENCES business_types(id),
  is_primary        boolean NOT NULL DEFAULT false,
  added_at          timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (company_id, business_type_id)
);
CREATE UNIQUE INDEX one_primary_type ON company_business_types (company_id) WHERE is_primary;
CREATE INDEX company_business_types_type ON company_business_types (business_type_id);

-- Each type linked to a company must belong to the company's own group.
-- +goose StatementBegin
CREATE FUNCTION check_company_type_group() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NOT EXISTS (
    SELECT 1
    FROM companies c
    JOIN business_types t          ON t.id = NEW.business_type_id
    JOIN business_sub_categories s ON s.id = t.sub_category_id
    JOIN business_categories k     ON k.id = s.category_id
    WHERE c.id = NEW.company_id AND k.group_id = c.group_id
  ) THEN
    RAISE EXCEPTION 'type of business % is not in the group of company %',
      NEW.business_type_id, NEW.company_id;
  END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd

CREATE TRIGGER company_business_types_same_group
  BEFORE INSERT OR UPDATE ON company_business_types
  FOR EACH ROW EXECUTE FUNCTION check_company_type_group();

CREATE TABLE branches (                                -- branch or location
  id          uuid PRIMARY KEY,
  company_id  uuid NOT NULL REFERENCES companies(id),
  code        text NOT NULL,
  name        text NOT NULL,
  kind        text NOT NULL DEFAULT 'branch'
              CHECK (kind IN ('head_office','branch','plant','warehouse','store','office')),
  address     jsonb,
  is_active   boolean NOT NULL DEFAULT true,
  UNIQUE (company_id, code)
);

-- +goose Down
DROP TABLE branches;
DROP TRIGGER company_business_types_same_group ON company_business_types;
DROP FUNCTION check_company_type_group();
DROP TABLE company_business_types;
DROP TABLE companies;
DROP TABLE business_types;
DROP TABLE business_sub_categories;
DROP TABLE business_categories;
DROP TABLE company_groups;
