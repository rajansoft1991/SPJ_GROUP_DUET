-- +goose Up
-- Catalogue of modules, resources (screens and documents) and actions
CREATE TABLE modules (
  id          smallserial PRIMARY KEY,
  code        text UNIQUE NOT NULL,                -- sales, inventory, finance
  name        text NOT NULL,
  sort_order  int NOT NULL DEFAULT 0
);

CREATE TABLE resources (
  id          serial PRIMARY KEY,
  module_id   smallint NOT NULL REFERENCES modules(id),
  code        text UNIQUE NOT NULL,                -- sales.invoice
  name        text NOT NULL,
  sort_order  int NOT NULL DEFAULT 0
);

CREATE TABLE actions (
  id    smallint PRIMARY KEY,
  code  text UNIQUE NOT NULL,                      -- VIEW, READ, CREATE, EDIT, ...
  bit   bigint UNIQUE NOT NULL                     -- 1, 2, 4, 8, ...
);

CREATE TABLE resource_actions (                    -- which actions a resource supports
  resource_id int      REFERENCES resources(id) ON DELETE CASCADE,
  action_id   smallint REFERENCES actions(id),
  PRIMARY KEY (resource_id, action_id)
);

-- Module lists, inherited down the tree
CREATE TABLE business_category_modules (           -- default list of a category
  category_id uuid     REFERENCES business_categories(id) ON DELETE CASCADE,
  module_id   smallint REFERENCES modules(id),
  PRIMARY KEY (category_id, module_id)
);

CREATE TABLE business_sub_category_modules (       -- sub-category changes to that list
  sub_category_id uuid     REFERENCES business_sub_categories(id) ON DELETE CASCADE,
  module_id       smallint REFERENCES modules(id),
  enabled         boolean NOT NULL,                -- true = add, false = remove
  PRIMARY KEY (sub_category_id, module_id)
);

CREATE TABLE business_type_modules (               -- type-level changes
  business_type_id uuid     REFERENCES business_types(id) ON DELETE CASCADE,
  module_id        smallint REFERENCES modules(id),
  enabled          boolean NOT NULL,
  PRIMARY KEY (business_type_id, module_id)
);

CREATE TABLE company_modules (                     -- the company's final switch
  company_id  uuid     REFERENCES companies(id) ON DELETE CASCADE,
  module_id   smallint REFERENCES modules(id),
  enabled     boolean NOT NULL,
  changed_by  uuid REFERENCES users(id),
  changed_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (company_id, module_id)
);

-- Each type's list: type change, else sub-category change, else category default
CREATE VIEW business_type_enabled_modules AS
SELECT t.id AS business_type_id, m.id AS module_id
FROM business_types t
JOIN business_sub_categories s ON s.id = t.sub_category_id
CROSS JOIN modules m
LEFT JOIN business_type_modules tm
       ON tm.business_type_id = t.id AND tm.module_id = m.id
LEFT JOIN business_sub_category_modules sm
       ON sm.sub_category_id = s.id AND sm.module_id = m.id
LEFT JOIN business_category_modules km
       ON km.category_id = s.category_id AND km.module_id = m.id
WHERE COALESCE(tm.enabled, sm.enabled, km.module_id IS NOT NULL);

-- A company: its own switch, else on when any of its types has the module
CREATE VIEW company_enabled_modules AS
SELECT c.id AS company_id, m.id AS module_id
FROM companies c
CROSS JOIN modules m
LEFT JOIN company_modules cm
       ON cm.company_id = c.id AND cm.module_id = m.id
WHERE COALESCE(cm.enabled, EXISTS (
        SELECT 1
        FROM company_business_types cbt
        JOIN business_type_enabled_modules tem
          ON tem.business_type_id = cbt.business_type_id
        WHERE cbt.company_id = c.id AND tem.module_id = m.id));

-- Roles and grants
CREATE TABLE roles (
  id                uuid PRIMARY KEY,
  group_id          uuid REFERENCES company_groups(id),          -- NULL = platform template
  company_id        uuid REFERENCES companies(id),               -- set = company custom role
  category_id       uuid REFERENCES business_categories(id),     -- optional: template for a category
  sub_category_id   uuid REFERENCES business_sub_categories(id), -- optional: for a sub-category
  business_type_id  uuid REFERENCES business_types(id),          -- optional: for a type
  code              text NOT NULL,
  name              text NOT NULL,
  description       text,
  is_system         boolean NOT NULL DEFAULT false,              -- Group Admin, Company Admin
  UNIQUE NULLS NOT DISTINCT (group_id, company_id, code)
);

CREATE TABLE role_permissions (
  role_id      uuid     REFERENCES roles(id) ON DELETE CASCADE,
  resource_id  int      REFERENCES resources(id) ON DELETE CASCADE,
  action_id    smallint REFERENCES actions(id),
  scope        text NOT NULL DEFAULT 'all'
               CHECK (scope IN ('own','all')),                 -- 'own' = own records only
  PRIMARY KEY (role_id, resource_id, action_id)
);

-- A role given to a user at exactly one level of the tree
CREATE TABLE role_assignments (
  id                uuid PRIMARY KEY,
  user_id           uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  role_id           uuid NOT NULL REFERENCES roles(id),
  group_id          uuid REFERENCES company_groups(id),
  category_id       uuid REFERENCES business_categories(id),
  sub_category_id   uuid REFERENCES business_sub_categories(id),
  business_type_id  uuid REFERENCES business_types(id),
  company_id        uuid REFERENCES companies(id),
  branch_id         uuid REFERENCES branches(id),
  valid_from        date NOT NULL DEFAULT current_date,
  valid_to          date,
  granted_by        uuid REFERENCES users(id),
  granted_at        timestamptz NOT NULL DEFAULT now(),
  CHECK (num_nonnulls(group_id, category_id, sub_category_id,
                      business_type_id, company_id, branch_id) = 1)
);
CREATE INDEX role_assignments_user ON role_assignments (user_id);
CREATE INDEX role_assignments_role ON role_assignments (role_id);

CREATE TABLE user_permission_overrides (
  user_id      uuid     REFERENCES users(id) ON DELETE CASCADE,
  company_id   uuid     REFERENCES companies(id),
  resource_id  int      REFERENCES resources(id),
  action_id    smallint REFERENCES actions(id),
  effect       text NOT NULL CHECK (effect IN ('allow','deny')),
  reason       text NOT NULL,
  expires_at   timestamptz,
  granted_by   uuid REFERENCES users(id),
  granted_at   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id, company_id, resource_id, action_id)
);

-- +goose Down
DROP TABLE user_permission_overrides;
DROP TABLE role_assignments;
DROP TABLE role_permissions;
DROP TABLE roles;
DROP VIEW company_enabled_modules;
DROP VIEW business_type_enabled_modules;
DROP TABLE company_modules;
DROP TABLE business_type_modules;
DROP TABLE business_sub_category_modules;
DROP TABLE business_category_modules;
DROP TABLE resource_actions;
DROP TABLE actions;
DROP TABLE resources;
DROP TABLE modules;
