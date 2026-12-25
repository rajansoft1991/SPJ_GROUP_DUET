# F47 · G7 company-owned locations

Main already holds G7-01 as migration `00071_g7_locations.sql`. This branch keeps that conversion and adds WA-07 location row-level security in `00076_location_rls.sql`.

## What changes

- Each location row belongs to at most one company (`locations.company_id`).
- A location used by one company keeps its id and gains that company.
- A location shared by several companies is split: each company gets a new row with today's code, name and address. The old row stays, marked `retired_at`, as history.
- A location with no branch stays unassigned for an administrator.
- Branch ids do not change. Documents, stock, numbering, grants and audit stay on those ids.
- Codes are unique per company. Closed codes stay reserved. Two companies may use the same code.
- Editing, closing or remapping one company's location does not change another company's.
- Drift, a deleted location still in use, and a cross-group branch are converted or left as they are and listed in `g7_review`.

## WA-07 · Location row-level security

Before G7, `locations` had no RLS. Isolation was the group boundary in the application. Migration `00035` granting `erp_app` without a policy did not by itself prove a leak.

After `00076`, `locations` has `FORCE ROW LEVEL SECURITY` and policy `company_isolation` for role `erp_app`:

- A company-owned row is visible only when `app.company_ids` contains that company.
- An unassigned or retired row is visible only when `app.company_ids` contains a company of that group.
- Missing scope shows no rows.
- Application checks stay.
- A branch cannot point at a retired location or at another company's location.

## Reversal

`00076` Down drops the policy and turns row-level security off. `00071` Down restores the shared model only while no split copy has been edited and no moved branch has been moved again. After an independent edit, reverse from a backup taken before the upgrade.

## Proof

`TestF47CompanyLocations` on a disposable database: upgrade from schema 67, independent edit and close, clone restore and second upgrade, restricted-role reads and writes, missing scope, pooled reuse, second group. `TestG7UpgradeSplitsSharedLocations` and `TestG7Rehearsal` stay the G7-01 proofs.
