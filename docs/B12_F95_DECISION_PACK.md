# F95 · Owner decision pack

Prepared 25 December 2026 on main `28e64e9434b853dd97df15a2717172f3f0f139a0`. Rajan recorded **HOLD** the same day in this chat. Production stays blocked. No automatic launch, no automatic feature work, no claim of zero defects.

F94 evidence: `docs/B12_F94_RESCORE.md`.

## Technical verdict

Foundation F46–F93 is on main through #85. Later LIST-02 (#86) and LIST-03 (#87) are also on main.

Post-merge checks on `28e64e9`:

- [CI 51771858348](https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/51771858348) success, including required Backend and Frontend
- [INFRA-01 51771858417](https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/51771858417) success

Technical readiness for further foundation close-out is **not complete**:

- F94 numeric rescore cannot run: 11-category baseline, scores and weights are missing.
- T01–T64 source rows are missing. F56 stays deferred.
- F02 remains VERIFIED, not DONE.
- Scope flags stay off. G1–G4 default behaviour still differs from the locked target policy.

This is not a production technical accept.

## Operational verdict

Operational readiness is **not ready**:

- F28 stays PENDING. Unverified F28 holds production.
- Production stays on HOLD.
- [Deploy 51779353182](https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/51779353182) ran after INFRA-01 and failed: SSH to the server timed out. This HOLD does not treat that run as a successful release.
- Real staging and HTTPS are later. Cloud synthetic rehearsal was the approved B12 substitute.
- RTO 2 hours and RPO 15 minutes are targets, not measured production results.
- F33 device matrix was not re-run on real phones.

## Support ownership

Rajan owns repository, CI, merges, business data, users, roles, approvals, staging and production. Support contacts and incident custody for a live pilot are not newly approved in this pack.

## Rollback plan

- HOLD keeps production blocked. No new deploy from this pack.
- If a later merge of the F94–F95 docs must be undone, revert that merge on a new PR. Do not rewrite main.
- Database migrations `00071`–`00076` are already on main from earlier PRs. Their down paths stay as recorded in those PRs. This pack adds no migration.
- Scope flags stay off. Turning them on is a separate owner action with a return drill (`docs/B08_F55_ROLLOUT.md`).

## Pilot

No pilot is approved. HOLD keeps any pilot closed.

## Remaining approved product queue

Return to the next queue, without starting it here:

- F56 when the T01–T64 register exists
- F63–F65 after a MASTER-07 decision other than keep
- F78 full module contracts
- F28 HTTPS staging
- Industry modules and future operational views
- Scope-flag activation
- Production launch, only after a later explicit owner decision

## Owner decision

| Field | Record |
|---|---|
| Decision | **HOLD** |
| Who | Rajan |
| When | 25 December 2026, this chat: `hold` |
| Exact revision | `28e64e9434b853dd97df15a2717172f3f0f139a0` |
| Post-merge checks | CI 51771858348 success. INFRA-01 51771858417 success. Deploy 51779353182 failure (SSH timeout). |
| Remaining gates | F28 PENDING; F94 unscored; F56 deferred; F02 not DONE; scope flags off; F63–F65 unbuilt; real staging and HTTPS later; production deploy not successful on this tip. |
| Sign-off | HOLD. Release stays blocked. |

F95 HOLD is recorded on this local draft. It becomes DONE only after this record is merged and post-merge main checks pass.
