# UAT release

Current developer: Cursor, 28 December 2026.

| Field | Entry |
|---|---|
| Assignment | Rajan, 28 December 2026: consolidate remaining F56 Common gaps on draft #124, then build T21, T40 and T50. Main is `63d7e878129150d768add37577a760b877c147a4` after #128 merged. |
| Branch | `cursor-uat-release-9bfb`. |
| Previous pushed full SHA | `83519824ba151bc54ed0a6a8a86546b8e29eb439` |
| Migrations | `00105_party_aliases`, `00106_tax_reference_rules`, `00107_document_party_snapshots`. Main schema is `00104` after #128. |
| Not changed | Six levels, Head Office, live settings, secrets, deploy. No merge. #126 untouched. |

## Done

Merged main `63d7e87` into this branch without rewriting pushed history.

Code and tests: company master attribution, account and BOM no-op saves, Hindi character limits, labelled IST screen times, employee and BOM page size, designation suggestions, recycle restore period lock, used HSN/department/designation recycle refusal, synthetic master-right checks, and focused regressions `TestF56CommonGaps`, `TestUsedReferenceMastersStay`, `TestMasterPrivateFieldsAndExport` and `TestPartyAttachmentDownloadExpiry`.

`docs/B09_F56_REGISTER.md`: before 20 gaps; after 5 gaps. Draft evidence on this branch: T04, T09, T10, T18, T20, T22, T23, T26, T27, T28, T29, T37, T49, T55, T57. Remaining gaps: T03, T12, T21, T40, T50. Blocked: T14, T24, T56.

T33, T61, T62 and T64 stay draft evidence. Post-merge CI on main `63d7e87` succeeded. Infrastructure deploy scenarios failed after Docker Hub returned 502 for `golang:1.27-alpine`. Production deploy was refused and skipped.

T21 party alias review, T40 dated GST and TDS references and T50 party snapshots are built and tested (`TestF56PartyAliasReview`, `TestF56DatedTaxReferences`, `TestF56PartySnapshots`, `f56-remaining.test.tsx`). See `docs/F56_ALIAS_TAX_SNAPSHOT.md`. Now: verified on main 37, draft evidence 22, gap 2 (T03, T12), blocked 3 (T14, T24, T56).

Correction after review of `8351982`: `00107` now checks address and contact validity only on the voucher's own date (`TestF56BackdatedPartySnapshots`). A disposable database that already applied the `8351982` version of `00107` is refused by the checksum guard and must be rebuilt.

UAT, Operations and F95 stay HOLD.

## Migration numbering with Duet #126

Common #124 keeps `00105_party_aliases.sql`, `00106_tax_reference_rules.sql` and `00107_document_party_snapshots.sql`. Duet #126 (`duet-d3` at `622c4d1`) uses `00105_plugin_registry.sql`, so the two conflict. #126 was not edited from this session.

Handoff for the Duet developer:

1. Merge the Common migrations into the Duet branch and read the latest registry in `backend/internal/db/migrations/`. Reserve the next free number for the plug-in registry. After #124 that is `00108_plugin_registry.sql`; if Common has added more by then, use the number after the last Common one.
2. Extend `plugin.AdoptLegacyDemo` so it also recognises version 105 recorded as `00105_plugin_registry.sql`, keeping the existing handling of `00104_plugin_registry.sql` and the refusal of `00104_fixed_pump.sql`. Match on the exact filename, and only when that version is the newest applied one. In one transaction move its `goose_db_version` and `migration_checksums` records to `migration_history_archive` and write the `module.legacy_adopted` audit row. Leave the registry tables, module schemas and all data in place.
3. Let the renumbered registry migration take over existing registry tables only when the archive holds one of those adopted records. Otherwise it still stops as drift.
4. Keep the adoption inside `release.Run` after the safety backup and before `db.Migrate`. Common's `00105` to `00107` then apply, followed by the renumbered registry.
5. Update `newestTables` in `backend/internal/readiness/readiness_db_test.go`, `TestDuetDemoUpgrade`, `TestDuetCleanInstallThenModule` and C-REG-1 in `docs/handoffs/DUET-D3.md`. Add an upgrade case from a database migrated by the current Duet build and check that every row survives and a second release changes nothing.
6. Upgrade an already migrated demo database only with that Duet build, after stopping its API and taking the release safety backup. Do not edit `goose_db_version` or `migration_checksums` by hand. A Common-only build refuses such a database at the checksum guard.

## Next

If a later Infrastructure run on main `63d7e87` succeeds, mark T33, T61, T62 and T64 verified on main. Keep T14, T24 and T56 labelled. Do not merge. Do not rerun main Infrastructure or deploy from this branch. Review T21, T40 and T50; T40 opening rates need owner or accountant approval.
