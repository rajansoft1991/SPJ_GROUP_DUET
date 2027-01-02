# GEO-01 · India geography fields and bulk import

The geography masters stay in `reference_entries` (migration 00098): one record per Group of
Companies, the same in every company, branch and financial year. Migration `00109_india_geography.sql`
adds fields and the import record. Migration `00110_geography_source_identity.sql` stores a numeric
police confidence beside `HIGH`, `MEDIUM` and `LOW`. Migration `00111_geography_manual_names.sql`
keeps two villages, panchayats, towns or post offices that share an official name only when each is
a verified source row with a different stable source id (`source_id`, or the LGD code when
`source_id` is empty). A manual create, edit or restore still refuses that shared name. Nothing is
seeded.

## Fields

| List | New fields |
|---|---|
| States and union territories | State type `STATE` or `UNION_TERRITORY`; capital and capital role; optional additional capital with its own role; LGD code |
| Districts | District short code such as `JH-PAL` or `BR-AUR`, fixed once saved and searchable; LGD code |
| Other geography lists | LGD code; source and confidence (`HIGH`, `MEDIUM`, `LOW`, or the original numeric score) for entries from a mapped source such as a police map; link basis `OFFICIAL` or `COORDINATE` for the district a post office is filed under |

Existing keys, GST state codes, PINs, ids, aliases, parents and the address links that point at
them are unchanged. Search finds a district by code, short code, LGD code, name or other name. The
CSV download carries the new columns.

## Package

The validated package is `SPJ-GEOGRAPHY-INDIA-2026.zip`, SHA-256
`347247e58c80493326c693e64bfecd2f57198b49850baf049d039062e2701074`. That ZIP was not in this
session, so the real file was not previewed. The preview accepts it unchanged when the files sit in
the ZIP root folder:

- Data: `01-countries.csv`, `02-states.csv`, `03-districts.csv`, `04-sub-districts.csv`,
  `05-blocks.csv`, `06-towns-cities.csv`, `07-villages-panchayats.csv`, `08-police-stations.csv`,
  `09-post-offices.csv`. The older unprefixed names are still accepted.
- Reports, counted and not imported: `district-coverage.csv`, `state-coverage.csv`,
  `regional-police-source-coverage.csv`, `validation.csv`.
- `review/` files, including files with no `code` column. They are counted and not staged.

Data columns read: `code`, `name`, `parent_code`, optional `state_code`, `gst_code` or `pin`,
`state_type`, `capital`, `capital_role`, `additional_capital`, `additional_capital_role`,
`short_code`, `lgd_code`, `source`, `confidence`, `link_basis`, `metadata_source_url`, `source_url`,
`source_kind`, `source_id`, `district_match`, `local_name`, `previous_name`, and `record_type` on
villages and panchayats. `local_name` and `previous_name` are saved as other names. The source
columns are kept in the source field, including the raw `district_match`. `district_match` of
`OFFICIAL` sets link basis `OFFICIAL`. `COORDINATE` and `STATE_AND_COORDINATES` set `COORDINATE`.
An explicit valid `link_basis` is kept. Any other `district_match` is not promoted to `OFFICIAL`.
The approved post-office file uses `ref` for the PIN and has no `source_id` or `lgd_code`. Its
stable identity is the established code `PO-` plus 24 hexadecimal characters, from archive SHA-256
`347247e58c80493326c693e64bfecd2f57198b49850baf049d039062e2701074`. That code is the namespaced
fallback identity. An explicit `source_id` still wins. A generic code is not a verified identity.

Villages (`V-`, `VILLAGE`) and panchayats (`GP-`, `PANCHAYAT`) share one list and may use the same
numeric LGD code. Limits: 1,114,600 data rows, 919,603 in one data file. Report and review rows do
not use that limit.

## Preview and apply

- Screen: Master Dashboard, **India geography import**. Upload the ZIP, read the preview, then Apply.
  Uploads are limited to 512 MB.
- Full package, on the server with the API's environment. The HTTP write timeout is 60 seconds, so a
  browser preview of the full ZIP can stop while the server is still reading it. The command does not
  use that timeout:
  `api -geography-preview SPJ-GEOGRAPHY-INDIA-2026.zip -group SPJG` prints the preview and writes
  nothing to the masters. `api -geography-apply SPJ-GEOGRAPHY-INDIA-2026.zip -group SPJG
  -geography-operator "Name"` applies the preview already made for that package and group. Apply
  without that preview is refused. If apply is interrupted, run the same apply command again; it
  resumes. The screen sends the preview SHA-256 with Apply.
- Both need Create and Edit on Geography given at the group itself. Every preview, batch and apply is
  audited (`master.geography_import_*`, and `master.reference_created` or `master.reference_updated`
  per row).

Rules:

- Parents resolve in order: country, states, districts, sub-districts, blocks, towns, villages and
  panchayats, police stations, post offices.
- The existing `IN` country and exact code matches are reused. A row is never matched or merged by a
  similar name. A village, panchayat, town or post office is kept beside the same official name only
  when both rows are verified source rows and their stable source ids differ. For a post office with
  no `source_id`, the established `PO-` code is that id. A missing source id, a generic code, a
  repeated source id, and every other catalogue still treat that shared name as a conflict. The same
  code twice stays a conflict. Manual create, edit and restore keep the ordinary duplicate-name rule.
- Police confidence keeps `HIGH`, `MEDIUM` and `LOW`, and also keeps a numeric score from the source.
- An import fills only empty fields. A different saved name, parent, GST code, PIN, short code or
  other value is a conflict: the saved value, id and links stay.
- A missing, inactive or wrong parent, a bad code, PIN or short code, or a short code or LGD code used
  twice is a conflict. Conflicts are not written.
- The preview counts additions, existing rows, enrichments, conflicts and review rows per state and
  list, shows police map entries with source and confidence, and lists post offices linked by
  coordinates with their code, name, parent and PIN, even when the conflict sample is already full.
- A parent or a row may be named by one saved alias. An alias that matches more than one saved row
  is a conflict. An exact code match keeps the saved id.
- Apply runs in batches of 2,000 rows and records progress. An interrupted apply resumes with Apply
  again. After apply the screen and the command show the rows actually added, already saved or
  filled, skipped as conflicts, and skipped as review rows. `skippedConflict` stays the combined
  count for older summaries and API consumers. A repeated preview and apply of an applied
  package changes nothing.

## Migration order

`#124` is on main `10c29a6` and ends at `00107`. This branch keeps `00109`, adds `00110` and `00111`,
and upgrades that main 107→111. `00108` stays on the demo branch (`#126`) and is not required. A
database still at 104 applies `00105`–`00107`, then `00109`–`00111`. A later lower migration is
applied, not skipped. Rolling `00111` back restores the `00110` name index. Rolling `00110` back
restores the old name index and confidence check, and fails if a shared official name or a numeric
confidence is already saved.

## Operator steps for the later live import

1. Take the release safety backup and check it (`docs/RELEASE.md`), and note the counts per geography
   list: `SELECT catalogue, count(*) FROM reference_entries WHERE deleted_at IS NULL GROUP BY 1`.
2. Run `api -release` for this build, then `api -geography-preview` with the ZIP. Check the counts per
   state and list and every conflict.
3. Run `api -geography-apply`. Compare the printed live counts with the earlier counts plus the
   preview additions. Review rows and conflicts are not in the counts.
4. If the result is wrong, stop the API and restore the safety backup with the existing restore steps.

## Real-file rehearsal (isolated, 29 December 2026)

The real package `SPJ-GEOGRAPHY-INDIA-2026.zip`, SHA-256
`347247e58c80493326c693e64bfecd2f57198b49850baf049d039062e2701074`, 1,114,600 data rows, was
previewed, applied and applied again on an isolated database. Live import was not run.

First preview: 1,114,600 rows, 1,114,600 additions, 0 existing, 0 enrichments, 0 conflicts,
22,809 review rows, 7,037 coordinate links. Catalogue rows: country 1, state 36, district 790,
sub-district 7,112, block 7,375, town 5,012, village 919,603, police station 11,150, post office
163,521.

First apply added 1,114,600 records. Actual conflicts were 0. Review rows were 22,809. The
combined `skippedConflict` on that run was 22,809, equal to the review count. Coordinate links
stayed 7,037. Live counts matched the nine lists. Apply finished at 15:12 IST and took about
2 hours 57 minutes.

Repeat preview: additions 0, existing 1,114,600, enrichments 0, conflicts 0, review 22,809,
coordinate links 7,037. Repeat apply added 0 records. All nine live counts stayed unchanged.

UAT sign-off stays open. Live ERP was not queried or written.

On an isolated server, with this build, `DATABASE_URL` pointing at a database that is not live, and
the group code of that isolated group:

```bash
sha256sum SPJ-GEOGRAPHY-INDIA-2026.zip
# expect 347247e58c80493326c693e64bfecd2f57198b49850baf049d039062e2701074

api -geography-preview /path/SPJ-GEOGRAPHY-INDIA-2026.zip -group SPJG
api -geography-apply /path/SPJ-GEOGRAPHY-INDIA-2026.zip -group SPJG -geography-operator "Codex"
api -geography-preview /path/SPJ-GEOGRAPHY-INDIA-2026.zip -group SPJG
api -geography-apply /path/SPJ-GEOGRAPHY-INDIA-2026.zip -group SPJG -geography-operator "Codex"
```

The command prints JSON. The first preview writes nothing to the masters. Sum `counts` by
`catalogue` for the catalogue-wise additions, existing rows, enrichments, conflicts and review rows.
The first apply adds `liveCounts`. The repeat preview has `additions` 0 and `enrichments` 0. The
repeat apply leaves `liveCounts` unchanged. Sample shape only; the numbers are not a result:

```json
{
  "import": "00000000-0000-0000-0000-000000000000",
  "sha256": "347247e58c80493326c693e64bfecd2f57198b49850baf049d039062e2701074",
  "summary": {
    "rows": 1114600,
    "additions": 0,
    "existing": 0,
    "enrichments": 0,
    "conflicts": 0,
    "review": 0,
    "counts": [
      {"state": "JH", "catalogue": "post_office", "rows": 0, "additions": 0, "existing": 0, "enrichments": 0, "conflicts": 0, "review": 0}
    ]
  }
}
```

```json
{
  "import": "00000000-0000-0000-0000-000000000000",
  "applied": true,
  "summary": {"rows": 1114600, "additions": 0, "existing": 0, "enrichments": 0, "conflicts": 0, "review": 0},
  "liveCounts": {
    "country": 0, "state": 0, "district": 0, "sub_district": 0, "block": 0,
    "town": 0, "village": 0, "police_station": 0, "post_office": 0
  }
}
```

The isolated rehearsal counts are recorded above. Do not import that file into a live database from
this note.
