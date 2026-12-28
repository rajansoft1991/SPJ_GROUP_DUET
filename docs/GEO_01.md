# GEO-01 · India geography fields and bulk import

The geography masters stay in `reference_entries` (migration 00098): one record per Group of
Companies, the same in every company, branch and financial year. Migration `00109_india_geography.sql`
adds fields and the import record. Migration `00110_geography_source_identity.sql` keeps two villages,
panchayats, towns or post offices that share an official name when their source codes differ, and
stores a numeric police confidence beside `HIGH`, `MEDIUM` and `LOW`. Nothing is seeded.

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
columns are kept in the source field. `district_match` of `OFFICIAL` or `COORDINATE` sets the link
basis when that column is empty.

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
  similar name. A village, panchayat, town or post office with its own source code is kept when
  another row under the same parent has the same official name. Other catalogues still treat that
  shared name as a conflict. The same code twice stays a conflict.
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
  filled, and skipped as conflicts or review rows. A repeated preview and apply of an applied
  package changes nothing.

## Migration order

`#124` is on main `10c29a6` and ends at `00107`. This branch keeps `00109`, adds `00110`, and
upgrades that main 107→110. `00108` stays on the demo branch (`#126`) and is not required. A database
still at 104 applies `00105`–`00107`, then `00109` and `00110`. A later lower migration is applied,
not skipped. Rolling `00110` back restores the old name index and confidence check, and fails if a
shared official name or a numeric confidence is already saved.

## Operator steps for the later live import

1. Take the release safety backup and check it (`docs/RELEASE.md`), and note the counts per geography
   list: `SELECT catalogue, count(*) FROM reference_entries WHERE deleted_at IS NULL GROUP BY 1`.
2. Run `api -release` for this build, then `api -geography-preview` with the ZIP. Check the counts per
   state and list and every conflict.
3. Run `api -geography-apply`. Compare the printed live counts with the earlier counts plus the
   preview additions. Review rows and conflicts are not in the counts.
4. If the result is wrong, stop the API and restore the safety backup with the existing restore steps.
