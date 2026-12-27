# UAT release

Current developer: Cursor, 27 December 2026.

| Field | Entry |
|---|---|
| Assignment | Rajan, 27 December 2026: C3 combined release and UAT evidence. |
| Branch | `cursor-uat-release-9bfb`, from C2 `1b7b6382169e2143ada0adabe9adb209b2ceb6d3`. |
| Previous pushed full SHA | `ea24a61ce4e8979eb5971f0d4302df02e7628912` |
| Migrations | None on this branch. C2 ends at `00097`. Combined schema after Duet renumbers is `00102`. |
| Not changed | Six levels, Head Office, live settings, secrets, deploy. No merge. |

## Done

`docs/UAT_RELEASE.md` records C2 `1b7b638`, unchanged #121 `fad5535`, the migration contract, the rehearsal install and upgrade to schema 102, HOLD because the real combined SHA does not exist, F56 HOLD, F94 without a new weighted score, F95 HOLD, uncovered prerequisites and suggested UAT steps.

## Next

Wait for Duet to renumber #121. Then install the real combined SHA, record both PRs' CI, and update this verdict. Do not merge.
