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
| Group administration | Group head of administration | Group business owner | Group administration | privilege escalation (`privilege-escalation`), retiring a shared definition (`shared-definition-retirement`) | single level | any group-wide approve, export or deactivate | no implied operational access across companies |
| Company and branch administration | Company administrator | Company business owner | Company administration | head office designation (`head-office-designation`), branch closure (`branch-closure`) | single level | all branches of a company | same address never syncs another company's edits |
| HR and payroll | HR head | Company HR approver | HR | salary change (`salary-change`), payroll approval (`payroll-approval`) | single level | view sensitive (salary) | HR assignment does not show pay by default |
| Master data stewardship | Group data steward | Group business owner | Group data steward | critical master change (`critical-master-change`), duplicate merge (`duplicate-merge`) | single level | group-wide deactivate | local users use approved masters without global edit |
| Sales and customer service | Sales head | Branch or company sales approver | Sales | none by default; a company may add discounts over its limit | single level | export of all customers | branch, own-record and supervisor views stay distinct |
| Procurement | Procurement head | Company purchase approver | Procurement | purchase cost change (`purchase-cost-change`), supplier bank details (`supplier-bank-details`) | single level | view sensitive (purchase cost) | supplier access gives no payment right |
| Inventory and stores | Stores head | Branch or company stores approver | Stores | stock write-off (`stock-write-off`), cost visibility (`cost-visibility`) | single level | view sensitive (cost), other sites | store staff get no cost view or other sites by a label |
| Production and operations | Operations head | Site approver | Operations | none by default | single level | configuration across companies | company enablement and operator rights checked apart |
| Counter and field teams | Branch head | Branch approver | Branch | none by default | single level | more than one working branch | shared device sign-out clears the last user |
| Finance and treasury | Finance head | Company finance approver; group for common accounts (G6b) | Finance | payment (`payment`), bank account change (`bank-account-change`), journal reversal (`journal-reversal`) | multi-level above the company's amount limit | view sensitive (bank balances), any cross-company right | a shared account gives no automatic right; no cross-company rights |
| Compliance, reporting and audit | Audit head | none (review only) | Compliance | not applicable: no entry | not applicable | group-wide export | report access gives no edit or unlimited export |
| IT, identity and recovery | IT head | Group IT approver, independent of the requester | IT | role change (`role-change`), emergency access (`emergency-access`), restore (`restore`) | single level | every privileged action, time-bounded | privileged actions attributable, reviewed, time-bounded |

Each sensitive kind is shown with its identifier in the model (CR2); the identifier, matched exactly, is the only form the model accepts. Known routine kinds in the model are `petty-expense` (Finance) and `quotation` (Sales); a company registers any other routine kind before it can be decided. Approval authority is configurable by company, branch, business type, transaction type, amount and risk. Routine work stays single level; a company turns on multi-level approval only where it chooses. Company common and branch bank accounts, common expense allocation and G6a and G6b stay as decided.

## Rules the model checks

1. **No self-approval of sensitive work.** A person who can make (create or edit) and approve in overlapping scopes of a sensitive area, from any holdings and whichever duty or extra permission gives the rights (CR1b), is reported; their own entries go to another approver. Small organisations may combine duties; the separation is kept only where work is sensitive.
1a. **Conflicting rights (CR1, CR1b).** In a sensitive area the model also reports a person who can review and approve, check and approve, make and check, or make and review in overlapping scopes. The functions come from effective rights, not duty names: Approve from an Approver, a Business Owner or an extra permission; Verify gives check; Create or Edit gives make; the Reviewer duty gives review. Every holding in force counts, delegated ones included (the finding names the delegation). Holdings in separate scopes (another company or branch) do not conflict.
2. **Escalation.** The approver path for sensitive work is branch, then company, then group central review, never the maker. When nobody independent is left, it is reported for escalation. A synthetic decision (`Decide`) takes the kind of work (CR1b): the kind sets the risk. One stable identity decides both risk and policy (CR2): the kind must be exactly one of the area's identifiers (lower case words joined by hyphens), sensitive or known routine. A missing kind, a variant such as `Payment`, `PAYMENT` or `payment ` with a space, the matrix wording instead of the identifier, an unknown kind or another area's kind is refused: no approver, escalated, with the reason. A policy whose keys are not exactly known identifiers (for example `payment` and `Payment` together) or whose level is below one is refused the same way, so a variant can never lower the levels the real kind needs. Sensitive work is never approved by its maker; routine work may be, since one person may make and approve routine work. A synthetic company policy sets how many approvals a kind needs (one by default), each from a different person on the path. The decision shows the area, kind, scope, amount, risk, the approver chosen, the level and that approver's amount limit, and who was passed over because their limit is below the amount; with nobody within limit it escalates.
3. **Delegation.** A substitute holds one duty for a scope and dates. It never gives more than the delegator holds (another company, another duty or later dates are reported and have no effect; its amount limit is at most the delegator's), starts and expires by itself, ends at once when revoked, and ends when the delegator's holding or the substitute's employment ends. The owner-approved default (recommendation 3) is applied (CR1): a delegation is in force at most 30 days, day 1 to day 30, gone on day 31; a longer request is reported as over the limit. Only the business owner of the area, whose holding covers the delegation's scope, can renew it, while it is still in force, by at most another 30 days each time; a renewal by anyone else has no effect and is reported. These boundaries are the same as in the F22 model. A delegation is bound to the one holding it was made from (CR1b): it is in force only while that holding is; when the delegator's placement ends, a later holding with the same duty and scope never brings it back or changes its amount ceiling, and the substitute needs a new delegation from the new holding. A delegation bound to no holding, or to someone else's, gives nothing and is reported. Its source is resolved only when exactly one holding has the named ID (CR2): when two or more share it, the result would depend on their order, so the delegation gives nothing on any day and is reported as an ambiguous source; the holdings and the delegation stay as records, and the substitute's own direct rights are unaffected.
4. **Exit and transfer.** An exit or transfer ends one employment or placement (CR1): from the date its open holdings go to an access review and the person and their delegates in that employment approve nothing there; ended holdings stay as history. A holding of the new employment that starts the next day is in force and is not reviewed.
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
