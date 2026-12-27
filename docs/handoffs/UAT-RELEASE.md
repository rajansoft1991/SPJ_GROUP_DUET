# UAT release

Current developer: Cursor, 27 December 2026.

| Field | Entry |
|---|---|
| Assignment | Rajan, 27 December 2026: C3 combined release and UAT evidence. |
| Branch | `cursor-uat-release-9bfb`, from C2 `f61b6f107a5ee3a9ef262bc95e0bd4a282eadb57`. |
| Previous pushed full SHA | `96dc250a40550a898a100803e5736c4eb6b23e45` |
| Migrations | None on this branch. C2 ends at `00097`. Combined schema with #121 is `00102`. |
| Not changed | Six levels, Head Office, live settings, secrets, deploy. No merge. |

## Done

`docs/UAT_RELEASE.md` records C2 `f61b6f1`, #121 `0bcbebec23c923dda9b1ada8e361d53eff6a982e`, that #121 already contains that C2 head, clean install and upgrade from schema 90 to 102, the challan cost, godown demand and godown reversal checks, #122 CI success, HOLD because combined CI on `0bcbebe` is not finished, F56 HOLD, F94 without a new weighted score, F95 HOLD, uncovered prerequisites and suggested UAT steps.

## Next

Record the finished CI on #121 `0bcbebe`. Do not merge.
