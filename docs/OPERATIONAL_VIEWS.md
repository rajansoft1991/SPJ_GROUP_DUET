# SPJ_GROUP_DUET: Operational views

**Status:** Step 00-B, correction round 1. Three views are built (04, 05, 07). Seven are future views, each needing
separate owner approval before any work starts. This file is the single place that lists all ten.

Read together with [ARCHITECTURE.md](ARCHITECTURE.md) (sections B, C6, E, F and G). The six locked
levels, the many-to-many Company and Type of Business link, and "exactly one Primary Type per
Company" are unchanged. No level was added, removed, merged, renamed or reordered.

## 1. What an operational view is

An operational view is **a way of choosing** the working context. It is not a new level and not a
new kind of record. Every view ends in the same **operational context**:

| Part | Meaning |
|---|---|
| Company | Level 5. Always set. |
| Branch | Level 6. Set for business-specific work; empty means company level (administration, reports, head office common work). Empty is **not** "all branches" for entries: a user limited to some Branches must choose one before making an entry. |
| Type of Business | Level 4. Set when the Branch has it mapped; empty at company level or when the Branch is not ready. Empty is **not** "all business types". |

**All Branches and All Business Types are two different things.** "Company level · all branches"
in the selector means the work is not tied to one Branch (administration, reports, head office
common work); it does not choose every line of business. No stored "All Types" choice exists (G3).

The same Company, Branch and Type chosen through any built view give **exactly the same context**
(same ids), so documents carry the same branch, type and author whichever view was used.

## 2. The ten views

| No. | View | Path | Status | Needs |
|---|---|---|---|---|
| 01 | Group Wise | Group › Category › Sub-Category › Type › Company › Branch | **Built** (Duet D2) | |
| 02 | Business Category Wise | Category › Sub-Category › Type › Company › Branch | **Built** (Duet D2) | |
| 03 | Business Sub-Category Wise | Sub-Category › Type › Company › Branch | **Built** (Duet D2) | |
| 04 | Business Type Wise | Type › authorised Company › eligible Branch | **Built** | |
| 05 | Company Wise (**default**) | Company › authorised Branch › applicable Type | **Built** | |
| 06 | Company Business Wise | Company › Type › Branch | **Built** (Duet D2) | |
| 07 | Branch Wise | authorised Company Branch › applicable Type | **Built** | |
| 08 | Location Wise | Company-owned Location › that Company's Branch › Type (each Location belongs to one Company, G7) | **Built** (Duet D2) | |
| 09 | Module Wise | Module › Company › Branch › Type | **Built** (Duet D2) | |
| 10 | Consolidated View | several Companies, Branches or lines of business at once (multi-business reporting), reporting only | **Built** (Duet D2), reports only | |

All ten views are built (Duet D2, UAT assignment of 26 December 2026, on Rajan's instruction that
the defaults in that assignment are the design decisions). Views 01, 02, 03, 06, 08 and 09 reuse
section 4 and 5 unchanged: group, category, sub-category, location and module steps only narrow
the companies, branches and types `/me` already returned, and every view ends in the same Company,
Branch and Type ids as 05 ([context-steps.ts](../frontend/src/lib/context-steps.ts),
[context-views.test.ts](../frontend/src/lib/context-views.test.ts)). Views 08 and 09 read each
company's enabled modules and each visible branch's company-owned location from `GET
/me/navigation` ([navigation.go](../backend/internal/navigation/navigation.go),
[navigation_db_test.go](../backend/cmd/api/navigation_db_test.go)), which returns only the companies
and branches `/me` returns. View 08 has no company-level row and names each location's own company.
View 10 Consolidated opens the [consolidated report](../frontend/src/components/reports/consolidated.tsx):
it reads each chosen company through that company's own report API with the user's rights there,
shows a refusal as not included, and never sets an entry context. The Business / Modules menu
switch (MASTER-01) is still not a view.

## 3. The built views

One selector in the top bar (and in the mobile menu) has three tabs: **Company wise** (05, the
default), **Business type wise** (04) and **Branch wise** (07). The pure rules are in
[context-steps.ts](../frontend/src/lib/context-steps.ts); the selector keeps one resolved draft:

- a step is skipped only when it has exactly one enabled choice and that choice is eligible;
- opening the selector, switching tabs or going back never changes the working context;
- when every step is decided the selector shows the result (Company, Branch, line of business)
  with **Use this context**; a click on the last row applies it at once;
- when a step has no usable choice the selector says why (access review, not set up, no Branch, no
  line of business) and offers company level, reports only, choosing by company, or the Group
  Business setup link for administrators. It never shows an empty list.

The selector stays available when a user has one Company with several Branches or Types.

### 05 Company Wise (default)

1. Company (skipped when there is one).
2. Branch: "Company level · all branches" when the user's grant covers the whole Company, then each
   Branch. A Branch the user may see only through a category, sub-category or type grant is shown
   disabled with "Access review needed" (see 6). A Company with no Branch shows a setup message and
   stays usable at company level.
3. Type: derived when the Branch has exactly one mapped Type; a choice when it has several (never
   the first or the Primary as a silent fallback); a setup message when it has none ("work at this
   branch without a line of business" keeps company functions open).

### 04 Business Type Wise

1. Type: every Type of the user's Companies, once per id, labelled with its Sub-Category and
   Category so equal names stay apart.
2. Company: the Companies that have that Type. A Company where no Branch of the user carries the
   Type is shown disabled.
3. Branch: only Branches where the Type is mapped and the user's grant states the place. **The Type
   chosen first is kept.**

### 07 Branch Wise

1. Branch: every Branch the user can see, labelled with its Company, so two Companies' "Palamu"
   stay apart.
2. Type: as step 3 of view 05.

## 4. Context resolution (shared by all views)

Rules live in [operational-context.ts](../frontend/src/lib/operational-context.ts) and are used by
the selector, the app shell and the entry forms:

| Situation | Result |
|---|---|
| No Branch chosen | company level |
| Company has no Branch | no-branch message; nothing is invented |
| Branch needs access review | review message, no business entries |
| Branch has no mapped Type | not-ready message (G2, G3) |
| Chosen Type mapped at the Branch | that Type |
| One mapped Type | that Type, derived |
| Several mapped Types, none valid chosen | the user chooses |

**Kept across refresh, per tab and per user.** The context is saved under the signed-in user and
the Company (`spj-opctx:<user>:<company>`): sessionStorage keeps each tab independent, localStorage
only seeds a new tab. Every saved value is checked again against what the server reports now
(`revalidate`); a Branch or Type that is no longer allowed or mapped is cleared and a one-line
notice says so. A different user signing in on the same browser drops every cached query except
the session, and never reuses the previous user's context.

**Never a silent switch.** A stored Branch that is no longer allowed is cleared, never replaced by
another Branch, not even the only one left, and this holds for a company-wide user too: after such
a clearing the Branch stays unselected ("Choose a branch") until the user picks one. Only first use
is different: a user limited to some Branches with nothing stored gets their Branch when there is
exactly one; with several they choose. A company-wide user with nothing stored starts at company
level, which stays usable for reports and admin. A stored Type no longer mapped is cleared and must
be chosen again.

**A pending choice blocks saving.** A new entry opened while the Branch (or, at a Branch with
several Types, the Type) is pending shows the choice and an instruction, and Save draft and Save
and approve are disabled, so nothing is sent until the user chooses; the instruction goes as soon
as the choice is made, and the saved ids are exactly the chosen ones. Ordinary first use is
unchanged: a single valid Branch or a single mapped Type is still taken without asking, and the API
still derives a valid omitted Type as before (section 5).

**Switching.** Changing Branch or line of business in the same Company does not remount the page:
lists follow the context through their query keys. The entry forms (invoices, bills, quotations and
orders, journals, payments, stock documents, notes and goods receipts) load their options, their
document and its source for the Company as a whole, not for the working Branch, and once a form is
open it stays open whatever the new working Branch allows. So a same-Company switch keeps the
form's own Branch, Type and every change, with a note when the working context differs. If some
other open editor would lose its work, the switch asks first and changes nothing until the user
confirms; Cancel keeps the context, the form, the stored context and the address as they were.
Changing Company leaves the page, so it asks first when any form has unsaved work, and closing the
tab warns. A different signed-in user always gets a fresh page.

**What counts as unsaved.** A form compares what it would save now with what it had when first
touched, so adding or removing a line and changes made only with pickers count, not only typing;
an untouched new form and a just-saved form do not warn.

**Rights that change while a form is open.** The form checks its own Branch against both the
user's current rights and the refreshed options list, in whichever order they change. The server
leaves out of that list any Branch where the user may neither make nor edit the entry, so a
missing row counts as lost access, never as a pass; the row is only used for the Branch's name in
the message. While the Branch is lost, the select keeps showing it, marked "not available" (it
never shows another Branch while the entry still holds this one), what was typed is kept, and
Save draft, Save and approve and a submit by Enter or by script send nothing. An unlinked draft or
new entry moves only when the user deliberately picks an allowed Branch; a document made from
another document keeps its locked Branch and says why. The same check runs in journals,
payments and stock documents. Changing only the working Branch in the top bar is not a loss of
access to the open entry's own Branch, and changes nothing in the form.

**A saved draft is changed where it is saved.** Editing an existing, unlinked draft also needs
EDIT at the Branch where it is saved, whatever new Branch is chosen (the server's source check:
the ordinary right, and while the rule is on only a grant whose place is stated). The form tracks
that right on its own, from the user's live rights at the saved Branch and the document's own edit
flag as last fetched; a known denial from either disables both saves and any submit, with the
reason that choosing another Branch cannot restore it, and what was typed is kept. Saving comes
back when access there is restored. The options list is not used for this: a saved Branch that is
closed or no longer mapped may be missing from it while the user may still correct the draft. New
entries have no saved Branch and still move only on a deliberate allowed choice.

**Line of business checked at every save.** For invoices, bills, quotations and orders the Type
is checked against the current options, not only the state when the form opened. With the rule
on, a Type that is missing, or no longer mapped at the Branch, disables both save actions with
the reason until a valid Type is chosen; the select shows the Type that would be sent, marked
"not available here" when it is no longer valid, and a Type chosen here stays visible. A linked
document's Type is never changed for the user: it shows why it cannot be saved. With the rule
off, the documented compatibility stays: any Type of the Company is accepted, and an omitted Type
takes the primary on the server; what the select shows is always what is sent. The server checks
and its fallback for a valid omitted Type are unchanged. Deep links to a document open that document; its own Branch and Type are shown and kept,
and the server checks them again on save and approval.

**Entry forms** (sales invoice, purchase bill, quotation and orders) start from the context
([form-context.ts](../frontend/src/lib/form-context.ts)): an existing document keeps its branch and
type; a document made from another document keeps both its source's Branch and Type (the fields
are locked); a new entry takes the working Branch when the user may make it there, otherwise the
form says so and the user picks a Branch visibly. Journals, payments and stock documents follow the
same Branch rule. The Type is the working Type when valid there, otherwise the only mapped Type,
otherwise the user chooses. Type choices show their classification.

**Action buttons** follow the server: while enforced, Create, Edit, Approve and Import of the
covered documents count only scoped rights ([permissions.ts](../frontend/src/lib/permissions.ts)),
so a right that comes only from a category, sub-category or type grant shows no button there.
Detail pages take their buttons from the flags the server returns with the document, which the
server works out at the document's own Branch and Type, the same way it decides the action
(`opscope.Entry`):

| Button | While enforced | Off |
|---|---|---|
| Edit a draft not made from another document | scoped Edit where it is saved; a closed Branch or unmapped Type does not hide it, since the draft can be corrected to another Branch or Type | ordinary right |
| Edit a linked draft, a note or a goods receipt | the full rule at the saved (source) Branch and Type | ordinary right |
| Approve | the full rule at the saved Branch and Type (the amount limit is still checked on approval) | ordinary right |
| Credit/debit note, convert, receive, bill from goods receipt | the full rule for the new document at the source's Branch and Type | ordinary right |
| Delete, cancel, print, history, open source | unchanged | unchanged |

Lists offer New and Import the same way: New needs the scoped right at the working Branch (or any
Branch at company level); Import needs scoped IMPORT and scoped CREATE at one and the same Branch.

## 5. Server rule (eligibility)

[opscope.go](../backend/internal/opscope/opscope.go) holds one rule used for options, create,
draft edit, approval, CSV import and conversions. A combination is eligible when:

1. the Branch belongs to the Company and is active;
2. the Type is one of the Company's Types and not in the Recycle Bin;
3. the Type is mapped to the Branch (empty mapping = none, G2/G3);
4. the user holds the action through a grant whose place is stated: the Company, its Group, the
   Branch, or a user exception in the Company (G1). Rights that come only from a category,
   sub-category or type grant do not count (see 6).

Refusals are clear and nothing is posted: `branch_not_ready` and `type_not_at_branch` (422, the
form field is highlighted) and `access_review` (403). Approval checks the rule again, so a mapping
or grant changed after the draft was saved is caught.

**Approval limits** (when enforced) come only from grants whose place is stated
(`scopedLimitsSQL`, `opscope.CheckLimit`). A higher or unlimited approval right that comes only
from a category, sub-category or type grant does not lift a Branch's limit. Deny exceptions,
legitimate wider grants (Company or Group) and allow exceptions keep working. While off, limits are
worked out as before.

**Editing a saved draft** needs the right where it is saved (`opscope.CheckSource`, when
enforced); a right at the Branch it would move to does not stand in for it.

**Linked documents keep the source Branch and Type.** Quotation › sales order › invoice, purchase
order › bill, purchase order › goods receipt › bill and credit/debit notes copy the source
document's Branch and Type. A draft made from another document cannot change either
(`opscope.LinkedBranch` and `ResolveType`, refused in both modes); a conversion checks the rule for
the new document at the source's Branch and Type. Credit/debit notes and goods receipts check the
rule at their own create, edit and approval, at the source's Branch and Type. History is never
reclassified.

**Draft edits.** A draft saved without a Type now keeps its own Type instead of being reset to the
Primary (a fix that applies whether or not the rule is enforced).

### Enforcement switch and rollout

The rule is enforced only when the API runs with `OPERATIONAL_SCOPE=enforce`. The default is
`off`, so **no restriction is switched on against live data** by this change. The server reports
its mode in `/me/permissions` (`operationalScope`), and the screens word their warnings by it: in
compatibility mode they never claim a block that does not happen, the selector footer says
"compatibility mode", and an entry form says so where it accepts what the selector would not.

| Behaviour | `off` (compatibility, default) | `enforce` |
|---|---|---|
| No Type sent, Branch unmapped | company's Primary Type, as before (C6) | refused `branch_not_ready` |
| No Type sent, one mapped Type | Primary Type | the mapped Type |
| No Type sent, several mapped | Primary Type | refused, choose one |
| Type not mapped at the Branch | accepted | refused `type_not_at_branch` |
| Right only from a category, sub-category or type grant (ambiguous) | counts, as before | refused `access_review` |
| Approval limit | highest of all grants, as before | only grants whose place is stated |
| Editing a draft saved where the right is only ambiguous | allowed | refused `access_review` |
| CSV import row without a Type column | Primary Type | as "No Type sent" above, per row |
| CSV import rights | ordinary IMPORT and CREATE at each row's Branch | scoped IMPORT and scoped CREATE at each row's Branch; any refused row refuses the whole file, nothing is saved |
| Linked draft changes Branch or Type | refused | refused |
| Notes and goods receipts | as before | rule checked at create, edit and approval |
| Lists, reports, dashboard | unchanged | unchanged |

Before switching it on, an administrator runs the read-only review
([operational-scope-review.sql](../scripts/operational-scope-review.sql)). It has three separate
parts:

- **A. Branch setup:** active Branches with no usable Type (nothing mapped, or only Types in the
  Recycle Bin); mapping rows that point at a Type in the Recycle Bin; closed Branches.
- **B. Grant review (people):** active category, sub-category and type grants, which need an
  explicit scope. This part is about users and does not look at documents.
- **C. Document checks**, at the Branch and Type the server checks: invoices, bills, quotations and
  orders at their own; credit/debit notes at their invoice's or bill's; goods receipts at their
  purchase order's. **C1 draft blockers** lists drafts that would be refused (closed Branch, no
  usable mapping, Type in the Recycle Bin, Type not mapped at the Branch); **C2 history** counts
  issued entries in the same state, for information only.

The script runs in a read-only transaction that is rolled back, and changes nothing. Mappings are set by an administrator in Group Business; grants are
reviewed by an administrator. Nothing is auto-filled and no existing Company is modified.

## 6. Legacy grants (known limitation)

A role assignment names exactly one level (ARCHITECTURE.md E12). A category, sub-category or type
grant therefore cannot say which Company or Branch it covers, and today it opens whole Companies
(E1). This step **does not infer permission** from such grants and **does not rewrite** them:

- in the new paths (selector, form options, action buttons, the enforced rule and approval limits)
  they do not count, and the Branch is shown as "Access review needed";
- the user keeps lists and reports as before (G4: reporting is separate);
- affected users are listed by part B of the review script.

**G1 is not fully isolated.** Reports, lists and modules outside the covered documents (invoices,
bills, quotations, orders, notes, goods receipts) still follow the old grant logic. Giving those grants an explicit scope needs a schema and
permission design that is not part of Step 00-B.

## 7. Reporting boundaries

The views decide where **business entries and approvals** are made. They do not narrow reporting:
reports and lists keep their current access (G4), whether or not the Branch is mapped. A
report-only user keeps their reports and can post nothing. The working Branch filters lists as
before (company level shows all Branches the user may see). Each report says what it covers
("Covers: …; every line of business is included") and the dashboard says it is not filtered by the
working context. No consolidated or cross-Company report is added (view 10 is future).

## 8. Reusable parts and code references

| Part | Where |
|---|---|
| Selector (three views, TODO marker) | [context-selector.tsx](../frontend/src/components/shell/context-selector.tsx), steps in [context-steps.ts](../frontend/src/lib/context-steps.ts) |
| Tests | [context-selector.test.tsx](../frontend/src/components/shell/context-selector.test.tsx), [entry-context.test.tsx](../frontend/src/lib/entry-context.test.tsx), [app-shell.test.tsx](../frontend/src/components/shell/app-shell.test.tsx) (`npm test`); [rules_test.go](../backend/internal/opscope/rules_test.go), [opscope_test.go](../backend/internal/opscope/opscope_test.go) |
| Context rules, storage, revalidation | [operational-context.ts](../frontend/src/lib/operational-context.ts) |
| Shell context (company, branch, type, notice) | [app-shell.tsx](../frontend/src/components/shell/app-shell.tsx), [context.tsx](../frontend/src/components/shell/context.tsx) |
| Unsaved-changes guard | [unsaved.ts](../frontend/src/lib/unsaved.ts) |
| Entry form start rules | [form-context.ts](../frontend/src/lib/form-context.ts) |
| Branch mappings and scope in `/me` | [engine.go](../backend/internal/authz/engine.go) (`Companies`), [authz.go](../backend/internal/authz/authz.go) (`Branch.Types`, `Branch.Scoped`, `Company.ScopedAll`) |
| Scoped rights | [authz.go](../backend/internal/authz/authz.go) (`ScopedGrants`, `CanScoped`), [engine.go](../backend/internal/authz/engine.go) (`scopedGrantsCTE`) |
| Eligibility rule, scoped limits, source and linked checks | [opscope.go](../backend/internal/opscope/opscope.go) (`Check`, `CheckLimit`, `CheckSource`, `LinkedBranch`) |
| Button decisions and import rights | [opscope.go](../backend/internal/opscope/opscope.go) (`Entry`, `Eligible`, `Can`, `Offered`, `Together`, `Scoped`) |
| Entry form tests (real forms, switching, pending choices, options refreshed while open) | [entry-forms.test.tsx](../frontend/src/components/entry-forms.test.tsx); server [round2_test.go](../backend/internal/opscope/round2_test.go) |
| Applied in | sales [invoices.go](../backend/internal/sales/invoices.go), purchase [bills.go](../backend/internal/purchase/bills.go) and [views.go](../backend/internal/purchase/views.go), [orders.go](../backend/internal/orders/orders.go), [convert.go](../backend/internal/orders/convert.go), [views.go](../backend/internal/orders/views.go), goods receipt › bill and goods receipts [receipts.go](../backend/internal/receipts/receipts.go), notes [notes.go](../backend/internal/notes/notes.go), imports [sales/import.go](../backend/internal/sales/import.go), [purchase/import.go](../backend/internal/purchase/import.go) |
| Switch | `OPERATIONAL_SCOPE` in [config.go](../backend/internal/config/config.go) |
| Admin review | [operational-scope-review.sql](../scripts/operational-scope-review.sql) |

## 9. Future views: dependencies and compatibility check

Each future view must end in the same operational context and reuse section 4 and 5 unchanged. A
view that needs a different context, a new level or new grant semantics is a separate architecture
decision.

| No. | Depends on | Compatibility check before building |
|---|---|---|
| 01 Group Wise | Group admin scope (G1); several Groups per user, which does not exist today | Picking Group › Category › Sub-Category › Type › Company › Branch gives the same ids as 05; Group-level grants count as scoped; a category choice never widens rights. |
| 02 Category Wise | Category grants given an explicit Company/Branch scope (G1, E12) | A category choice never widens rights; it only filters Types; same result as 04 for the Type finally chosen. |
| 03 Sub-Category Wise | as 02 | as 02, one level lower. |
| 06 Company Business Wise | 05 and 04 | Company then Type then Branch gives the same context as 05; Branch list limited to Branches mapping the Type. |
| 08 Location Wise | G7 Company-owned Locations (E11, E17) | Each Location is owned by one Company; never merges two Companies' Branches at one address; every row shows its Company; same context as 07. |
| 09 Module Wise | Module applicability per Branch or Type (E5) | Choosing a module never grants it; the context is still Company, Branch, Type. |
| 10 Consolidated View | G4 reporting rules for several Companies and lines of business | Multi-business reporting lives here only: no entry or approval from a consolidated context; labels say which Companies, Branches and lines of business are included. |

## 10. G1 to G7 after Step 00-B (as tested)

"Enforced" below means only when the API runs with `OPERATIONAL_SCOPE=enforce`; it is off by default.

| Decision | Status | What is in place and tested |
|---|---|---|
| G1 Delegated access | **Partial** (not fully isolated) | When enforced, create, edit, approve, import and approval limits of invoices, bills, quotations and orders, and create, edit and approve of credit/debit notes and goods receipts, count only scoped grants; edits need the right where the draft is saved; CSV imports need scoped IMPORT and CREATE at each row's Branch; detail and list buttons follow the same decisions. Legacy grants are not rewritten; reports, lists and other modules unchanged. |
| G2 Branch readiness | **Partial** | When enforced, an unmapped Branch allows no business entry or approval for the covered documents; admin-only head office stays usable at company level. Compatibility mode keeps the Primary fallback. |
| G3 Empty mapping / explicit All | **Partial** | Empty mapping means none. Company level is not "all branches" for entries and not "all business types"; a stored "All Types" list is not built. |
| G4 Entry vs reporting | **Partial** | Mapping limits entry and approval only; reports untouched, labelled with what they cover. |
| G5 Branches by business | **Pending** (data) | The views support separate Branches per business at one address; splitting existing Branches is an admin task. |
| G6 Manual configuration | **Partial**; business-specific parts **deferred** | Mappings and grants stay admin-configured and nothing is auto-filled. Manually configured business-specific dashboards, forms and reports are deferred, not built or enforced. |
| G6a, G6b | **Built after Step 00-B** | Company Common expense allocation and bank owner plus operator list are on main (`00074`, `00075`). Branch profitability after allocation is still partial. |
| G7 Company-owned Locations | **Built** | Locations are company-owned (`00071`, `00076`). Location Wise view 08 is still future. |

## 11. Limitations

- Enforcement is off by default and must be switched on only after the review (section 5).
- POS, journals, payments, stock, payroll and production carry no Type and are not affected by the
  rule (journals, payments and stock documents do follow the no-silent-Branch rule on screen).
- Release of notes and goods receipts under enforcement depends on the source document's Branch
  mapping and the operator's scoped grant at that Branch; review both before switching on.
- Screenshots of the selector were not taken in the test environment (no browser could be
  installed there); desktop (1280 px) and phone (375 px) were checked with component tests in
  jsdom, which do not test visual layout or a real browser's event order.
- Notes and goods receipts take their Branch from the source document, not from an options list,
  so on screen they are judged by the user's live rights alone; the server checks them again.
- A form learns of lost access or a changed mapping only when its rights or options are refetched
  (a refocus, a reload or another refetch); until then the server is the check.
- The Approve button does not know the amount limit; an approval above the limit is still refused
  by the server with its own message.
- The source lookups that fill a new credit/debit note or goods receipt use the ordinary right
  (they only read); the form and the server apply the scoped rule.
- The review script reports; it cannot tell which grant review or which mapping fix is right. Those
  stay administrator decisions, and G1 stays partial until legacy grants get an explicit scope
  (a separate, approved design).
