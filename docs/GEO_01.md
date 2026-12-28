# GEO-01 · India geography fields and bulk import

The geography masters stay in `reference_entries` (migration 00098): one record per Group of
Companies, the same in every company, branch and financial year. Migration `00109_india_geography.sql`
adds fields and the import record. Nothing is seeded.

## Fields

| List | New fields |
|---|---|
| States and union territories | State type `STATE` or `UNION_TERRITORY`; capital and capital role; optional additional capital with its own role; LGD code |
| Districts | District short code such as `JH-PAL` or `BR-AUR`, fixed once saved and searchable; LGD code |
| Other geography lists | LGD code; source and confidence (`HIGH`, `MEDIUM`, `LOW`) for entries from a mapped source such as a police map; link basis `OFFICIAL` or `COORDINATE` for the district a post office is filed under |

Existing keys, GST state codes, PINs, ids, aliases, parents and the address links that point at
them are unchanged. Search finds a district by code, short code, LGD code, name or other name. The
CSV download carries the new columns.

## Package

A ZIP or folder of CSV files: `countries.csv`, `states.csv`, `districts.csv`, `sub_districts.csv`,
`blocks.csv`, `towns.csv`, `villages.csv`, `police_stations.csv`, `post_offices.csv`. Columns: `code`,
`name`, `parent_code`, optional `state_code`, and the metadata columns `gst_code` or `pin`,
`state_type`, `capital`, `capital_role`, `additional_capital`, `additional_capital_role`,
`short_code`, `lgd_code`, `source`, `confidence`, `link_basis`. Any CSV inside a `review` folder, or
whose name starts with `review`, is shown in the preview and never applied. Limits: 1,114,600 rows,
919,603 in one file.

## Preview and apply

- Screen: Master Dashboard, **India geography import**. Upload the ZIP, read the preview, then Apply.
  Uploads are limited to 512 MB.
- Full package, on the server with the API's environment:
  `api -geography-preview SPJ-GEOGRAPHY-INDIA-2026.zip -group SPJG` prints the preview and writes
  nothing to the masters. `api -geography-apply SPJ-GEOGRAPHY-INDIA-2026.zip -group SPJG
  -geography-operator "Name"` applies it and prints the live counts per list.
- Both need Create and Edit on Geography given at the group itself. Every preview, batch and apply is
  audited (`master.geography_import_*`, and `master.reference_created` or `master.reference_updated`
  per row).

Rules:

- Parents resolve in order: country, states, districts, sub-districts, blocks, towns, villages and
  panchayats, police stations, post offices.
- The existing `IN` country and exact code matches are reused. A row is never matched or merged by a
  similar name; the same name under the same parent with another code is a conflict.
- An import fills only empty fields. A different saved name, parent, GST code, PIN, short code or
  other value is a conflict: the saved value, id and links stay.
- A missing, inactive or wrong parent, a bad code, PIN or short code, or a short code or LGD code used
  twice is a conflict. Conflicts are not written.
- The preview counts additions, existing rows, enrichments, conflicts and review rows per state and
  list, shows police map entries with source and confidence, and counts links placed by coordinates.
- Apply runs in batches of 2,000 rows and records progress. An interrupted apply resumes with Apply
  again. A repeated preview and apply of an applied package changes nothing.

## Operator steps for the later live import

1. Take the release safety backup and check it (`docs/RELEASE.md`), and note the counts per geography
   list: `SELECT catalogue, count(*) FROM reference_entries WHERE deleted_at IS NULL GROUP BY 1`.
2. Run `api -release` for this build, then `api -geography-preview` with the ZIP. Check the counts per
   state and list and every conflict.
3. Run `api -geography-apply`. Compare the printed live counts with the earlier counts plus the
   preview additions. Review rows and conflicts are not in the counts.
4. If the result is wrong, stop the API and restore the safety backup with the existing restore steps.
