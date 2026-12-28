# Common ERP · Master Dashboard, Business Operations and client UAT

| Field | Entry |
|---|---|
| Assignment | Master Dashboard and Business Operations as separate pages and menus. Party Masters, remaining masters, Reports → E-Documents. |
| Branch | Pushed as `cursor-common-master-ops-uat-9bfb` from main after #129. The remote branch `cursor` blocks the `cursor/` prefix. |
| Previous pushed SHA | `1a0e3cd006d28d71e4d8f4d5a1367d9fda4baa08` |
| CI on that SHA | Frontend lint failed on an unescaped apostrophe in the company dashboard. Backend `TestRepositoryBoundaries` failed because `app/c/[companyId]/operations` had no owning module. Frontend tests did not run on that SHA. |
| This checkpoint | Keeps villages, panchayats, towns and post offices that share an official name when the source codes differ, stores a numeric police confidence, lists coordinate post offices with parent and PIN, and documents the server import when the browser times out. |
| Current developer | Cursor |
| Records and rights | Routes, party records, links and permissions unchanged. Group masters stay independent of company, branch and financial year. |
| Petroleum | Not included. |
| F56 after #124 and #129 | Register on main is still dated to `63d7e87`. #124 merged those draft-evidence fixes. This batch does not re-close F56. Remaining real blockers: T03 live scope flags stay off; T12 staging drill; T14 staging, mailbox and devices; T24 owner A39 crosswalk; T56 MASTER-07 Keep. |
| Real geography ZIP | `SPJ-GEOGRAPHY-INDIA-2026.zip` SHA-256 `347247e58c80493326c693e64bfecd2f57198b49850baf049d039062e2701074` is not on this machine. Preview, apply and repeat apply of that file were not run. Synthetic identity tests and a server CLI preview, apply and repeat apply ran on an isolated database. |
