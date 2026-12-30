# Common ERP · Master Dashboard, Business Operations and client UAT

| Field | Entry |
|---|---|
| Assignment | Three dashboards: Master Dashboard, Business Operations and Admin Dashboard, each with its own page and menu. |
| Branch | Pushed as `cursor-common-master-ops-uat-9bfb` from main after #129. The remote branch `cursor` blocks the `cursor/` prefix. |
| Previous pushed SHA | `1a0e3cd006d28d71e4d8f4d5a1367d9fda4baa08` |
| CI on that SHA | Frontend lint failed on an unescaped apostrophe in the company dashboard. Backend `TestRepositoryBoundaries` failed because `app/c/[companyId]/operations` had no owning module. Frontend tests did not run on that SHA. |
| This checkpoint | ERP home opens Master Dashboard, Business Operations and Admin Dashboard. Masters stay on Master Dashboard. Vouchers and reports stay on Business Operations, grouped by module, with reporting registers and E-Documents under Reports. Administration and the existing company module switches stay on Admin Dashboard. |
| Business Modules not yet in Common | Specific Business install and remove are not built. Branch-wise module ON/OFF is not built. The company module switch already on Company settings is reused on Admin → Business Modules. No dummy buttons. Petroleum stays on the Duet demo. |
| Current developer | Cursor |
| Records and rights | Routes, party records, links and permissions unchanged. Group masters stay independent of company, branch and financial year. |
| Petroleum | Not included. |
| F56 after #124 and #129 | Register on main is still dated to `63d7e87`. #124 merged those draft-evidence fixes. This batch does not re-close F56. Remaining real blockers: T03 live scope flags stay off; T12 staging drill; T14 staging, mailbox and devices; T24 owner A39 crosswalk; T56 MASTER-07 Keep. |
| Real geography ZIP | Pending. `SPJ-GEOGRAPHY-INDIA-2026.zip` SHA-256 `347247e58c80493326c693e64bfecd2f57198b49850baf049d039062e2701074`, 1,114,600 data rows, is not on this machine. Preview, apply and repeat apply of that file were not run. Synthetic tests are not that proof. Isolated commands and the sample output shape are in `docs/GEO_01.md`. |
| Geography correction | `district_match` `STATE_AND_COORDINATES` stores link basis `COORDINATE` and keeps the raw basis. Same official names stay only for verified source rows with distinct stable source ids. A real post office with no `source_id` uses its established `PO-` plus 24 hex code. Manual create, edit and restore still refuse a duplicate name. The real ZIP rerun stays with the isolated check of the resulting commit. |
