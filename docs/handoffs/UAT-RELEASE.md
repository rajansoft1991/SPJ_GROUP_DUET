# UAT release

Current developer: Cursor, 28 December 2026.

| Field | Entry |
|---|---|
| Assignment | Rajan, 28 December 2026: consolidate remaining F56 Common gaps on draft #124, then build T21, T40 and T50. Main is `63d7e878129150d768add37577a760b877c147a4` after #128 merged. |
| Branch | `cursor-uat-release-9bfb`. |
| Previous pushed full SHA | `52f40a1d3ae77afa35ebebb2acbe2300dfc95110` |
| Migrations | `00105_party_aliases`, `00106_tax_reference_rules`, `00107_document_party_snapshots`. Main schema is `00104` after #128. |
| Not changed | Six levels, Head Office, live settings, secrets, deploy. No merge. #126 untouched. |

## Done

Merged main `63d7e87` into this branch without rewriting pushed history.

Code and tests: company master attribution, account and BOM no-op saves, Hindi character limits, labelled IST screen times, employee and BOM page size, designation suggestions, recycle restore period lock, used HSN/department/designation recycle refusal, synthetic master-right checks, and focused regressions `TestF56CommonGaps`, `TestUsedReferenceMastersStay`, `TestMasterPrivateFieldsAndExport` and `TestPartyAttachmentDownloadExpiry`.

`docs/B09_F56_REGISTER.md`: before 20 gaps; after 5 gaps. Draft evidence on this branch: T04, T09, T10, T18, T20, T22, T23, T26, T27, T28, T29, T37, T49, T55, T57. Remaining gaps: T03, T12, T21, T40, T50. Blocked: T14, T24, T56.

T33, T61, T62 and T64 stay draft evidence. Post-merge CI on main `63d7e87` succeeded. Infrastructure deploy scenarios failed after Docker Hub returned 502 for `golang:1.27-alpine`. Production deploy was refused and skipped.

T21 party alias review, T40 dated GST and TDS references and T50 party snapshots are built and tested (`TestF56PartyAliasReview`, `TestF56DatedTaxReferences`, `TestF56PartySnapshots`, `f56-remaining.test.tsx`). See `docs/F56_ALIAS_TAX_SNAPSHOT.md`. Now: verified on main 37, draft evidence 22, gap 2 (T03, T12), blocked 3 (T14, T24, T56).

UAT, Operations and F95 stay HOLD.

## Next

If a later Infrastructure run on main `63d7e87` succeeds, mark T33, T61, T62 and T64 verified on main. Keep T14, T24 and T56 labelled. Do not merge. Do not rerun main Infrastructure or deploy from this branch. Review T21, T40 and T50; T40 opening rates need owner or accountant approval.
