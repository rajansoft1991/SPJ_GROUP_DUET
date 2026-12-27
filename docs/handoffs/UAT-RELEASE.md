# UAT release

Current developer: Cursor, 27 December 2026.

| Field | Entry |
|---|---|
| Assignment | Rajan, 27 December 2026: C3 combined release and UAT evidence. |
| Branch | `cursor-uat-release-9bfb`, from C2 `7a363401162d6a79f01de1412b0d0498d2b23ee9`. |
| Previous pushed full SHA | `8a4959d1bfe2980174922f80db8ae308c63b16ae` |
| Migrations | None on this branch. C2 ends at `00097`. Combined schema after Duet renumbers is `00102`. |
| Not changed | Six levels, Head Office, live settings, secrets, deploy. No merge. |

## Done

`docs/UAT_RELEASE.md` records C2 `7a36340`, #121 `4bff6bc4a301ee3cb5ec1b0016dae443899d2544`, the migration contract, the rehearsal install and upgrade to schema 102, HOLD because the real combined SHA does not exist, F56 HOLD, F94 without a new weighted score, F95 HOLD, uncovered prerequisites and suggested UAT steps.

## Next

Wait until #121 and #122 no longer share a colliding `00097`. Then install the real combined SHA, record both PRs' CI, and update this verdict. Do not merge.
