# F47 · G7 company-owned locations

Migration `00068_g7_company_locations.sql` promotes the F15 rehearsal (docs/G7_REHEARSAL.md) into the live schema. Main already holds `00064` to `00067` for product units, codes, attributes and approval.

## What changes

- Each location row belongs to at most one company (`locations.company_id`).
- A location used by one company keeps its id and gains that company.
- A location shared by several companies is split: each company gets a new row with today's code, name and address. The old row stays, marked `retired_at`, as history.
- A location with no branch stays unassigned for an administrator.
- Branch ids do not change. Documents, stock, numbering, grants and audit stay on those ids.
- Codes are unique per company. Closed codes stay reserved. Two companies may use the same code.
- Editing, closing or remapping one company's location does not change another company's.
- Ambiguous records (drift, deleted location still in use, cross-group branch) stop the migration.

## WA-07 · Location row-level security

Before G7, `locations` had no RLS. Isolation was the group boundary in the application. Migration `00035` granting `erp_app` without a policy did not by itself prove a leak.

After G7, `locations` has `FORCE ROW LEVEL SECURITY` and policy `company_isolation` for role `erp_app`:

- A company-owned row is visible only when `app.company_ids` contains that company.
- An unassigned or retired row is visible only when `app.company_ids` contains a company of that group.
- Missing scope shows no rows.
- Application checks stay.

## Reversal

`00068` Down restores the shared model only while no split copy has been edited and no moved branch has been moved again. After an independent edit, reverse from a backup taken before the upgrade.

## Proof

`TestF47CompanyLocations` on a disposable database: upgrade from schema 63, independent edit and close, clone restore and second upgrade, restricted-role reads and writes, missing scope, pooled reuse, second group.
