# F95 · Owner decision pack

Prepared 25 December 2026 on main `28e64e9434b853dd97df15a2717172f3f0f139a0`. This pack does **not** record HOLD or accepted scope. F95 stays open until Rajan writes that decision. No production launch, no automatic feature work, no claim of zero defects.

F94 evidence: `docs/B12_F94_RESCORE.md`.

## Technical verdict

Foundation F46–F93 is on main through #85. Later LIST-02 (#86) and LIST-03 (#87) are also on main. CI on `28e64e9` succeeded, including required Backend and Frontend.

Technical readiness for further foundation close-out is **not complete**:

- F94 numeric rescore cannot run: 11-category baseline, scores and weights are missing.
- T01–T64 source rows are missing. F56 stays deferred.
- INFRA-01 on this tip was still running when the pack was written.
- F02 remains VERIFIED, not DONE.
- Scope flags stay off. G1–G4 default behaviour still differs from the locked target policy.

This is not a production technical accept.

## Operational verdict

Operational readiness is **not ready**:

- F28 stays PENDING. Unverified F28 holds production.
- Production stays on hold. Deploy is skipped.
- Real staging and HTTPS are later. Cloud synthetic rehearsal was the approved B12 substitute.
- RTO 2 hours and RPO 15 minutes are targets, not measured production results.
- F33 device matrix was not re-run on real phones.

## Support ownership

Rajan owns repository, CI, merges, business data, users, roles, approvals, staging and production. Support contacts and incident custody for a live pilot are not newly approved in this pack.

## Rollback plan

- No production deploy from this pack.
- If a later merge of the F94–F95 docs must be undone, revert that merge on a new PR. Do not rewrite main.
- Database migrations `00071`–`00076` are already on main from earlier PRs. Their down paths stay as recorded in those PRs. This pack adds no migration.
- Scope flags stay off. Turning them on is a separate owner action with a return drill (`docs/B08_F55_ROLLOUT.md`).

## Pilot

No pilot is approved here. A pilot needs Rajan's explicit decision on scope, environment, data and rollback authority.

## Remaining approved product queue

Return to the next queue, without starting it here:

- F56 when the T01–T64 register exists
- F63–F65 after a MASTER-07 decision other than keep
- F78 full module contracts
- F28 HTTPS staging
- Industry modules and future operational views
- Scope-flag activation
- Production launch, only after an explicit owner decision

## Decision needed from Rajan

Write one of:

1. **HOLD** — keep production blocked; name the remaining gates.
2. **Accepted scope** — name the exact revision, what is accepted, and what stays out.

Until that writing exists, F95 is not recorded.
