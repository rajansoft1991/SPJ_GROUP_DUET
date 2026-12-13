-- +goose Up
-- Field-level right: purchase prices, cost rates and stock values on the inventory screens and
-- reports become a resource of their own, "Cost prices and stock values", with View only. Without
-- it a user sees quantities but no costs. Every role that can see items today gets it, so nothing
-- changes until an administrator takes it away from a role.

INSERT INTO resources (module_id, code, name, sort_order)
SELECT m.id, 'inventory.cost', 'Cost prices and stock values', 5 FROM modules m WHERE m.code = 'inventory';

INSERT INTO resource_actions (resource_id, action_id)
SELECT r.id, a.id FROM resources r CROSS JOIN actions a WHERE r.code = 'inventory.cost' AND a.code = 'VIEW';

INSERT INTO role_permissions (role_id, resource_id, action_id, scope)
SELECT rp.role_id, nr.id, rp.action_id, rp.scope
  FROM role_permissions rp
  JOIN resources src ON src.id = rp.resource_id AND src.code = 'inventory.item'
  JOIN actions a     ON a.id = rp.action_id AND a.code = 'VIEW'
  JOIN resources nr  ON nr.code = 'inventory.cost'
ON CONFLICT DO NOTHING;

-- Exceptions that allowed or denied seeing items carry over the same way.
INSERT INTO user_permission_overrides (user_id, company_id, resource_id, action_id, effect, reason, expires_at, granted_by, granted_at)
SELECT o.user_id, o.company_id, nr.id, o.action_id, o.effect, o.reason, o.expires_at, o.granted_by, o.granted_at
  FROM user_permission_overrides o
  JOIN resources src ON src.id = o.resource_id AND src.code = 'inventory.item'
  JOIN actions a     ON a.id = o.action_id AND a.code = 'VIEW'
  JOIN resources nr  ON nr.code = 'inventory.cost'
ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM resources WHERE code = 'inventory.cost';
