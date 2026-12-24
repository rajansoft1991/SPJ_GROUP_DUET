# SPJ_GROUP_DUET foundation work guide

**Approved revision:** the version on main. F01 ([PR #36](https://github.com/rajansoft1991/SPJ_GROUP_DUET/pull/36)) set up this guide, amendment F01-A ([PR #37](https://github.com/rajansoft1991/SPJ_GROUP_DUET/pull/37)) grouped F02 to F35 into six sequential batches, B01 to B06, and amendment F01-B ([PR #39](https://github.com/rajansoft1991/SPJ_GROUP_DUET/pull/39)) simplifies the collaboration workflow. Every batch, step, proof and dependency stays as it was, in the same order.
Scope covers architecture, technology, department structure and security. This queue ends at foundation readiness. Product features, industry workflows, accounting rules, document redesign, form counts and production cutover need a later plan.

## Start here every time

**F00 evidence.** Rajan confirmed the merge of [PR #34](https://github.com/rajansoft1991/SPJ_GROUP_DUET/pull/34). Codex independently reviewed `104255a8707c133cb8425f34ccee5718e93af451` and verified the [merged commit](https://github.com/rajansoft1991/SPJ_GROUP_DUET/commit/97da5ee59b8c686980ed49f3f8f78f39626ada61) on 16 December 2026. The merged tree matched the reviewed tree. [Main CI](https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/49831518397) passed, as did 73 targeted post-merge tests. Desktop and mobile checks with synthetic responses retained draft fields and the current page. The short search label and a small mobile width discrepancy remain observations. This record is historical evidence. Verify current GitHub state on each assignment. Never reset to a recorded SHA.

**Transition to F01.** [PR #35](https://github.com/rajansoft1991/SPJ_GROUP_DUET/pull/35) is the pre-existing MASTER-02 assignment. Its separate review does not authorise other master work. Before starting F01 verify that Rajan has finished that assignment or explicitly put it on hold. Never run both assignments together. Checked when F01 started on 16 December 2026: Rajan merged PR #35 at [`b2794c220c5ceafa3d7352c7233e8fe26a150e75`](https://github.com/rajansoft1991/SPJ_GROUP_DUET/commit/b2794c220c5ceafa3d7352c7233e8fe26a150e75), its tree is identical to the reviewed head `1e6a928c7ea985b8a8113081ad558af410a8d9e0`, and [main CI](https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/49849618757) passed. This is historical evidence too. F01 is Step 00-C, a documentation-only setup. After setup, the open batch PR and its handoff file identify the current batch and ID. New master and industry builds stay outside F00–F35. Rajan separately authorised [UM-01](UM-01.md) for parallel draft development on 23 December 2026. Only those five definitions are released for work. The wider master programme, conversion and industry features stay on hold.

Use [CLAUDE.md](../CLAUDE.md), [the locked architecture](ARCHITECTURE.md) and [the operational view rules](OPERATIONAL_VIEWS.md). Read applicable directory instructions, including [the frontend instructions](../frontend/AGENTS.md). Read [root AGENTS.md](../AGENTS.md), [the continuity procedure](CONTINUITY.md) and the batch handoff file ([template](HANDOFF.md)) before changes. If this plan differs from an approved decision, preserve the decision, identify the discrepancy and obtain an owner ruling. Avoid duplicating policy in multiple files.

### Non-negotiable boundaries

1. Keep the six levels in order. Group of Companies → Business Category → Business Sub-Category → Type of Business → Company → Branch / Location. Preserve G1–G7, G6a/b, optional Head Office, the one-active-HO rule and operational views 04, 05 and 07. A department, login, role, module, view or financial year cannot become a seventh level.
2. Keep the current modular application and shared Go API, PostgreSQL store and Next.js client. Separate responsibilities through interfaces, ownership, tests and traceable decisions. Require a measured need before adding infrastructure, splitting services, introducing a generic configuration engine or implementing offline writes.
3. Keep shared definitions within one authorised group, independent of company selection and financial year. Protect organisation-owned and private operational data. Access never follows from a menu, a department name, a primary type, a module toggle or a shared address.
4. Keep this work synthetic and reversible. No production access, live migrations, data cleanup, real account changes, credential sharing or deployment under a planning task. Use isolated fixtures for tests. The owner must approve any future live change separately.
5. Treat an evidence gap as unverified. If a control already exists, demonstrate it and document the result instead of replacing it. Stay inside the current batch's scope; a choice outside it needs Rajan's decision.

## One task at a time

**Work in order within this foundation queue.** Cursor and Duet both develop, each on a separate branch and PR. Cursor implements the foundation assignment. Separately assigned business work on `duet` proceeds under [parallel work](CONTINUITY.md#parallel-work). Review is not mandatory. Missing review does not stop the next authorised item or merge. A gap, error, or unmerged PR does not stop the next assigned task; fix the open PR and continue the next task on a separate branch. CODEX-1 and CODEX-2 do not code. They may review, document, plan or assign the next approved task when Rajan asks. Rajan alone merges. Required checks must pass. See the [four agent roles](CONTINUITY.md#four-agent-roles) and the [handover rules](CONTINUITY.md#interruption-and-handover). Historical F01 and F03 records describe the original process.

**States.** Inside a batch an ID whose proof has passed is VERIFIED, awaiting Rajan's merge decision. VERIFIED is not DONE; an ID becomes DONE after Rajan's merge and successful post-merge verification under the Definition of DONE below. An ID that Rajan defers with a recorded accepted risk is PENDING: it is neither VERIFIED nor DONE, never reported as either, and does not block the next ID, the batch review, the merge or the next batch. A PENDING ID is excluded from every PASS or FAIL verdict and stays PENDING until its proof actually passes. F02 is VERIFIED on the [protection record](CONTINUITY.md#f02-branch-protection-verified-awaiting-merge-of-this-record), awaiting merge of that record. F28 is PENDING. See the [F28 deferral](CONTINUITY.md#f28-staging-deferral). Production remains on hold until the approved staging proof passes. A failed review returns the failed IDs, and any later IDs that depend on them, to the developer on the same branch for re-verification. A split item may use sequential suffixes such as F18a and F18b; the parent stays open until every agreed part passes.

**Batches.** Each batch has its own draft PR to `main`. New implementation uses the assigned persistent
[cloud branch](CONTINUITY.md#cloud-branches), `cursor` or `duet`. No work on Rajan's computer.
B01–B06 keep their [ordered queue](#ordered-queue). The [Pre-B07 groups](CONTINUITY.md#pre-b07-queue) #48–#54
are merged on main `11e76a66cd4f79894189e5a599b2f0f69441aa34` with migrations `00054`–`00059`. They do not open
a foundation batch, complete a foundation ID or change any proof. Do not duplicate that backlog. UM-01 does not open B07–B12 or pass any of their IDs.
Follow the [merge sequence](CONTINUITY.md#merge) before reusing a branch. The developer works through the IDs one at a time, in order, and moves to the next ID without a new prompt once the preceding ID's proof has passed. Where a gate below needs an owner decision, the developer asks Rajan once, records the answer and continues; a decision already recorded does not stop it again. The permanent restrictions below are never done by an agent. Within B01–B06, an unmerged batch PR, a gap, or an error does not stop the next assigned batch. Start that next batch on a separate branch. Failed or pending post-merge main CI blocks the next merge. It does not stop branch work. B07 still needs F35 acceptance and separate owner adoption.

**Definition of DONE.** Every ID requires the stated proof, green CI, Rajan's merge of the PR, and a check that merged main carries those changes and its post-merge CI is green. A review PASS is required only when Rajan asked for that review. The writer may give that PASS on the writer's own PR when Rajan asked the writer to review it. For policy, access settings or evidence-only steps, record the decision or observed control, the date and the evidence in the batch handoff, without manufacturing an empty code change. A new commit voids an earlier PASS until that review is repeated, and only when Rajan asked for review. For any prerequisite already complete, apply this same proof instead of silently skipping it.

After verifying the merged commit and its main CI, provide Rajan with the [owner pull checklist](CONTINUITY.md#owner-pull). Track the PC update separately from GitHub DONE. Only Rajan updates his PC.

These rules coordinate people and agents. Technical branch controls and access checks require separate verification. Git history does not back up a database.

## Ordered queue

Each row depends on the preceding row. F00 has no predecessor. Between batches, the next assigned batch may start on a separate branch before the preceding batch is merged. A gap or error on the earlier PR does not stop that start. The earlier PR stays open for its fixes. Inside a batch the next ID may start once the preceding ID is VERIFIED, awaiting Rajan's merge decision, DONE or PENDING with an accepted risk, unless a gate below is still unmet. Every batch also keeps the permanent restrictions: no live data change, deployment, credential change or repository setting by an agent. The suggested lead is a responsibility, not an agent assignment. Inspect before changing. Deliver the smallest change that meets the proof.

| Batch | Steps | Total | Work |
|---|---|---|---|
| B01 | F02–F06 | 5 | GitHub protection, handover drill, technical baseline, tools and environments |
| B02 | F07–F11 | 5 | Integration checks, backup, migration, database roles and readiness |
| B03 | F12–F17 | 6 | Module boundaries, APIs, organisation integrity and shared masters |
| B04 | F18–F23 | 6 | Departments, responsibilities, module design and business access rules |
| B05 | F24–F29 | 6 | Access enforcement, sessions, audit, browser and data handling |
| B06 | F30–F35 | 6 | Release controls, diagnostics, performance, accessibility and final review |

### Closed before the batches: F00 and F01

| ID | Scoped work | Proof required to close |
|---|---|---|
| F00 | Independently review the current PR #34 correction before requesting more work. Keep navigation and register corrections separate from any new master build. | Verify actual scope labels, one active menu item including query-based routes, stable section identity after reordering, and accurate register evidence and HO permissions. Verify switching keeps unsaved state on desktop and mobile. Record reviewed and merged SHA. |
| F01 | Step 00-C. Establish one set of instructions and handoff fields for all three agents. Link this guide and register its approved version. | Show one task assignment and a simulated takeover in both directions. Cover missing assignment, interrupted work before and after push, an outdated returning writer and independent review. Mark simulations explicitly. |

### B01 · F02–F06 · 5 steps · GitHub protection, handover drill, technical baseline, tools and environments

Gates: F02 is VERIFIED on the [protection record](CONTINUITY.md#f02-branch-protection-verified-awaiting-merge-of-this-record), awaiting merge of that record. It does not block F03 to F06. Repository settings change only through Rajan; agents read and record them. F03 runs only in the owner-approved disposable workspace with three sessions, which may run one after another; no two Codex logins are needed at the same time. F04's deployment size, device mix and recovery targets come from Rajan. No live data, deployment, credentials or repository settings.

| ID | Scoped work | Proof required to close |
|---|---|---|
| F02 | Owner verifies repository rights and protects main. Separate human merge approval from agent review. | Check effective rules for PR-only updates, required checks, stale approvals, force pushes, deletion and bypass. Confirm the owner still has a valid merge path. If only one GitHub identity exists, document the real limit and resolve it before claiming independent enforced approvals. |
| F03 | Run one non-production handover drill in an approved disposable workspace with a harmless text change. | First writer pushes A, second starts from A on a fresh branch and pushes B, third independently verifies B. Simulate a late A update and no checkpoint. Returning first writer recognises supersession. Verify each session can actually read the common record. |
| F04 | Record the approved technical baseline and information owners. Map trust boundaries from browser and gateway through API, DB, files, workers and diagnostics. | Record runtime versions, environment owners, data classes, current permissions, dependencies, unknowns, intended deployment size, expected device mix and approved recovery targets. Use no secret values. |
| F05 | Define one supported local, CI and container toolchain. Check Go module and npm lock integrity, dev dependencies, startup prerequisites, hostname and port agreement. | Fresh isolated setup installs, types, tests and builds on supported Node and Go versions. Missing PostgreSQL produces an actionable preflight message. A busy port leaves unrelated applications untouched. Repeat start and stop safely. |
| F06 | Separate development, test, staging and production settings and secret ownership. Inventory runtime and recovery secrets without exposing them. | Demonstrate independent synthetic environments. Production profile rejects missing or incompatible required settings, development seed and unsafe defaults. Show key rotation and recovery responsibilities using dummy material. |

### B02 · F07–F11 · 5 steps · Integration checks, backup, migration, database roles and readiness

Gates: F08 proves recovery before F09 changes how migrations run. F08 measures against the owner's recovery targets and carried-forward requirements in the [technical baseline](TECHNICAL_BASELINE.md#owner-targets). F10's credential split is designed and tested on throwaway databases; changing live credentials needs separate owner approval.

| ID | Scoped work | Proof required to close |
|---|---|---|
| F07 | Create a disposable PostgreSQL integration baseline and minimal automated release checks. | Test clean schema setup, existing HO safeguards, frontend verification, scoped API smoke test, and previous-version compatibility on a throwaway DB. Failed tests prevent promotion. Explicitly record skipped suites. |
| F08 | Prove existing backup and recovery before structural changes. Define retention, encryption, separate storage, verification and recovery ownership. | Restore a synthetic backup to a separate DB. Compare schema revision, row counts, references, permissions and audit continuity. Measure recovery time and data loss against owner targets. Prove handling of unreadable backup and failure without replacing the source. |
| F09 | Separate schema migration and historical backfill from normal service runtime. Define controlled release and recovery paths. | Test previous release upgrade, two starters, interrupted work, immutable migration history and two restarts. Prove no duplicate backfill or silent schema change during ordinary startup. Include a tested recovery path for incompatible upgrades. |
| F10 | Separate migration, ordinary application and maintenance database credentials with minimum required powers. Preserve existing transaction-local scope. | Verify each role on clean setup and upgrade. Ordinary app cannot change schema, administer roles or perform unrestricted restoration. Confirm startup, scoped reads/writes, privileged maintenance and rollback through their intended paths. |
| F11 | Separate process liveness from DB and schema readiness. Document startup failure handling, compatible versions and traffic admission. | Healthy process with unavailable DB or mismatched schema stays unready. A correctly upgraded service becomes ready through direct and proxied checks. Diagnostics identify the failing layer without disclosing configuration. |

### B03 · F12–F17 · 6 steps · Module boundaries, APIs, organisation integrity and shared masters

Gates: F14 (G7 design) is approved by Rajan before F15 rehearses it. Live G7 conversion is outside the batch. Organisation rules keep the six levels, optional Head Office and one active HO at most.

| ID | Scoped work | Proof required to close |
|---|---|---|
| F12 | Assign each API package, table family and client area one accountable owner. Define shared interfaces, dependency direction and authorised cross-module reads. | Publish a dependency diagram and allowed edges. Verify at least one dependency check. Keep shared services reusable, prevent circular dependencies and require review of writes across ownership boundaries. |
| F13 | Introduce a versioned API contract and client compatibility test starting with identity, context, permissions and department metadata. | Check path, verb, input validation, payload, pagination, errors, permission expectations and backward compatibility against registered routes. Inventory remaining scoped routes and close uncovered foundation routes in sequential substeps. |
| F14 | G7 design only. Map company-owned Level 6 identity and dependencies before changing storage. | Use two companies at one address, two branches of one company and an inactive link. Define code uniqueness, unchanged branch IDs, reference mapping, audit, owner review and reversal. No name-based merges. |
| F15 | Rehearse G7 separation in isolation and verify the approved implementation against synthetic fixtures. | Change one company's address, code, status and access independently. Show other company unchanged. Preserve branch IDs, historical links, closed state, optional HO and one active HO maximum. Reconcile counts and demonstrate rollback. Live conversion is outside this task. |
| F16 | Strengthen organisation integrity and lifecycle rules. Cover company/type membership, exactly one valid primary, inactive references and safe change errors. | Creation, replacement, concurrent change, deactivation and failed update leave one valid primary for every required company. Reject invalid parent links, preserve referenced history and explain blocked edits. |
| F17 | Define ownership for group-wide definitions and company or branch facts. Keep financial year out of shared master identity. | Prove a synthetic definition across two firms, two years and a new branch, plus isolation from another group. Demonstrate independent local settings and restricted editing. No catalogue or specialist implementation. |

### B04 · F18–F23 · 6 steps · Departments, responsibilities, module design and business access rules

Gates: F18 and F20 need Rajan's decision, recorded in the handoff. F22 plans conversion of existing grants for review; it never rewrites them. F23 changes no live flag.

| ID | Scoped work | Proof required to close |
|---|---|---|
| F18 | Define Department, Designation, employee membership, reporting line, company placement, branch assignment, business type and security role separately. | Owner approves a glossary and a diagram. Show same department label in two firms, a central team, a branch team, a transfer and an admin-only HO. No seventh level, implicit reporting access or compulsory HO. |
| F19 | Decide reusable department and designation definitions versus local assignment. Define stable IDs, validity dates, status, ownership and change history. | Demonstrate a rename, inactive reference, ambiguous old text, department-specific designation and transfer with historical attribution retained. Reject cross-group links. Keep unconfirmed mappings in review. No bulk data rewrite. |
| F20 | Define the department and module responsibility matrix below. Assign business owner, approver and data steward for each area. | Resolve conflicting responsibilities, temporary delegation, substitute expiry, employee exit, central review and escalation. Identify broad access that needs individual approval. Owner signs the completed matrix. |
| F21 | G6 architecture only. Separate module enablement, business applicability, allowed resources, visible navigation and user permission. | Same account and scope give the same rights in both menu styles, search and views 04/05/07. Module disabled or missing authorisation blocks the action server-side. A department change alone grants nothing. |
| F22 | G1 access model. Keep role, grant scope, company, eligible branches, business selection, exceptions and expiry associated. Plan conversion of existing assignments explicitly. | Review synthetic same-type companies A and B and branches X and Y. A Type grant for A/X cannot grant B/Y. A branch-specific exception stays local. Deny, expiry and delegation limits work. Unclear old grants require review. |
| F23 | G2–G5 readiness and reporting boundaries. Verify entry restrictions and separately authorised read/report access in each supported scope mode. | Empty mapping permits setup but no covered business action when enforced. No silent Primary substitution there. A separate read grant cannot write. Show impact of both settings and a safe rollout plan. No live flag change. |

### B05 · F24–F29 · 6 steps · Access enforcement, sessions, audit, browser and data handling

Gates: Sensitive access changes and the MFA, audit-retention and incident policies need owner approval before they are enforced. F28 tests the deployed topology in staging only. Its staging deferral allows F29 and, after B05 review, merge and green main CI, B06 development. F28 still requires separate staging proof before production.

| ID | Scoped work | Proof required to close |
|---|---|---|
| F24 | Apply a common access matrix to backend, data access and user-facing surfaces. Validate each sensitive resource family in sequence. | Direct requests, details, lists, search, totals, exports, print, attachments, dashboards and background jobs obey their own action and data scope. Prove group, company, branch, type and own-record boundaries including missing context. |
| F25 | Validate sign-in, administrator MFA policy, recovery, session renewal, revocation, inactivity and shared-device logout. | With synthetic identities, prove privileged setup is required where approved, recovery is audited and prior sessions lose access under the documented policy. Test two tabs and user changes on the same device. |
| F26 | Verify authorisation changes and caching across running instances. Include stale session, revoked access, disabled user and expiry. | Demonstrate the approved revocation interval on each supported topology, including after restart. Test the second instance before approving multi-instance operation. Record single-instance limits if that is the only approved deployment. |
| F27 | Define mandatory audit events and failure handling for role changes, scope changes, sensitive reads, exports, administrative actions and recovery. | Trace actor, time, scope, result and correlation ID from request to redacted evidence. Verify tamper restrictions, retention and a missed-event alert. Demonstrate the approved response to an audit-store failure on sensitive changes. |
| F28 | Verify browser, API and network boundaries. Review trusted ingress, HTTPS, cookies, request origin, response headers and cache controls. | Test the deployed topology in staging. Validate approved browser and gateway paths. Unauthorised or malformed requests leave no unintended state. Sensitive content is absent after logout. |
| F29 | Review file, import, export, email, log and backup data handling as separate data flows. | Prove permitted types and sizes, controlled storage, per-request download rights, redaction, expiry and restricted recovery access using harmless fixtures. Verify exported fields respect the user's data permissions. |

### B06 · F30–F35 · 6 steps · Release controls, diagnostics, performance, accessibility and final review

Gates: F32, F33 and F34 use the owner-approved targets and carried-forward requirements in the [technical baseline](TECHNICAL_BASELINE.md#owner-targets). B06 stays one PR. It is merged once F30 to F34 are VERIFIED and required checks pass. Review happens only if Rajan asks. Merged main and its post-merge CI are checked. Then the developer waits for Rajan's instruction for F35. F35 is an evidence-only review of the merged revision; the reviewer records the F35 verdict on the same B06 PR, naming the merged main SHA and listing every PENDING ID with its risk. At that point every earlier ID is DONE or PENDING with an accepted risk. Rajan's written decision to accept or hold the foundation closes F35. There is no separate F35 PR. F35 starts no further work. The [proposed B07–B12 queue](NEXT_BATCHES.md) needs separate owner adoption after F35 acceptance. Rajan alone decides any release.

| ID | Scoped work | Proof required to close |
|---|---|---|
| F30 | Secure the build and release chain. Review dependency policy, checksums, CI token rights, action pinning, secrets detection, inventory and artifact provenance. | Review a clean build and a deliberately failed policy check in isolation. Trace a release to its commit, dependency lock and checksum. Every accepted exception needs an owner and expiry. |
| F31 | Establish support diagnostics and incident ownership. Include failed sign-in, access denials, app errors, slow requests, DB pool, backup failures and readiness. | A synthetic incident can be traced by request ID across layers. Alert reaches the designated test receiver. Provide a redacted support bundle, escalation, containment and recovery steps. |
| F32 | Test reliability and capacity before adding infrastructure. Use owner-approved concurrency and data-volume targets. | Record p50 and p95 response times, error rate, DB use, resource limits and recovery after disruption. Confirm bounded retries, no duplicated sensitive changes and no wrong-context results. Optimise only measured bottlenecks. |
| F33 | Confirm platform parity and accessibility on representative desktop, tablet and phone sessions. | Evidence from real browsers covers keyboard, focus, zoom, screen widths, touch, network interruption, unsaved state and safe user switching. Label simulated widths separately. No new product features. |
| F34 | Run a combined release rehearsal on the final candidate with synthetic data. Repeat recovery after privilege, ownership and schema changes. | Verify fresh install, upgrade, access matrix, handover, readiness, failure recovery and rollback together. Reconcile references, access and audit. Record recovery metrics, deployed revision and signed exceptions. |
| F35 | Foundation review if Rajan asks, or no review, and the owner decision. | Check all preceding close records and unresolved risks, including earlier passes invalidated by later changes. Close material gaps first. Review happens only if Rajan asks; the writer may do that review. Rajan's written decision accepts or holds the foundation and closes F35. Stop here. No automatic business work or production release. |

## Department responsibility worksheet for F18–F24

These rows describe responsibilities to classify. They do not create departments, menu pages, software modules, new business types or permissions. Confirm the actual teams and combine roles where appropriate without silently combining incompatible authorisations.

| Responsibility area | Boundary to document | Evidence to require |
|---|---|---|
| Group administration | Group setup, shared definitions and oversight | No implied unrestricted operational access across companies |
| Company and branch administration | Local organisation, location custody and staff placement | Same address never synchronises another company's edits |
| HR and payroll | Employee records, reporting lines and separately restricted payroll | HR assignment does not reveal compensation by default |
| Master data stewardship | Creation, edit, retirement and duplicate review of group definitions | Local consumer can use approved references without acquiring global edit rights |
| Sales and customer service | Customer-facing resources and approved read scope | Branch-specific, own-record and supervisory visibility are distinct |
| Procurement | Supplier data and authorised procurement access | Supplier data access does not confer payment authority |
| Inventory and stores | Branch locations, stock access and sensitive cost visibility | Store staff do not inherit cost visibility or other sites via a label |
| Production and operations | Site teams and restricted operational configuration | Company enablement and actual operator rights are checked separately |
| Counter and field teams | Device, shift, session and working branch | Shared-device sign-out clears the prior user's context |
| Finance and treasury | Company vs branch accounts, operation versus oversight | A shared account confers no automatic right to use it. No cross-company rights |
| Compliance, reporting and audit | Independent inspection, export and sensitive fields | Report access does not grant editing or unrestricted export |
| IT, identity and recovery | Account administration, deployment, backup and emergency access | Privileged actions are attributable, independently reviewed and time-bounded |

For every team record a named owner, responsible department ID, company placement, allowed branches, applicable business context, job designation, resource, allowed action, grant source, effective dates, reviewer, disallowed combinations, evidence and revocation procedure. A shared template may be reused. Actual appointments and entitlements remain scoped.

### Decisions to obtain only when relevant

- F02 is VERIFIED on the [protection record](CONTINUITY.md#f02-branch-protection-verified-awaiting-merge-of-this-record), awaiting merge of that record. One GitHub identity remains, so independent approvals are not enforced. F03–F04. Establish the actual deployment topology, peak load, recovery time and acceptable data loss. Do not treat AI labels as independent GitHub identities.
- F14–F16. Confirm location code uniqueness and treatment of historical rows while preserving independent ownership and existing IDs.
- F18–F21. Confirm who owns common department definitions, which assignments can span teams, how central staff are placed and whether a head office also operates. Never convert the first branch to HO by default.
- F22–F24. Keep same-business Retail and Wholesale coexistence as an open G5 decision until approved. Do not enforce a blanket one-Type-per-Branch rule. A company without HO remains valid. G6a handling without HO is a separate future policy decision.
- F25–F34. Record sensitive-role MFA, emergency access, audit-retention and incident-response expectations. Use approved targets, never invented service guarantees.

## Evidence, handoff and resumption

Keep evidence for each ID in the batch handoff file ([template](HANDOFF.md)) and the PR description, as set out in the [continuity procedure](CONTINUITY.md). Avoid confidential data.

**Fresh-agent instruction.** Read this guide, the [continuity procedure](CONTINUITY.md) and the open batch PR with its handoff. Confirm role and remote SHA. The developer continues the current ID. The active Codex may assign the next eligible task without bypassing a gate. A replacement reviewer resumes the unfinished checks on the same SHA. Record one verdict for the latest head covering each non-PENDING ID. Never start work outside the approved queue.

### Technical anchors

These are starting points for review. Recheck current paths and behaviour at the current revision.

- Governance and controls — [CI](../.github/workflows/ci.yml), [architecture limitations and owner decisions](ARCHITECTURE.md), [operational scope review](../scripts/operational-scope-review.sql).
- Build and hosting — [Go module](../backend/go.mod), [web manifest](../frontend/package.json), [API startup](../backend/cmd/api/main.go), [database transactions](../backend/internal/db/db.go), [deployment](../deploy/docker-compose.yml), [backup service](../deploy/backup.sh).
- Organisation and teams — [membership](../backend/internal/db/migrations/00002_organisation.sql), [location handling](../backend/internal/admin/locations.go), [HO rule](../backend/internal/db/migrations/00038_one_head_office.sql), [employee schema](../backend/internal/db/migrations/00015_hr_payroll.sql), [role model](../backend/internal/db/migrations/00003_access.sql).
- Access and assurance — [company scope](../backend/internal/authz/http.go), [grants](../backend/internal/authz/engine.go), [scope eligibility](../backend/internal/opscope/opscope.go), [security settings](../backend/internal/config/config.go), [request handling](../backend/internal/httpx/httpx.go), [audit writer](../backend/internal/audit/audit.go).
- Reference standards for review only — [GitHub branch rules](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches), [PostgreSQL row security](https://www.postgresql.org/docs/17/ddl-rowsecurity.html), [OWASP authorisation](https://cheatsheetseries.owasp.org/cheatsheets/Authorization_Cheat_Sheet.html), [OWASP ASVS](https://owasp.org/www-project-application-security-verification-standard/), [NIST SSDF](https://csrc.nist.gov/pubs/sp/800/218/final). This plan does not claim certification.
