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
| 01 | Group Wise | Group › Category › Sub-Category › Type › Company › Branch | **Future** | separate approval |
| 02 | Business Category Wise | Category › Sub-Category › Type › Company › Branch | **Future** | separate approval |
| 03 | Business Sub-Category Wise | Sub-Category › Type › Company › Branch | **Future** | separate approval |
| 04 | Business Type Wise | Type › authorised Company › eligible Branch | **Built** | |
| 05 | Company Wise (**default**) | Company › authorised Branch › applicable Type | **Built** | |
| 06 | Company Business Wise | Company › Type › Branch | **Future** | separate approval |
| 07 | Branch Wise | authorised Company Branch › applicable Type | **Built** | |
| 08 | Location Wise | Company-owned Location › that Company's Branch › Type (each Location belongs to one Company, G7) | **Future** (this is G7's "Location Wise view") | separate approval, and G7 Location ownership first |
| 09 | Module Wise | Module › Company › Branch › Type | **Future** | separate approval |
| 10 | Consolidated View | several Companies, Branches or lines of business at once (multi-business reporting), reporting only | **Future** | separate approval |

There is no fourth built view, no placeholder tab and no hidden route for 01, 02, 03, 06, 08, 09
or 10. The searchable marker `TODO(operational-views)` sits at the shared selector definition
([context-selector.tsx](../frontend/src/components/shell/context-selector.tsx)).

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
another Branch, not even the only one left. A user limited to some Branches with nothing stored
gets their Branch only when there is exactly one; with several they choose ("Choose a branch" in
the top bar). A stored Type no longer mapped is cleared and must be chosen again.

**Switching.** Changing Branch or line of business in the same Company does not remount the page:
lists follow the context through their query keys, and an open form keeps its own Branch, Type and
typed work, with a note when the working context differs. Changing Company leaves the page, so it
asks first when any form has unsaved work (invoices, bills, orders, journals, payments, stock
documents, notes and goods receipts), and closing the tab warns. Deep links to a document open that
document; its own branch and type are shown and kept, and the server checks them again on save and
approval.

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
| Linked draft changes Branch or Type | refused | refused |
| Notes and goods receipts | as before | rule checked at create, edit and approval |
| Lists, reports, dashboard | unchanged | unchanged |

Before switching it on, an administrator runs the read-only review
([operational-scope-review.sql](../scripts/operational-scope-review.sql)):

1. active Branches with no mapping;
2. active category, sub-category and type grants (need an explicit scope);
3. drafts whose Branch and Type are not mapped (would be refused on approval);
4. issued documents whose Branch and Type are not mapped (history, kept as it is).

The script changes nothing. Mappings are set by an administrator in Group Business; grants are
reviewed by an administrator. Nothing is auto-filled and no existing Company is modified.

## 6. Legacy grants (known limitation)

A role assignment names exactly one level (ARCHITECTURE.md E12). A category, sub-category or type
grant therefore cannot say which Company or Branch it covers, and today it opens whole Companies
(E1). This step **does not infer permission** from such grants and **does not rewrite** them:

- in the new paths (selector, form options, action buttons, the enforced rule and approval limits)
  they do not count, and the Branch is shown as "Access review needed";
- the user keeps lists and reports as before (G4: reporting is separate);
- affected users are listed by section 2 of the review script.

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
| G1 Delegated access | **Partial** (not fully isolated) | When enforced, create, edit, approve, import and approval limits of invoices, bills, quotations and orders, and create, edit and approve of credit/debit notes and goods receipts, count only scoped grants; edits need the right where the draft is saved. Legacy grants are not rewritten; reports, lists and other modules unchanged. |
| G2 Branch readiness | **Partial** | When enforced, an unmapped Branch allows no business entry or approval for the covered documents; admin-only head office stays usable at company level. Compatibility mode keeps the Primary fallback. |
| G3 Empty mapping / explicit All | **Partial** | Empty mapping means none. Company level is not "all branches" for entries and not "all business types"; a stored "All Types" list is not built. |
| G4 Entry vs reporting | **Partial** | Mapping limits entry and approval only; reports untouched, labelled with what they cover. |
| G5 Branches by business | **Pending** (data) | The views support separate Branches per business at one address; splitting existing Branches is an admin task. |
| G6 Manual configuration | **Partial**; business-specific parts **deferred** | Mappings and grants stay admin-configured and nothing is auto-filled. Manually configured business-specific dashboards, forms and reports are deferred, not built or enforced. |
| G6a, G6b | **Pending** | Not in Step 00-B (common expense allocation, bank accounts). |
| G7 Company-owned Locations | **Pending** | Code still has group-shared Locations; Location Wise is future view 08. |

## 11. Limitations

- Enforcement is off by default and must be switched on only after the review (section 5).
- POS, journals, payments, stock, payroll and production carry no Type and are not affected by the
  rule (journals, payments and stock documents do follow the no-silent-Branch rule on screen).
- Release of notes and goods receipts under enforcement depends on the source document's Branch
  mapping and the operator's scoped grant at that Branch; review both before switching on.
- Screenshots of the selector were not taken in the test environment (no browser could be
  installed there); desktop (1280 px) and phone (375 px) were checked with component tests in
  jsdom, which do not test visual layout.
