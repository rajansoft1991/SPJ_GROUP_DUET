# B04 owner policy decisions for F18 and F20

Recorded from Rajan's message in the developer chat on 2026-12-17 16:15Z ("SPJ_GROUP_DUET — B04 F18 & F20 · Owner's Business Decisions and Design Instructions"). These are owner policy decisions that shape the F18 glossary and diagram and the F20 matrix. They do not replace the two owner gates: the completed F18 design and F20 matrix are still presented to Rajan for confirmation, without asking again what these decisions already answer. The six-level organisation stays as it is.

## F18 — Department and Designation

1. Department and Designation are reusable group-level universal masters, independent of Company, Branch, Business Type and Financial Year.
2. Their definitions stay separate from their operational assignments.
3. An employee may have one primary department per employment; more additional departments; more authorised company and branch assignments; assignment-specific designations and responsibilities; effective start and end dates; complete transfer and assignment history.
4. Central and decentralised management are both supported: group-level central teams, company-specific, branch-specific and business-specific teams, and shared service teams across authorised companies.
5. Head Office stays optional. Admin Only, Business Operations and combined Admin + Business Operations configurations are supported, subject to approved business mappings.
6. Department, Designation, Reporting Manager, Employee, Login Account, Security Role and Permission stay separate concepts.
7. Primary reporting managers and optional functional reporting managers; circular reporting is prevented.
8. A department or designation assignment never grants software access or financial authority by itself.
9. History is kept through transfers, promotions, department changes and resignations.
10. Department never becomes a seventh organisation level.

## F20 — Responsibility and approval matrix

1. One reusable matrix covering all twelve responsibility areas of the Foundation Guide.
2. Responsibilities where they apply: Department Head, Business Owner, Data Steward, Entry Operator / Maker, Checker / Verifier, Approver, Reviewer / Auditor.
3. Configurable approval authority by company, branch, business type, transaction type, amount and risk.
4. Single-level and multi-level approvals: routine work stays simple, sensitive work gets independent approval.
5. No self-approval for sensitive transactions, financial payments, critical master changes and privilege escalation.
6. Temporary delegation with defined scope, start and expiry dates, automatic expiry, revocation, complete audit history, and no authority beyond the delegator's permitted scope.
7. An employee's transfer or exit triggers an access review: invalid assignments are revoked and unauthorised access ends, with historical accountability kept.
8. Separate permissions for View, Create, Edit, Delete or Deactivate, Verify, Approve, Cancel or Reverse, Print, Export, and View sensitive financial information.
9. Salary, purchase cost, profit margins, bank balances, payments and confidential information need explicit permission.
10. Central management may get authorised consolidated reporting without entry, modification or approval rights.
11. Small organisations may have one person in several responsibilities, with mandatory segregation of duties kept for sensitive activities.
12. Company Common and Branch-specific bank accounts, common expense allocation and the G6a/G6b decisions are kept.
13. Access is restricted by default: explicit permission and a valid operational scope must both be met.

## Implementation instructions

Keep it simple, scalable and configurable; no hardcoded departments; no twelve compulsory departments; no compulsory approval workflows everywhere; no invented employee names or appointments; keep every existing organisation and business decision; follow the B04 scope and order; no B05 enforcement now; synthetic examples with executable evidence. Continue B04 in the same PR; do not merge or start B05.
