# F20 · Responsibility matrix (owner gate 2)

Status: approved by Rajan at owner gate 2 on 2026-12-17 16:56Z ("Approve", developer chat), with the four recommendations below. It follows Rajan's owner policy of 2026-12-17 16:15Z ([B04_OWNER_POLICY.md](B04_OWNER_POLICY.md), F20 points 1 to 13) and the F18 glossary. It is one reusable template: it creates no department, menu page, module, business type or permission, and makes no approval workflow compulsory. It names roles, never people; actual appointments are made later by each company inside its own scope. Enforcement belongs to B05 (F24).

Executable model: `backend/internal/f20matrix` with `matrix_test.go` (synthetic people P1 to P16, companies ALP1 and BET1, branch DLT1).

## Duties and their default permissions

| Duty | Default permissions | Never by default |
|---|---|---|
| Department Head | View (oversight of the team) | approve, view sensitive |
| Business Owner | View, Approve (policy and limits for the area) | entry |
| Data Steward | View, Create, Edit, Delete or Deactivate (definitions of the area) | approve transactions |
| Maker (entry operator) | View, Create, Edit, Print | verify or approve |
| Checker (verifier) | View, Verify | approve |
| Approver | View, Approve, Cancel or Reverse | create own entries for approval in sensitive work |
| Reviewer or Auditor | View, Print, Export | create, edit, approve |

View sensitive (salary, purchase cost, margins, bank balances, payments, confidential data) is in no template: it is always a separate, explicit permission. Every permission still needs a valid scope (G1): the duty says what, the grant's company and branch say where.

## The matrix (twelve areas)

| Area | Business owner | Approver | Data steward | Sensitive work: maker and approver must differ | Routine work | Broad access that needs individual approval | Evidence (guide) |
|---|---|---|---|---|---|---|---|
| Group administration | Group head of administration | Group business owner | Group administration | privilege escalation, retiring a shared definition | single level | any group-wide approve, export or deactivate | no implied operational access across companies |
| Company and branch administration | Company administrator | Company business owner | Company administration | head office designation, branch closure | single level | all branches of a company | same address never syncs another company's edits |
| HR and payroll | HR head | Company HR approver | HR | salary change, payroll approval | single level | view sensitive (salary) | HR assignment does not show pay by default |
| Master data stewardship | Group data steward | Group business owner | Group data steward | critical master change, duplicate merge | single level | group-wide deactivate | local users use approved masters without global edit |
| Sales and customer service | Sales head | Branch or company sales approver | Sales | none by default; a company may add discounts over its limit | single level | export of all customers | branch, own-record and supervisor views stay distinct |
| Procurement | Procurement head | Company purchase approver | Procurement | purchase cost change, supplier bank details | single level | view sensitive (purchase cost) | supplier access gives no payment right |
| Inventory and stores | Stores head | Branch or company stores approver | Stores | stock write-off, cost visibility | single level | view sensitive (cost), other sites | store staff get no cost view or other sites by a label |
| Production and operations | Operations head | Site approver | Operations | none by default | single level | configuration across companies | company enablement and operator rights checked apart |
| Counter and field teams | Branch head | Branch approver | Branch | none by default | single level | more than one working branch | shared device sign-out clears the last user |
| Finance and treasury | Finance head | Company finance approver; group for common accounts (G6b) | Finance | payment, bank account change, journal reversal | multi-level above the company's amount limit | view sensitive (bank balances), any cross-company right | a shared account gives no automatic right; no cross-company rights |
| Compliance, reporting and audit | Audit head | none (review only) | Compliance | not applicable: no entry | not applicable | group-wide export | report access gives no edit or unlimited export |
| IT, identity and recovery | IT head | Group IT approver, independent of the requester | IT | role change, emergency access, restore | single level | every privileged action, time-bounded | privileged actions attributable, reviewed, time-bounded |

Approval authority is configurable by company, branch, business type, transaction type, amount and risk. Routine work stays single level; a company turns on multi-level approval only where it chooses. Company common and branch bank accounts, common expense allocation and G6a and G6b stay as decided.

## Rules the model checks

1. **No self-approval of sensitive work.** A person who is maker and approver in overlapping scopes of a sensitive area is reported; their own entries go to another approver. Small organisations may combine duties; the separation is kept only where work is sensitive.
2. **Escalation.** The approver path for sensitive work is branch, then company, then group central review, never the maker. When nobody independent is left, it is reported for escalation.
3. **Delegation.** A substitute holds one duty for a scope and dates. It never gives more than the delegator holds (another company, another duty or later dates are reported and have no effect), starts and expires by itself, ends at once when revoked, and ends when the delegator or substitute leaves.
4. **Exit and transfer.** From the date, every open holding of the person goes to an access review; ended holdings stay as history. The person and their delegates approve nothing after the date.
5. **Central review.** Consolidated reporting gives View, Print and Export only. A reviewer holding with entry or approval rights is reported.
6. **Broad access.** Group-wide approve, export or deactivate, and any View sensitive, are reported for individual approval and periodic review.
7. **Restricted by default.** A duty without a scope gives nothing; a department or designation gives nothing (F18).

## Record kept for each team (template from the guide)

Owner role, responsible department, company placement, allowed branches, business context, designation, resource, allowed actions, grant source, effective dates, reviewer, disallowed combinations, evidence and revocation procedure. The template is shared; appointments and entitlements stay scoped to each company.

## Gap with today's permission actions (for B05)

Today's actions are VIEW, READ, CREATE, EDIT, DELETE, DOWNLOAD, PRINT, APPROVE and IMPORT. The policy also names Verify, Cancel or Reverse, Export (today partly DOWNLOAD) and View sensitive. Adding and enforcing them is B05 work; nothing changes in B04.

## Recommendations for the gate

1. Keep the duty templates above as the default for every company; a company may only narrow them.
2. Treat the sensitive lists above as the minimum; a company may add, never remove.
3. Default delegation limit of 30 days, renewable by the business owner.
4. Run the access review on every exit and transfer, and a periodic review of broad access every quarter.

## Owner gate 2

Approved. Rajan confirmed this matrix and the four recommendations on 2026-12-17 16:56Z ("Approve", developer chat). The confirmation is recorded in the B04 handoff.
