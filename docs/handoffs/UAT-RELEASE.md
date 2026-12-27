# UAT release

Current developer: Cursor, 27 December 2026.

| Field | Entry |
|---|---|
| Assignment | Rajan, 27 December 2026: C3 combined release and UAT evidence. |
| Branch | `cursor-uat-release-9bfb`, from C2 `1a0ddd6e0d71a891a35eae57c8732d2405a6bbd8`. |
| Previous pushed full SHA | `575aff0b0b6d333d2dab1d5edbd009cc423c24ef` |
| Migrations | None on this branch. C2 ends at `00097`. Combined schema after Duet renumbers is `00102`. |
| Not changed | Six levels, Head Office, live settings, secrets, deploy. No merge. |

## Done

`docs/UAT_RELEASE.md` records C2 `1a0ddd6`, unchanged #121 `fad5535`, the migration contract, the rehearsal install and upgrade to schema 102, HOLD because the real combined SHA does not exist, F56 HOLD, F94 without a new weighted score, F95 HOLD, uncovered prerequisites and suggested UAT steps.

## Next

Wait for Duet to renumber #121. Then install the real combined SHA, record both PRs' CI, and update this verdict. Do not merge.
