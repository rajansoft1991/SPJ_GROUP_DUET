# G7 company-owned locations: design for Rajan's approval (F14)

**Approved by Rajan on 2026-12-17 at 11:36:21 UTC ("Approve all three") for revision `8a9ca25`:**
Option A storage, codes unique per company with closed codes reserved, and historical exceptions
kept and listed for review (section 9). F15 rehearses exactly this design.

**Built in G7-01 (Rajan's go-ahead on 2026-12-24 in the COMMON-00 thread):** migration 00071 converts
every group on release, as this design describes, and the screens keep each company's locations its
own. See [handoffs/G7-01.md](handoffs/G7-01.md) for what was built and its evidence.

Design only. Nothing in this document changes storage, data or behaviour. F15 (an isolated
rehearsal on a disposable database with synthetic data) starts only after Rajan approves the
three choices in section 9. No live conversion is authorised.

## 1. The rule being implemented

Rajan's decision G7 (2026-12-14, docs/ARCHITECTURE.md section G): each company owns its own
location code, name and address; two companies can be at one address with independent records;
no cross-company sync; never merge by address or name. G5: separate businesses are separate
branches. ORG-01: zero or one active head office, set only by an explicit, authorised,
confirmed and audited action; no automatic promotion. The six levels, G1 to G6b, the Business
and Modules menus and views 04, 05 (default) and 07 stay as they are.

## 2. What the code does today (traced on `40f23b4`)

| Area | Today | Where |
|---|---|---|
| Storage | `locations` is one row per place for the whole group (`group_id`, code, name, address). Each company that works there has its own `branches` row with `location_id`. | migration 00035 |
| Migration 00035 | Turned existing branches of different companies with the same code and name into one shared location, then overwrote every such branch's address with the shared one. Older head offices that were all called HO were merged this way. | 00035 lines 21 to 32 |
| Copies | `syncLocation` copies the location's code, name and address onto every branch at it, across companies. Editing one company's branch edits the other companies' branches. | `internal/admin/locations.go` 123, `company.go` 325 to 380 |
| Attach and detach | Adding a company to a location adds or reopens its branch there (never as head office); removing closes it (a head office only after confirmation). | `locations.go` 140 to 210 |
| Mappings | One branch per company per location (`UNIQUE (company_id, location_id)`), so a company cannot run two businesses as two branches at one place. Types of business are mapped per branch (00036). | 00035, 00036 |
| Codes | The application refuses a new location code already used anywhere in the group; the database only refuses an exact (group, code, name) repeat. Branch codes are unique per company. | `codeTaken`, `company.go` 259; indexes |
| What business data points to | 30 foreign keys point to branches (documents, journals, stock, number series, payroll, POS, e-invoices, grants). Only `branches.location_id` points to `locations`. | foreign keys |
| Reports, stock, numbering | All by branch. No report groups by location. | |
| Grants | `role_assignments.branch_id`; nothing on locations. Location screens are group administration. | |
| Audit | `group.location_created`, `_updated`, `_deleted`, `_companies`; head office changes audited separately. | `locations.go`, `headoffice.go` |
| Recycle bin | Deleted locations are listed and can be restored. | `recyclebin.go` |
| UI | Admin, Group, Branches lists group locations with the companies at each; company branch list shows "shared with". | `components/admin/group.tsx`, `organisation.tsx` |

So the shared design breaks G7 in three places: the sync across companies, the group-wide code
rule, and the one-branch-per-company-per-place constraint. Business data is safe either way,
because it all points to branch rows, which already belong to exactly one company.

## 3. Options

**Option A, company-owned location rows (recommended).** Add `company_id` to `locations`. A
location used by one company becomes that company's (same id). A location shared by two or more
companies is split: each company gets a new row copying today's code, name and address, with
`original_location_id` pointing to the old row; the old row is kept, marked retired, as history.
A location with no branch stays unassigned for an administrator to decide. Each branch keeps its
id and points to its company's row. Sync then touches only the one branch of that company.

- Additive: two new columns, new rows, branch `location_id` repointed. No branch, document,
  stock, numbering, grant or audit row changes.
- Reversible: until anyone edits a split row, repointing branches to `original_location_id`
  and removing the new rows gives back exactly today's state.
- Screens keep their shape (locations listed, now per company); the recycle bin keeps working.

**Option B, identity only on branches.** Treat the branch row as the company's location record
(it already holds code, name and address), stop syncing, and retire the `locations` table.

- Simpler model in the long run, but a larger change: location screens, recycle bin entries,
  the head office review join and the APIs move to branches, and `location_id` must become
  optional.
- Harder to reverse: rebuilding shared rows later would mean matching branches by code or name,
  which G7 forbids.

Recommendation: **Option A**, because it changes the fewest things, keeps every id, and can be
undone exactly.

## 4. Synthetic example

Group "Synthetic Group", companies Alpha Traders (A) and Beta Fuels (B). Synthetic names only.

Before (today's model):

| Location | Code | Address | Branches |
|---|---|---|---|
| L1 | RNC | 1 Main Road, Ranchi | A-RNC open (Trading), B-RNC open (Petroleum): two companies at one address |
| L2 | PLM | 5 Station Road, Palamu | A-PLM open (Trading) |
| L3 | PLF | 5 Station Road, Palamu | A-PLF open (Fertilizer): a second business of A at the same address, made as a separate location |
| L4 | DTG | 9 Bazaar, Daltonganj | A-DTG open, B-DTG closed by unmapping (inactive link) |
| L5 | GYA | 3 Ring Road, Gaya | B-GYA closed, with past invoices and stock |
| L6 | HZB | 2 Lake Road, Hazaribagh | none (unlinked location) |

Counts before: 6 locations, 7 branches, 2 shared locations (L1, L4).

After (Option A):

| Location row | Company | From | Branch | Note |
|---|---|---|---|---|
| L1 | none, retired | | none | kept as history |
| L1a (new) | A | L1 | A-RNC | code RNC, today's address |
| L1b (new) | B | L1 | B-RNC | code RNC, today's address; B may now change it without touching A |
| L2 | A | same id | A-PLM | |
| L3 | A | same id | A-PLF | same address as L2, stays separate (no merge by address) |
| L4 | none, retired | | none | kept as history |
| L4a (new) | A | L4 | A-DTG | |
| L4b (new) | B | L4 | B-DTG (closed) | stays closed; reopening is an explicit action |
| L5 | B | same id | B-GYA (closed) | history stays with B |
| L6 | none, unassigned | | none | listed for an administrator; never guessed |

Counts after: 10 location rows (6 original, 4 new): 7 company-owned and in use, 2 retired,
1 unassigned. 7 branches, all ids unchanged; 4 branch `location_id` values repointed (A-RNC,
B-RNC, A-DTG, B-DTG). Documents, journals, stock, number series, grants, head offices and
audit rows changed: 0. New audit entries: one per split location (2) and one for the
unassigned list.

History in the rehearsal (Correction Round 1 of PR #42): `TestG7Rehearsal` seeds synthetic,
non-zero history for Beta at closed B-GYA (posted invoice GYA/2526/0007, 50.000 LTR at 20.00,
total 1180.00; opening stock 200.000 and the invoice's issue of 50.000, balance 150.000) and at
B-RNC, which the split repoints (posted invoice RNC/2627/0003, 12.500 LTR at 96.00, total 1416.00;
opening 100.000, issue 12.500, balance 87.500). Company, branch, invoice id, date, status,
amounts, line quantity and rate, the stock moves' link to the invoice and branch, the balance and
B-GYA's closed status are checked against these values before conversion, after each refused
attempt, after the conversion (B-GYA stays closed on a location now owned by Beta; B-RNC points
to Beta's own copy), after the second run and after the reversal. Three intentional mismatches
made inside the conversion (the Gaya total, a Ranchi stock quantity, the Gaya invoice moved to
Ranchi) are each caught by the per-company reconciliation and roll everything back. Invoice
lines carry no branch, so they are covered by the whole-table checks of each step rather than
the in-transaction reconciliation.

## 5. Codes

- Unique per company among its open and closed locations: A-RNC and B-RNC can both be RNC.
- Within a company, two places never share a code; the split cannot collide, because branch codes
  are already unique per company. Any branch whose code, name or address differs from its
  location (drift) is reported by the rehearsal, never fixed silently.
- Closed and inactive codes: recommended that a closed branch's code stays reserved in its company,
  because documents, number series and printed papers carry it. Alternative: allow reuse once a
  branch is closed.
- Codes are never renamed by the conversion.

## 6. History, ambiguity and reversal

- Original ids: every kept row keeps its id; every new row records `original_location_id`.
- Historical ownership: unchanged, because every record points to a branch, and a branch belongs to one
  company.
- 00035 already merged some branches and overwrote their addresses. The old addresses are not in
  the database, so the conversion keeps today's address on each new row and lists the rows that came
  from a 00035 merge (for example several companies' HO) for an administrator to review. It never
  guesses an older address.
- Ambiguous or orphan rows (no branch, deleted location with open branches, drift) are listed and left
  as they are.
- Reversal: one transaction repoints branches to `original_location_id`, removes the new rows and clears
  the new columns, with an audit entry. It is exact until a split row is edited; after that it is
  refused, unless the edited values are kept in history first.
- Rehearsal check (Correction Round 1 of PR #42): a retired original has no branches, so today's
  location edit and delete screens accept it. The rehearsal's reversal therefore compares each
  retired original with the copy taken at the split (code, name, address, group, still retired, no
  company, not deleted) and checks that every company copy, moved branch and original still exists.
  Any difference refuses the whole reversal with a named finding (`original_changed`,
  `original_deleted`, `original_missing`, `copy_missing`, `branch_missing`, besides `edited`,
  `moved`, `joined`, `added`) and changes nothing. A last check inside the same transaction refuses
  it if any branch of the group would point to a deleted, retired, company-held or other group's
  location. Evidence: `TestG7Rehearsal` step 7c.

## 7. Access and audit

- No new rights. Location screens stay group administration; grants stay on companies and branches.
  A selection, menu, shared address or master never widens rights.
- Every conversion step and every later change to a company's location writes an audit entry
  naming the company, the old and new ids and who acted.
- Head office: unaffected (kind stays on the branch). No branch is promoted.

## 8. What F15 to F17 would do after approval

F15: on a disposable database with this synthetic example, add the columns (a new migration;
applied migrations are never edited), run the conversion, verify the counts above, run the reversal,
and verify the database is back to its start. No live conversion. Application changes (sync limited to
one company, per-company code rule, per-company screens) come with the rehearsal for review. F16 and
F17 follow the B03 instruction.

## 9. Decisions needed from Rajan (approve together)

1. Storage: Option A, company-owned location rows, with shared rows split and kept as history
   (recommended), or Option B, identity only on branches.
2. Code uniqueness: unique per company, closed codes stay reserved (recommended), or reuse allowed
   after a branch is closed.
3. Historical exceptions: keep today's addresses, list the 00035-merged rows, unlinked and drifted
   locations for an administrator to review, and guess nothing (recommended).
