# UAT release

Current developer: Cursor, 27 December 2026.

| Field | Entry |
|---|---|
| Assignment | Rajan, 27 December 2026: C3 combined release and UAT evidence. |
| Branch | `cursor-uat-release-9bfb`, from C2 `f61b6f107a5ee3a9ef262bc95e0bd4a282eadb57`. |
| Previous pushed full SHA | `dd4f8e6fb116caeb35eb47b844089ece2fbaca08` |
| Migrations | None on this branch. C2 ends at `00097`. Combined schema with #121 is `00102`. |
| Not changed | Six levels, Head Office, live settings, secrets, deploy. No merge. |

## Done

`docs/UAT_RELEASE.md` records C2 `f61b6f1`, #121 `c236042821bcaf6f5614bdc717784c1883c12ac1`, a clean merge of those heads, local combined SHA `93455a0a9cdc2547852a431c1929a3a1bd76537c`, clean install and upgrade from schema 90 to 102, the challan cost, godown demand and godown reversal checks, HOLD because that combined SHA is not a PR head and combined CI is not recorded, F56 HOLD, F94 without a new weighted score, F95 HOLD, uncovered prerequisites and suggested UAT steps.

## Next

Record CI on #122 `f61b6f1`. Combined CI needs a reviewed combined head. Do not merge.
