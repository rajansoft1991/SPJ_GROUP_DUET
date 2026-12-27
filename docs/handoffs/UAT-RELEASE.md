# UAT release

Current developer: Cursor, 27 December 2026.

| Field | Entry |
|---|---|
| Assignment | Rajan, 27 December 2026: C3 combined release and UAT evidence. |
| Branch | `cursor-uat-release-9bfb`, from C2 `4c6f154eb3af8922ae1c9b12a6dd98fce6fe2e2e`. |
| Previous pushed full SHA | `52c821d50f1849b7e6e7cadbfc052e353b7f2502` |
| Migrations | None on this branch. C2 ends at `00097`. Combined schema with #121 is `00102`. |
| Not changed | Six levels, Head Office, live settings, secrets, deploy. No merge. |

## Done

`docs/UAT_RELEASE.md` records C2 `4c6f154`, #121 `6a6d6bb3a7ddd1089ec58ff35efaf696fba629c2`, a clean merge of those heads, local combined SHA `ee5bd9e4b2b948dd278846324d95c69a068d2ee1`, clean install and upgrade from schema 90 to 102, the challan cost and godown demand checks, HOLD because that combined SHA is not a PR head and combined CI is not recorded, F56 HOLD, F94 without a new weighted score, F95 HOLD, uncovered prerequisites and suggested UAT steps.

## Next

Record CI on #122 `4c6f154`. Combined CI needs a reviewed combined head. Do not merge.
