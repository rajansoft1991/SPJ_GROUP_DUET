# SPJ_GROUP_DUET · काम का प्राथमिकता क्रम

**B07–B12 · F36–F95 · प्रस्तावित कार्यसूची · कोई नया batch चालू नहीं है**

Cursor अपने platform और foundation के काम पर और Claude Duet अलग [UM-01](UM-01.md) के पाँच Universal Masters पर साथ काम कर सकते हैं।
हर काम की अपनी branch, फ़ाइलों की तय सीमा, अलग test database और अपना PR होगा। [Pre-B07](CONTINUITY.md#pre-b07-queue) के #48–#54 merge हो चुके हैं।
उन्हें दोबारा न खोलें। UM-01 केवल अलग coding assignment है। B09 में उसके परिणाम जाँचें और मौजूदा सुविधा दोबारा न बनाएँ।
B07–B12 में पिछला PR merge हुए बिना अगला सौंपा गया batch अलग branch पर शुरू हो सकता है। F35 की स्वीकृति और राजन की अलग मंज़ूरी के बाद ही पहला batch खुलेगा।

[Current foundation](FOUNDATION_GUIDE.md) · [Cloud working rules](CONTINUITY.md#parallel-work) · [Handoff](HANDOFF.md) · [Architecture](ARCHITECTURE.md)

[Cursor का निर्देश](CONTINUITY.md#cursor-prompt) · [Duet का निर्देश](CONTINUITY.md#claude-duet-prompt) · [राजन के लिए अंतिम pull](CONTINUITY.md#owner-pull)

**हर batch का क्रम** — Cursor और Duet अपनी-अपनी branch पर काम करेंगे। उसी branch से सीधे main के लिए PR बनेगा।
Review वैकल्पिक है। CI सफल होने पर सिर्फ़ राजन merge करेंगे। Review न होने से merge नहीं रुकता। इसके बाद main पर जाँच सफल होने पर
राजन उसी सत्यापित commit को अपने PC पर लेंगे। PC की पुष्टि अलग दर्ज होगी। कोई agent local काम नहीं करेगा।

## पहले क्या पूरा करना है

1. **पहले मौजूदा स्थिति जाँचें।** R01–R02 पर GitHub के नवीनतम commits और CI देखें। R11 में F02 और F28 की वास्तविक स्थिति लिखें। किसी पुराने PASS को नए commit का प्रमाण न मानें। Pre-B07 में मिले नतीजों को संबंधित ID से मिलाएँ। जो सुधार पहले ही main में आ चुका है उसे दोबारा बनाने से पहले उसका परीक्षण करें।
2. **पुराना काम सुरक्षित बंद करें।** R03 में पहले से merge हुए PR [#45](https://github.com/rajansoft1991/SPJ_GROUP_DUET/pull/45) और [#46](https://github.com/rajansoft1991/SPJ_GROUP_DUET/pull/46) की संगतता जाँचें। R04–R09 से backup और restore का प्रमाण लें। R10 में B06 के बाकी परीक्षण पूरे करें। दोनों को दोबारा न खोलें। [#46 → #55 → #56 का क्रम](CONTINUITY.md#parallel-work) अपनाएँ। हर merge के बाद main की जाँच पास होने दें। कोई live deploy नहीं।
3. **R12 और F35।** F35 का निर्णय B06 के वास्तविक merged commit पर लें। दोनों PR के बदलाव साथ आने के बाद प्रभावित जाँच फिर चलाएँ। F35 पर HOLD हो या राजन ने आगे का कार्यक्रम मंज़ूर न किया हो तो B07 न खोलें। इस दस्तावेज़ का merge अपने आप काम शुरू नहीं करता।

## छह batches का क्रम

| क्रम | Batch | पहले क्या मिलना चाहिए | क्या साबित होने पर आगे बढ़ें |
|---|---|---|---|
| 1 | B07 · F36–F45 | R01–R12 की समीक्षा, F35 की स्वीकृति और आगे बढ़ने का निर्णय | गलत posting रुके, backup से वापसी संभव हो और पुराने voucher, stock व ledger मिलें। |
| 2 | B08 · F46–F55 | B07 के बाद भरोसेमंद company, branch और posting links | सही user को सही काम मिले। दूसरी company, branch या business के अधिकार न खुलें। |
| 3 | B09 · F56–F65 | B08 के लागू अधिकार और group की सीमा | एक ही Master कई कंपनियों और वर्षों में चले। निजी दरें, बैंक और बकाया अलग रहें। |
| 4 | B10 · F66–F75 | B09 में Party, खाते और पहचान का निर्णय तथा वापसी का प्रमाण | बैंक, खर्च, बकाया और आपसी कारोबार का मिलान हो। Group report में दोहरी गिनती न हो। |
| 5 | B11 · F76–F85 | B10 तक स्थिर लेनदेन, अनुमति और रिपोर्ट | सभी सक्रिय API और पुराने clients जाँचें। वास्तविक उपयोग जैसे load पर सही नतीजे और स्वीकार्य गति साबित हों। |
| 6 | B12 · F86–F95 | B11 के बाद जाँचा हुआ एक ही संस्करण | पूरा recovery अभ्यास, device और security जाँच, स्वतंत्र रिपोर्ट और राजन का अलग निर्णय। |

## हर batch के भीतर काम का क्रम

| Batch | एक बार में एक ID, बाएँ से दाएँ |
|---|---|
| B07 | F36 → F37 → F38 → F39 → F40 → F41 → F42 → F43 → F44 → F45 |
| B08 | F46 → F47 → F48 → F49 → F50 → F51 → F52 → F53 → F54 → F55 |
| B09 | F56 → F61 → F58 → F59 → F60 → F57 → F62 → F63 → F64 → F65 |
| B10 | F66 → F67 → F68 → F69 → F70 → F71 → F72 → F73 → F74 → F75 |
| B11 | F76 → F77 → F78 → F79 → F80 → F81 → F82 → F83 → F84 → F85 |
| B12 | F86 → F87 → F88 → F89 → F90 → F91 → F92 → F93 → F94 → F95 |

B09 में सूची और तारीख़ का नियम F61 पर दर्ज है: group का वर्ष 1 अप्रैल–31 मार्च, IST, और यह केवल list filter है। F58–F60 में पहचान, duplicate और पुराना इतिहास सुरक्षित करने के बाद F57 का Dashboard बनेगा। F64 पर group party का निर्णय दर्ज है; कार्यान्वयन पूरा नहीं है। F65 बदलाव और वापसी का अभ्यास उसके बाद करेगा। F95 का अंतिम निर्णय merge के बाद दर्ज होगा।

## Early checks for every batch

- **First priority is preventing loss and unintended access.** Before a change, capture a failing example or a proven baseline. Before schema or data-shape changes, rehearse backup, restore and rollback on isolated synthetic data. Check tenant and business isolation before widening any read, write or export. A confirmed data-loss, unauthorised-access or financial-integrity defect stops affected work immediately. Follow the owner pause procedure for an out-of-scope fix.
- **Avoid late surprises.** Record API compatibility and migration impacts with each change. Run affected regressions, including denial, retries and audit failure where relevant. Verify recovery and performance at the point of change. B11 and B12 repeat those checks across the integrated system. They are not the first time a safeguard is tested.
- **Use the displayed order.** IDs are stable references. Within each batch follow the headings below. Proceed after proof on the same assignment. Keep one PR per batch. Review is not mandatory. Rajan's merge and green post-merge verification still apply. The next assigned batch may start on a separate branch before the previous PR is merged. An unanswered decision blocks its dependent work. Do not bypass it by switching developers or opening a different batch.
- **Record actual outcomes.** Preserve the [six levels](ARCHITECTURE.md), G1–G7, both menu styles and views 04, 05 and 07. Use cloud-only synthetic fixtures. No local files, live data, credentials, settings, deployment or automatic feature work. Use an approved redacted GitHub register for the T references. If evidence or an approved environment is missing, report the specific gap. Never invent a result.
- **Pending risks.** F02 and F28 retain their existing owner-approved treatment. No PASS for unverified work. F28 still holds production. Neither deferral can substitute for a required later test. Prepare F95 before merge. Record the owner decision after merge as described in the [merge procedure](CONTINUITY.md#merge).

## Open-work reconciliation · R01–R12

Refresh all evidence. R01–R12 are checks on existing work, not twelve new PRs. An earlier finding may
already be resolved. Record its proof on the current candidate before proposing a fix. Keep one developer per
assigned scope, preserve authorship and never change the owner of an existing PR by inference.

### R01 · PR #44 · verified baseline

- [ ] Re-read the latest remote base and both PR tips before work. The 20 December reference is main 20e7faa. Verify whether the listed defects still apply.
- **Proof** — Record all three full SHAs, the main run and observed cloud checkout state. Treat new commits as new evidence, never reuse an old PASS blindly.

### R02 · Cloud workspace and branch safety

- [ ] Confirm the assigned GitHub branch, verified parent and clean cloud checkout. The previous local alignment task is retired from agent work. Do not access or alter the owner's PC.
- **Proof** — Record remote and cloud commit equality, isolated synthetic data, one writer per assignment and the peer conflict check. Separate read-only analysis from development.

### R03 · #45 + #46 · Combined CI

- [ ] If a mismatch is confirmed, coordinate one compatibility fix. Check the approved inventory of ci.yml, infra.yml, server-check.yml and deploy.yml by role, action pins, triggers, permissions and provenance. Support the actual ordered merge path.
- **Proof** — Run policy on each valid intermediate state and combined candidate. Unknown workflow and excess permissions must fail. Run full CI and infrastructure suites together. No bypass.

### R04 · #46 · Offsite retention

- [ ] Reconcile missing remote objects and ambiguous uploads by verified bytes. Do not count the sent list or size alone. Protect pre-existing and unowned copies, last records without newline and lookalike names.
- **Proof** — Keep 7 genuine copies and custom minimum 2, where available. Failed or uncertain cycles prune nothing. Verify same-size wrong bytes, protected mismatch, missing object and identical retries using isolated synthetic fixtures in the cloud.

### R05 · #46 · Restore interruption

- [ ] Handle unknown prepare outcomes, interrupted renames, missing database, stale markers and fallback identity. Distinguish confirmed unchanged state from an unknown result.
- **Proof** — Simulate 125, 137, 255, exit 3 and loss during rename. Preserve evidence and copies. Writers start only after confirmed recovery or known safe refusal.

### R06 · #46 · Staging database ownership

- [ ] Stop on failed catalog lookup or creation. Require proof of ownership before writing to or dropping a staging database.
- **Proof** — A pre-existing staging database survives lookup, create and ownership faults untouched. Valid owned cleanup still works under the real container shell.

### R07 · #46 · Backup identity

- [ ] Bind one validated checksum record to the actual backup name and bytes. Preserve that validation through copy, restore, rollback and offsite transfer.
- **Proof** — Refuse swapped or multiple manifests, damaged bytes and replacement during copying. Test dump and SQL gzip plus valid external recovery paths.

### R08 · #46 · SSH और HTTPS

- [ ] Treat every key inventory record consistently, including a missing final newline. Distinguish absent first listener from a presented invalid certificate or uncertain TLS negotiation.
- **Proof** — Reject an extra, duplicate or malformed key and TLS verification or handshake failure. Keep legitimate first-install and healthy controls, with no private output.

### R09 · #46 · Backup health

- [ ] Verify fresh nonempty success evidence tied to the actual daily backup pair and matching metadata. Bound fresh-install grace and watch failure ordering.
- **Proof** — No false green with missing pair, empty marker, future time or stale evidence. Test restart, recovery, and an actual successful cycle.

### R10 · #45 · F33, F34 और integration

- [ ] Finish device and 200% zoom evidence, remaining rehearsal decisions and synthetic combined tests. Recheck F30–F32, the backup seams, distinct roles and candidate provenance. Record scale limits.
- **Proof** — Keep the original evidence for both reviewed heads and verify their combined result on the #46 merge commit. Record the #45 owner exception and F33 deferral. Production stays disabled.

### R11 · F02 और F28 · pending register

- [ ] Record owner decisions for repository protection and available staging. Recheck browser, ingress, logout and cache controls on the approved topology when available. Do not change owner settings.
- **Proof** — Keep each unproven item PENDING with owner, risk, next trigger and follow-up date under the existing rules. No PASS for an unperformed test. F28 holds production.

### R12 · F35 · पुराना चक्र बंद करें

- [ ] Before accepting B06, review F00–F34 records, F33 and F34 outcomes, corrections and residual risks. Record F35 decision. Preserve separate reviews of both PRs and confirm final integrated main.
- **Proof** — Rajan merges accepted work only. Verify both merges, exact contents and green post-merge CI. The next programme needs explicit adoption after F35. No automatic rollout.

**Exit** — Use the verified merge records for #45 and #46. Complete F35 under the current guide. Track F02, F28 and F33 separately until actual verification.

## B07 · Database integrity and document correctness · F36–F45

**Decisions and constraints** — D3 future numbering is the 4+2+4+6 design in F42. 1 April 2027 is a proposed document-date target only, and activation stays off. Historical numbers stay. Agree D2 rounding by currency and the handling of existing exceptions. No bulk rewriting.

**Why this order** — F36–F38 first establish a restorable baseline, safe migrations and valid ownership links. F39–F41 protect balances and reversals before F42–F44 address numbering, Hindi validation and duplicate saves. Keep D3 on hold until its proof passes. F45 reconciles everything.

### F36 · पुराने डेटा की जाँच और upgrade baseline

- [ ] Inventory all accounting, inventory and numbering write paths. Reconcile schema, balances, cancelled documents, duplicates and source links on a synthetic clone of the supported schema. Classify old exceptions separately.
- **Proof** — Fresh install and upgrade produce a signed comparison by company, branch, currency and FY. Every variance has an ID and disposition. No automatic repairs.

### F37 · Migration बदलने या दो बार चलने से रोकें

- [ ] Baseline checksums for applied migrations, serialize upgrade jobs and specify compatibility and recovery for irreversible steps. Preserve the existing migration history.
- **Proof** — Edited history is refused. Two runners apply once. Interrupted upgrades can resume or restore safely. Verify schema and audit retention after recovery.

### F38 · Company और branch के रिश्ते

- [ ] Add database constraints or equivalent verified safeguards on child, parent, source and reversal links. Reference group-owned definitions through the correct group.
- **Proof** — Cross-company, wrong-branch and wrong-group references fail through API and direct SQL. Valid shared definitions work across two authorised companies.
- [ ] **E2 · Primary Business Type documentation** — Reconcile `docs/ARCHITECTURE.md` (D2, E2, F1 and related references) with `docs/ORG_INTEGRITY.md`, index `one_primary_type` and migration `00044`. Explain how the database enforces exactly one valid primary at commit for affected companies. Existing inconsistent records need a separate read-only preflight. Preserve the six levels and applied migrations.
- **Additional proof** — Cite the F16 test results for a valid replacement, zero, two and invalid primaries. Verify that the current guidance no longer describes enforcement as application-only. Distinguish historical findings from current guarantees.

### F39 · पूरे journal का debit और credit

- [ ] Enforce balanced posted journals at commit, including header totals, amounts, precision and permitted exceptions. Cover every posting path and direct database writes.
- **Proof** — One-sided, moved, edited or deleted posted lines cannot leave a mismatch. Valid multi-line and rounding cases commit. Concurrent sessions cannot commit an imbalance.

### F40 · Approval के बाद सुरक्षा और reversal

- [ ] Protect posted amounts, dates, stock and references from edits. Require traceable corrections, original linkage and authorised period handling for reversals.
- **Proof** — Direct post-edit, duplicate reversal and closed-period changes fail. Valid partial and full corrections retain the original history and balance.

### F41 · Stock, accounts और audit साथ रहें

- [ ] Check invoice, purchase, POS, journal, payment and inventory posting as appropriate. Use one atomic unit for local effects and explicit recovery for external outcomes.
- **Proof** — Inject failure between each effect. A retry produces one valid document, the correct stock and ledger, and the required audit. Test concurrent period close and reconciliation.

### F42 · D3 • Stock transfer का नंबर

- [ ] The approved future format is 4+2+4+6: four-character branch, two-character type, four-digit fiscal year and a six-digit serial padded with leading zeroes. Example shape: `MH04TI2627000001`. Historical numbers stay as issued. TI remains the transfer tax invoice marker in the design. The design list CT, RF, DC, GT and TI is not the registry now in `backend/internal/codes/voucher.go`, which records SI, PI, CN, DN, ST, PS, PR, RC, PY, JV, QT, SO, PO, GR, SA, SR, YE, PD, PL and SE. Live issue still uses the current formats, including `BRANCH/TI/FY/NNNN`. A branch whose code is not four characters continues only an eligible existing series. 1 April 2027 is a proposed document-date design target only. Activation stays off: `CutoverDate` is empty and live approval does not issue the new format. Do not renumber history. Keep the e-way path on hold until the activated format is verified.
- **Proof** — Test four-character branches, the six-digit serial, year change, collisions, cancellation and repeated submission. Show that a non-four-character legacy branch stays on its eligible existing series. The same number fits the current 16-character application check throughout. Proof of the design is not live activation.

### F43 · D2 • POS और पुराने branch codes

- [ ] Check retained long branch codes and POS invoice references against the approved numbering design. Document owner handling for historical overlength records.
- **Proof** — Simulate 4, 5 and longer existing codes, sequence overflow, two tills and retry. Verify unique matching invoice, print and export references without renumbering history.

### F44 · D1 और D4 • हिंदी और duplicate save

- [ ] Agree a Unicode length rule for reasons across UI, API, payroll and production. Prevent repeated Units submissions on slow requests while preserving edits and legitimate retries.
- **Proof** — Boundary tests at 299, 300 and 301 in Hindi and English. Enter plus click during a delayed save creates one request. A lost response produces no duplicate or false conflict.

### F45 · जमा, बकाया और stock का मिलान

- [ ] Run an end-to-end ledger and stock reconciliation pack on synthetic fixtures including imports, edits, returns, opening balances, close and rollback. Record exceptions with owners.
- **Proof** — Trial balance, stock valuation, source totals and party balances reconcile to the approved rounding rule. Re-run D1–D4 and the earlier release regression matrix.

**Exit** — Every invalid posting is rejected atomically. Valid journals, stock and old references reconcile after upgrade and rollback.

## B08 · Organisation and access isolation · F46–F55

**Decisions and constraints** — Confirm G5 for Retail and Wholesale under one business, which users may use explicit All, and the scope rollout order. Preserve all recorded G1–G7 decisions.

**Why this order** — Inventory rights before changing location ownership. Establish valid branches before testing delegation, entry and reporting. Check access through both menus, department duties, revocation and rollback before a simulated rollout.

### F46 · सभी grants और mappings की सूची

- [ ] Reconcile actual coverage against G1–G7 using the existing F22 conversion report. Map legacy type grants, overlapping roles, owners, unmapped branches and prior limits to explicit scope.
- **Proof** — Produce a before and proposed-after permissions comparison without changing grants. Flag every newly widened or lost right. Include company-only and head-office users.

### F47 · G7 • स्वतंत्र Company Locations

Built on main as G7-01 (`00071`) and location row-level security (`00076`). See `docs/B08_F47_LOCATIONS.md` and `TestF47CompanyLocations`.

- [x] Promote the proven rehearsal into a reviewed migration and UI design for separate company-owned locations. Preserve branch IDs, historical addresses, codes and links. Plan reversal.
- **Proof** — Two companies at one address can independently edit and close locations. Repeat the upgrade and restore on a clone. No cross-company changes or unaccounted links.
- [x] **WA-07 · Location row-level security (RLS)** — Verify the effective location policies and privileges of the actual restricted runtime role on synthetic data. Record the current group boundary before G7. Enforce database isolation for company-owned locations with RLS or a proven equivalent before rollout. Keep application checks. The missing policy in migration `00035` alone does not demonstrate a data leak.
- **Additional proof** — Using API and restricted-role database tests, cover two companies at one address and a second group. Authorized reads and edits succeed. Unauthorized reads, inserts, updates, ownership changes and deletes cannot expose or alter another tenant’s rows. Verify missing scope and pooled connection reuse fail closed. Repeat after upgrade and restore.

### F48 · G2, G3, G5 • Branch readiness

- [ ] Separate setup and admin-only offices from operational branches. Empty mapping grants nothing for typed entry. Keep explicit All within its approved scope. Preserve optional Head Office and code locks.
- **Proof** — Allow setup without HO. Reject implicit primary fallback and unmapped entry. Test Palamu and Palamu Cement separately, HO conversion, same-business variants and newly added types.

### F49 · G1 • Role, delegation और approval limits

- [ ] Verify scope by resource, company, branch, business type, action, ownership and amount. Preserve inactive legacy Allows and effective Denies when roles, copies, invitations or grants change.
- **Proof** — All four ACCESS_SCOPE and OPERATIONAL_SCOPE combinations pass mixed-role tests. Own-only Retail stays limited with full Wholesale. A restricted manager cannot delegate a higher ceiling.

### F50 · G4 • Entry और report permissions

- [ ] Cover lists, totals, drill-down, details, exports, search, print, scheduled work and attachments with server checks. Keep independent report permission separate from entry and approval.
- **Proof** — A report-only user can read permitted history but cannot post. A restricted user cannot retrieve another scope using totals, a link, an export or a stale tab.

### F51 · बाकी posting paths की scope जाँच

- [ ] Extend operational checks to the applicable POS, stock, production, journal, payment and payroll paths. Separate genuinely common entries and keep inter-branch documents consistent.
- **Proof** — Direct and linked drafts, approvals, returns and reversals honour both source and destination. No silent business choice, number issue, stock or journal on refusal.

### F52 · G6 • Module configuration और दोनों menu

- [ ] Use one decision path for group entitlements, company switches, business selection, local applicability and user rights. Keep module-wise and business-wise navigation over the same actions.
- **Proof** — Views 04, 05 and 07, direct links, dashboards and both navigation styles agree for the same user. A disabled module stays unavailable. Preserve unsaved work on context change.

### F53 · विभाग, पद और जिम्मेदारी

- [ ] Translate the F18–F20 definition and 12-area matrix into an approved assignment model. Separate department, job title, temporary duty and permission. Verify maker and checker exclusions.
- **Proof** — A transfer, leave substitution or expiry cannot add a new permission. Test conflicting duties, approval routing and revocation across all 12 areas with synthetic staff.

### F54 · Login, audit और अधिकार वापसी

- [ ] Recheck privileged MFA, recovery, session rotation, revocation, personal fields and incident reporting after scope changes. Verify required audit and current authority at dispatch.
- **Proof** — Exercise two instances, two devices, role expiry, logout and audit failure. Enforce the recorded revocation bound and prevent duplicate invoice email, stale exports or private-field disclosure.

### F55 · Scope activation का सुरक्षित अभ्यास

- [ ] Rehearse a phased switch on synthetic staging. Explain every affected user, default setting, validation query, recovery path and who can authorise the change.
- **Proof** — Record four-mode evidence, converted and unchanged grants, and a return drill that cannot silently reopen rights. Actual activation stays an owner decision.

**Exit** — A second company, branch or type cannot inherit access by accident. A permitted user can finish the same work. Record deployment choices separately.

## B09 · Group-wide master identity · F56–F65

**Decisions and constraints** — Resolve list and privacy questions first, then universal definitions. F64 already records one group-wide party identity. Implementation is not built. Matching and merge exceptions that are still unresolved stay pending. Existing Excel topics are references, not an automatic feature order.

**Why this order** — F56 and F61 settle list, privacy and date rules first. Define identity, duplicate protection and history before exposing the dashboard. Prove shared references and confidential fields before building the recorded F64 party identity. F65 follows that recorded decision and proves reversal. Company balances and role balances stay separate. There is no automatic offset across companies or across roles.

### F56 · Excel और Master Register का मिलान

- [ ] Revalidate T01–T64 against the accepted build and every existing Master Register row. Classify as proved, partial, missing, decision or later product work. Preserve the original row and evidence.
- **Proof** — All 64 IDs and 49 source cells are accounted for. Identify duplicates by reference. Resolve A39, list date field, year meaning and private-field questions with the owner before relying on them.

### F61 · View List का date contract

- [ ] Specify T25–T35 as reusable behaviour, including 12 options in total, Current Quarter by default and All Dates only for Master and Voucher lists. Every Universal Master list uses the group financial year 1 April–31 March in IST, whether zero, one or many companies are selected. That year is a list filter only. It does not change stored masters, company books or report totals. Confirm the date field and reset sequence.
- **Proof** — Test quarter and FY boundaries, midnight IST, 29 February and future due or planned dates, with zero, one and many companies selected. Old authorised active masters remain searchable during entry. Reports and duplicate checks ignore list filters.

### F58 · साझा पहचान और स्थानीय settings

- [ ] Define immutable group identity, aliases, version, activation, dependencies and history for each master family. Keep company terms, local rates, inventory and balances outside identity.
- **Proof** — Reuse the Unit reference test with two companies, two years, multiple branches and two groups. Use one definition ID and show separate operational facts.

### F59 · Duplicate, code और history

- [ ] Design reliable matching for Hindi and English names, aliases and genuine identifiers. Preserve approved organisation code rules and historical codes without forced renaming.
- **Proof** — Simultaneous duplicate creation is blocked or explicitly resolved. Similar names with different legal identities are not auto-merged. Protected codes stay locked after creation.

### F60 · Deactivate, recycle और restore

- [ ] Protect referenced definitions from destructive deletion. Record creator, updater, version and reason. Separate inactive records from historical documents and define conflict-safe restoration.
- **Proof** — Deactivate and restore during concurrent edits. Existing vouchers preserve their original reference and display. A reused code cannot silently reattach to another record.

### F57 · Group Master Dashboard

- [ ] Make authorised definition management reachable without choosing a company, branch, business or financial year. Separate master maintenance, usage and transaction permissions.
- **Proof** — With no company or FY selected, an authorised group editor can work. A company-only user can select permitted definitions without editing them. Cross-group access is denied.

### F62 · Item, Service, UOM और reference data

- [ ] Define reusable units, conversions, items, services and controlled reference tables with permitted local application. Keep warehouse quantity, valuation, price and tax facts separate.
- **Proof** — Reuse an item across businesses and FY with different branch quantities and rates. Invalid conversions fail. Changes do not alter historical quantities, descriptions or rates.

### F63 · Ledger, bank और संवेदनशील जानकारी

- [ ] Define group account classifications and controlled banking references. Separate company ledger instances, ownership, branch eligibility, opening balances and restricted documents from shared definitions.
- **Proof** — Two companies can use the same classification without seeing each other's bank details or balances. Verify access logs, limited exports, verified bank changes and retention decisions.

### F64 · Party • group पहचान

- [ ] One universal party belongs to the group. The same party may be a customer and a supplier. Each company keeps its own accounts, terms, visibility and balances. Customer and supplier balances stay separate. There is no automatic offset across companies or across roles, and no automatic merge of similar parties. Unresolved matching and merge exceptions stay pending. Record identity matching, multiple registrations, addresses, contacts and dispute handling when this model is built. The decision is recorded. The implementation is not built.
- **Proof** — Review one party in two companies, both roles, partial payment, independent credit holds, bank changes and old invoices. Each company balance and each role balance stays separate. A similar name is not merged automatically.

### F65 · Master migration और वापसी अभ्यास

- [ ] Produce a reversible old-ID to new-ID crosswalk on synthetic data. Preserve uncertainty for manual resolution. Respect separate MASTER-07 approval before any real conversion.
- **Proof** — Counts, usage links, stock, dues and historical document snapshots match before and after a repeat run and reversal. Unresolved matches block the affected conversion.

**Exit** — The same master ID works across companies, branches, categories and financial years in one authorised group. Another group remains isolated. No business balance is shared by mistake.

## B10 · Accounting boundaries and consolidation · F66–F75

**Decisions and constraints** — Approve allocation rounding, treatment without HO, eligibility of shared accounts, intercompany matching and consolidation policies with the accounting owner. Full business screens are a later decision.

**Why this order** — Secure books and periods before money moves. Settle bank access and common expenses before allocation. Verify both sides of inter-company transactions before elimination and reporting. Close with an accounting-owner reconciliation.

### F66 · Books और financial periods

- [ ] Model company books, FY, branch, activity and common costs independently of master identity. Define posting, opening, closing and authorised reopening for mixed periods.
- **Proof** — Post at year boundaries for two companies. A locked year remains unchanged. Moving to a new FY reuses masters and carries only approved opening balances.

### F67 · G6b • दो प्रकार के bank खाते

- [ ] Define company-common and branch-specific bank accounts together, with separate access for payment, approval and reconciliation. Prevent unintended transfers across companies.
- **Proof** — A branch may pay from a permitted common account or its own account. Another branch account is refused. Reconcile bank statement and ledger once per settlement.

### F68 · G6a • Common खर्च

- [ ] Record company common expenses once at authorised HO with optional later allocation. Keep a company without HO valid. Decide its common-expense path without automatic HO creation.
- **Proof** — One shared salary or office cost creates one payable and payment. No silent assignment to the primary type or invented HO. Unallocated balances remain visible.

### F69 · Distribution और reversal

- [ ] Specify equal, percentage and amount allocation. Pin the rounding rule and authorise changes, reversals and period locks. Keep payment and cost attribution separate.
- **Proof** — On ₹10,000, allocate ₹6,000 and ₹2,500 and retain ₹1,500 common. Reversing an allocation preserves total expense, cash movement and audit history.

### F70 · Payable और receivable

- [ ] Model outstanding bills, advances, partial settlement, due dates, credit and debit notes by company and party role. Keep open items distinct from shared party identity.
- **Proof** — A dual-role party with activity in two companies reconciles to each subledger and control account. No silent offset, duplicate collection or invoice date beyond the allowed date.

### F71 · Inter-company दस्तावेज़

- [ ] Define linked but independently authorised company records for transactions between companies. Include partial acceptance, returns and a durable matching reference.
- **Proof** — Both books can be traced from one reference. Duplicate delivery or retry cannot create another pair. Unmatched events enter a queue without forced approval.

### F72 · Stock transfer और valuation

- [ ] Separate internal branch stock movement from intercompany movement. Preserve FIFO or weighted-average policy by company, quantities, in-transit differences and historical cost.
- **Proof** — Reconcile dispatch, partial receipt, transit loss, return and cancellation. Reject invalid period and duplicate receipt. D3 numbering tests run with these fixtures.

### F73 · Group में मिलान और elimination

- [ ] Define assurance checks for matched internal sales, purchases, balances and transfers. Keep consolidation adjustments separate from legal books and retain their reason.
- **Proof** — A matched ₹25,000 internal sale leaves no duplicate external turnover. A timing difference shows as unmatched. Reversing the consolidation changes neither company ledger.

### F74 · Group reports और profitability

- [ ] Prove trial balance, consolidated balance sheet, P&L, branch and type profitability with separate permissions. State period, common cost, elimination scope and missing data.
- **Proof** — Company totals plus distinct adjustments reconcile to group totals. A multi-type company counts once. A restricted user cannot infer excluded totals or drill into another company.

### F75 · Accounting acceptance pack

- [ ] Run a synthetic period through the agreed posting and consolidation model including correction, closing, reopening, year change and restore. Record accounting-owner approval and open policies.
- **Proof** — Compare ledger, stock, cash, tax references and open items before and after rollback. Archive a reproducible reconciliation with every difference explained. No live posting.

**Exit** — Separate books always reconcile to the combined result and adjustments. Unmatched or unauthorised transactions remain visible as exceptions.

## B11 · Interfaces, performance and maintainability · F76–F85

**Decisions and constraints** — Confirm public and internal API policy, response-time targets by workload, retention and import/export ceilings before performance sign-off.

**Why this order** — Inventory routes and lock compatibility before structural cleanup. Validate lists, background delivery and concurrency before measuring the workload. Optimise only measured issues and repeat the same tests.

### F76 · API की पूरी सूची

- [ ] Recount all routes and callers on the new build. Start from 374 routes, 21 detailed contracts and 86 unresolved frontend call sites on the baseline. Assign a responsible module and scope.
- **Proof** — Every registered method and path maps to one owner and contract plan. Every unmatched caller has a verified destination or documented removal. Freeze a reproducible baseline.

### F77 · महत्वपूर्ण API contracts

- [ ] Cover financial writes, approvals, stock, grant changes, sensitive exports and recovery routes first. Specify request, response, permission, failure, validation and retry behaviour.
- **Proof** — Contract tests prove valid, denied, stale, malformed and repeated requests. A breaking change is detected against accepted main and cannot pass unnoticed.

### F78 · बाकी API और client matching

- [ ] Expand machine-readable contracts to the active inventory. Generate or verify client types and version compatibility. Reconcile retired and internal routes explicitly.
- **Proof** — 100% of active supported endpoints have validated behaviour. No unclassified route, unknown call site or undocumented exception. Report coverage by area with the new denominator.

### F79 · Module boundaries और दोहराव

- [ ] Recheck ownership of tables and APIs, shared validation, audit, error mapping and transaction boundaries. Preserve the modular monolith and existing public behaviour.
- **Proof** — CI rejects forbidden writes, import cycles, missing owners and stale exceptions. Remove duplication only where regression tests prove unchanged behaviour.

### F80 · List, export और reporting load

- [ ] Use measured filtering, server pagination, stable sorting, query plans, bounded exports and reconciled totals. Retain the saved 12 date choices and separate rows from dates.
- **Proof** — Quarter, All Dates, custom rows and large exports return the same permitted records as their source. No missing or repeated page rows during supported changes.

### F81 · Updates और background work

- [ ] Make long imports, exports, email and alert delivery recoverable. Define timeouts, safe retries, duplicate protection and visible status for partial results. Recheck authority on sensitive delivery.
- **Proof** — Exercise offline retry, timeout after acceptance, restart, worker overlap and stale authority. The recipient, ledger and audit each show the correct outcome exactly once where required.

### F82 · दो API instances की संगति

- [ ] Exercise session invalidation, permission and module cache changes, throttling, scheduled work, shared state and stable shutdown across two instances. Add infrastructure only on measured need.
- **Proof** — Move the same user between instances. Role removal meets the promised bound, deleted sessions stay closed and repeated jobs have one business effect.

### F83 · वास्तविक काम जैसा load test

- [ ] Run the approved 100 companies, 500 branches, 500 users and 100 concurrent users on representative volumes. Include writes, TLS, reports, exports, branch switches and overlapping backup.
- **Proof** — State hardware, data volume, duration and mix. Report throughput, p50, p95, p99, queueing, pool waits, CPU, memory, IO and errors. Count expected refusals separately. No lost or mis-scoped entry.

### F84 · मापकर performance सुधारें

- [ ] Address demonstrated bottlenecks through indexing, query design, pool limits, cache invalidation or work scheduling. Keep a capacity and cost plan for one host and expansion.
- **Proof** — Repeat the identical workload with slow clients, pool pressure and a long run. Compare to F83 and agreed budgets. Test rollback of each material change and measure degradation.

### F85 · Compatibility और release regression

- [ ] Run the current PR matrix, old client compatibility, multilingual input, date rules and change-sensitive device tests. Enforce module and API checks at every future merge.
- **Proof** — Demonstrate a rejected breaking fixture, passing valid upgrade and no skipped required suites. Reconcile the route and test denominators and record remaining design debt.

**Exit** — Every active route and client call is accounted for. A mixed workload meets the written targets without data mismatch, scope errors or duplicate work.

## B12 · Operational resilience and final assurance · F86–F95

**Decisions and constraints** — Owner approves the isolated rehearsal environment, offsite storage and custody, incident contacts, performance objectives, pilot scope and rollback authority separately.

**Why this order** — Verify the release inputs and environment before recovery, alert, device and privacy drills. Repeat the entire rehearsal on one candidate. Reassess affected evidence after any change. Put the owner decision last.

### F86 · Release के सभी inputs

- [ ] Recheck F30 after every workflow and image change. Pin reviewed dependencies and actions, inspect build provenance and document the response to dependency updates and CI outages.
- **Proof** — CI recognises all approved workflows and denies unexpected changes. Rebuild, compare inputs and demonstrate withdrawal of a bad candidate without exposing secrets.

### F87 · Runtime और browser boundary

- [ ] Repeat F02 and F28 evidence where applicable. Review HTTPS, origin, cookie, cache, proxy, logout, least-privilege runtime, migration, maintenance and permitted production operations.
- **Proof** — Record the exact topology and non-secret evidence. Normal API cannot migrate or act as owner. Browser history and shared devices show no private data after logout. Unverified F28 holds production.

### F88 · Backup ownership और storage

- [ ] Prove encrypted base backups, transaction-log archive and independent offsite storage with controlled retention, key custody and renewal. Recheck all seven PR 46 findings and manual-name retention.
- **Proof** — Missing, changed, old, protected, ambiguous and manually named copies are handled correctly. A failed cycle prunes nothing. Read back a recoverable copy without relying on the lost host.

### F89 · Disaster recovery • RPO और RTO

- [ ] Rebuild on a clean independent host using the approved recovery source and representative scale. Include loss of the primary server, corrupt material and recovery to a chosen time.
- **Proof** — Measure from outage to usable authorised service and last durable recovered entry. RTO at most 120 minutes and RPO at most 15 minutes. Reconcile stock, ledger, audit and files. Simulation alone is labelled.

### F90 · Monitoring, alerts और incident drill

- [ ] Monitor backup age, archive delay, disk growth, pool pressure, failed deploys, TLS, email delivery and required audit. Document incident ownership, escalation, privacy-safe support and restoration.
- **Proof** — Trigger each alert in isolation. Record delivery, outage fallback, retry, acknowledgement, recovery and closure. An empty or future-dated success marker never proves health.

### F91 · Devices, भाषा और accessibility

- [ ] Recheck F33 on changed screens across approved Windows, macOS, Linux, Android and iOS combinations with Chrome, Edge, Firefox and Safari where supported. Verify keyboard, focus, zoom, touch and Hindi.
- **Proof** — Record devices, browsers, native 200% zoom, touch, interrupted networks, session change and draft safety. Record automation and real devices separately. Explain unsupported combinations.

### F92 · सुरक्षा और privacy review

- [ ] Review identity, access, separation of duties, audit completeness, retention, attachments and sensitive field handling on the release candidate. Verify earlier corrections did not regress.
- **Proof** — Record positive and denied evidence by role. No untriaged high-impact exception, private content in support evidence, unowned risk or untested emergency access process.

### F93 · एक ही revision पर पूरा rehearsal

- [ ] Repeat install, upgrade, migration, readiness, rollback, business reconciliation, recovery, access checks and agent takeover using the combined release candidate in an isolated environment.
- **Proof** — Version, images, schema and evidence agree. Failure at any transition leaves a known state. No writer resumes without confirmed safety. Repeat affected checks after any code change.

### F94 · नई तुलना और शेष जोखिम

- [ ] Rescore all 11 categories with the baseline, same weights, evidence references and limitations. Reconcile every old finding and T01–T64 disposition. Separate pending product work from defects.
- **Proof** — Record evidence for each result. A review is recorded only when Rajan asks for one. Document regressions, residual risks, owner, review date and next action. Do not award a point merely for completing an ID.

### F95 · Owner decision और अगला To-Do

- [ ] Present separate technical and operational verdicts, support ownership, rollback plan and an explicit decision on any pilot. Return remaining approved product requirements to the next queue.
- **Proof** — Record HOLD or accepted scope, exact revision, post-merge checks and sign-off. No silent carryover, automatic production launch, automatic feature work or claim of zero defects.

**Exit** — A reviewer can reproduce the candidate proof. Report technical readiness and operational readiness separately. Production requires an explicit owner decision.

## Acceptance details to preserve

- Identity codes, when creating organisation records: 5–30 characters for Business Category, Business Sub-Category and Type of Business. Exactly 4 for other organisation levels including Company, Branch, Head Office and Location. Reject duplicates at the approved scope before save and enforce again in the database. Lock identity after creation. Preserve historical values and voucher references. Do not impose this length on unrelated identifiers.
- Retain setup without a head office, explicit conversion, one primary type per company and G1–G7. Business entry needs a valid mapping. An empty mapping does not infer a type. One business branch can use multiple approved functions. Different activities such as Palamu Fertilizer and Palamu Cement use separate branches. Verify any explicit All rule against G5 before rollout.
- Shared definitions do not belong to a company, branch, business category or FY. Company-specific terms, postings and stock stay local. A user still needs the correct group and rights. One group party may serve more than one company; accounts, terms, visibility and balances stay with each company. Do not net or merge them automatically. This decision is not an implemented master. Preserve common and branch bank options and optional, traceable HO expense attribution.
- Master and Voucher **View Lists only** default to Current Quarter. Keep Current Month, Previous Month, Current Quarter, Previous Quarter, 1st Quarter, 2nd Quarter, 3rd Quarter, 4th Quarter, Current Year, Previous Year, Custom Date Range and All Dates. Current Year and Previous Year on every Universal Master list use the group year 1 April–31 March in IST, with zero, one or many companies selected, and only as a list filter. All Dates removes only date filtering. Keep row limits and access independent. India time, DD/MM/YYYY and 24-hour time with seconds. Bill and report dates through today. Future due, delivery and planning dates are valid.
- The capacity fixture targets 100 companies, 500 branches, 500 registered users and 100 concurrent users. A short profile/permission read test is not a mixed transaction benchmark. Test one host first. Avoid speculative infrastructure. Devices, recovery time and recovery point are owner targets, not delivered guarantees.

## Earlier findings and new owners

| Concern | Primary IDs | Exit evidence |
|---|---|---|
| D1 and D4 | F44, F45 | Unicode and repeated submission tests |
| D2 and D3 | F42, F43, F72 | Allowed future document lengths, no historical rewrites |
| G1 | F46, F49, F54, F55 | Mixed-scope and revocation evidence |
| G2, G3 and G5 | F48, F51 | Readiness and activity isolation |
| G4 | F50, F74 | Read and reporting proof |
| G6 | F52, F53 | Both menu paths and role separation |
| G6a and G6b | F67–F69 | Bank access and exact cost reconciliation |
| G7 | F47, F65 | Independent locations and reversible mapping |
| F02 and F28 | R11, F87 | Real owner and environment records |
| F30–F35 and INFRA-01 | R03–R12, F86–F95 | Combined tests now and revalidation on the later final build |
| Historical PR audit | F36, F45, F85 | Recheck affected behaviour on current code. Retain missing or cancelled historical runs honestly. |
| Requirements review T01–T64 | F56 and links below | Owner dispositions and explicit product queue for deferred work |

## Requirement routing

Before F56, verify a GitHub link and revision for the approved redacted requirements register and Master Register.
The routing table contains identifiers only. If source rows are unavailable, report F56 BLOCKED. Do not infer the
original Excel text, request PC access or publish a raw workbook.

Each T reference is routed once to a primary review or design checkpoint. It is neither an extra implementation order nor a claim that the related product feature exists. Keep approved, pending and deferred items in the original register. No deletion without a recorded owner decision.

| Review checkpoint | Source requirements |
|---|---|
| R01 | T01 |
| R11 | T02 |
| R12 | T14 |
| F40 | T64 |
| F41 | T62 |
| F42 | T15 |
| F43 | T16, T61 |
| F44 | T17, T18 |
| F47 | T53 |
| F49 | T03 |
| F53 | T57 |
| F54 | T05, T06, T07, T08 |
| F56 | T24 |
| F57 | T04, T19 |
| F58 | T20 |
| F59 | T21, T37, T38 |
| F60 | T09, T10, T11, T22, T23, T34 |
| F61 | T25, T26, T27, T30, T31, T32 |
| F62 | T40, T54 |
| F63 | T39, T44, T45, T46, T47, T55 |
| F64 | T41, T42, T43, T48, T49, T50, T51 |
| F65 | T56 |
| F70 | T58, T59, T60 |
| F72 | T63 |
| F80 | T28, T29, T33, T35 |
| F81 | T36 |
| F92 | T12, T13, T52 |

## Handoff to retain with every batch

- Batch, ID and state (QUEUED / ACTIVE / VERIFIED / REVIEW / BLOCKED / DONE / PENDING where expressly allowed)
- Current developer, active reviewer, optional opinions requested by Rajan, branch, base SHA, last pushed full SHA, PR and UTC timestamp
- Changes and exact test evidence, failed controls, skipped cases and limits
- Owner choices, outstanding risks, follow-up owner and trigger, rollback or recovery steps
- Next unfinished action, dependent IDs to recheck, previous writer stopped and remote tip confirmed
- Reviewer verdict and exact SHA, owner decision, merged SHA, post-merge run, owner pull status and final state

## Stop rule

No automatic deployment, production access or new business module work. Preserve the next queue as a proposal until adopted. Any incomplete assurance stays visible. Re-run the affected checks if the candidate changes.
