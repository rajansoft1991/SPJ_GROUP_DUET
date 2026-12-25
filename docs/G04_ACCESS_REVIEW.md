# Group 04 · Access, session and organisation controls

Review only. The earlier code read was on main `20e7faafa35d9c5c7198d0f63e4061a7f825512f`. Current main `d90b096cd6a618b9bd9cd28fad1dc67111f6a28c` was read separately and was not merged into this branch. No grant, default, MFA setting or session limit was changed. No live environment value was read. F28 HTTPS staging stays pending. The R21-C matrix is in `docs/G04_R21C_EVIDENCE.md`.

## 04.1 Scope defaults

Code defaults, from `backend/internal/config/config.go`:

- `ACCESS_SCOPE` defaults to off unless the value is `enforce`.
- `OPERATIONAL_SCOPE` defaults to off unless the value is `enforce`.
- `MFA_FOR_ADMINS` defaults to on unless the value is `false`.

These are code defaults. The values actually set on a running server were not inspected.

`docs/F24_ACCESS_ENFORCEMENT.md` already records the four settings of the two scope flags. With `ACCESS_SCOPE` off, a type, sub-category or category grant still opens the whole company. With it on, that grant alone opens nothing. `OPERATIONAL_SCOPE` off does not limit entry by branch mapping. On, an unmapped operating branch refuses the mapped documents. This review does not flip either flag.

Migration-impact checklist before any owner-controlled switch:

1. List existing category, sub-category and type grants. Under enforce they stop opening a company.
2. List operating branches with no business-type mapping. Under operational enforce they take no mapped entry.
3. Check own-only grants, narrowed type grants, admin-only offices and approval limits on synthetic data in all four modes.
4. Keep production configuration explicit. Do not change defaults for existing users from this review.
5. F22 dry run and owner approval stay the gate. Nothing here converts old grants.

## 04.2 Transfers and cost

On main `d90b096`, `GET` transfer options still returns source branches the caller may create or edit, and `toBranches` as every active branch of the company (`backend/internal/inventory/docviews.go`). The later change in that file parses list dates and the branch filter. It does not hide a destination. Receiving still requires create or approve at the destination (`canReceive` in `backend/internal/inventory/docs.go`). No receive call was made in this review.

Item screens hide purchase price and stock value unless the caller has the cost right (`seesCost` in `backend/internal/inventory`). BOM list and detail on main `d90b096` still return each item's `rate`, the company average cost or purchase price (`backend/internal/manufacturing/boms.go`). Production orders still return `materialCost` and `totalCost` (`backend/internal/manufacturing/orders.go`). A draft `0.00` does not show whether a completed cost is hidden. No code was changed. A later correction needs its own approval.

## 04.3 Runtime grants and row policies

Company transactions switch to `erp_app`. Migration `00042` revokes update, delete and truncate on `audit_log` from that role. Migration `00048` makes the audit log append-only and records security incidents. Company tables use `company_isolation`. Group units use `group_isolation` on `units_of_measure` (migration `00039`). That is not a full group-versus-company policy survey.

`auth/service.go` `Profile` returns the stored `default_company_id`. It does not grant access and it does not choose the landing page. `frontend/src/lib/session.tsx` `homeFor` checks a required password change, then required MFA setup, then a safe `next` path, then the last eligible company in this browser, then the stored default if that company is eligible, then a sole company, otherwise the company picker. Actual access is the server grant check.

PR #47 is a documentation plan. It names a later F47 check of location row-level security. That check was not built on the main this review read. G7-01 later added `00076` and `TestF47CompanyLocations`. This review does not change #47.

Schema observations stay separate from application disclosures. The BOM rate above is an application response. No runtime grant was added or removed.

## 04.4 Sign-in controls

Five failed passwords lock the account for 15 minutes (`backend/internal/auth/service.go`). Session cookies are HttpOnly and SameSite. The browser calls `/api/v1` on the same origin. The frontend sends `X-Frame-Options: DENY`. Idle timeout defaults to 15 minutes and cannot be set above 15 minutes. Absolute session life is capped at 8 hours in the refresh query.

Existing MFA and limits stay. Production HTTPS behaviour is F28 and was not verified here. No policy change is proposed as applied.

## 04.5 Unsaved work and audit volume

Forms register unsaved work. Closing or reloading the tab warns. Changing company or an unstable working context asks first (`frontend/src/lib/unsaved.ts`). When refresh fails, the client assigns `/login` and drops in-memory form state (`frontend/src/lib/api.ts`). That path does not keep the unsaved draft, and it does not extend the idle or absolute lifetime. A later change to preserve a draft needs approval, and must not store private drafts insecurely.

The owner decision keeps mandatory audit history for at least 8 years (`docs/B05_OWNER_DECISIONS.md`). The application cannot update or delete audit rows. No archive or retention job was found that drops those rows. Audit read volume and archive design stay open. Mandatory records were not dropped.

## Not done

No default was flipped. No grant was changed. No external security test was run. Product screens stay on hold.
