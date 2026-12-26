# UAT release

Current developer: Cursor, 27 December 2026.

| Field | Entry |
|---|---|
| Assignment | Rajan, 27 December 2026: C3 combined release and UAT evidence. |
| Branch | `cursor-uat-release-9bfb`, from C2 `5e556e33ebc98a9fc4010c16c7e0deed519976d5`. |
| Previous pushed full SHA | `031d664c91de4edd352cd1888e46f7004335aa80` |
| Migrations | None. Schema stays at `00096` from C2. |
| Not changed | Six levels, Head Office, live settings, secrets, deploy. No merge. |

## Done

`docs/UAT_RELEASE.md` records ready heads, checks, HOLD verdicts, uncovered prerequisites and suggested UAT steps. F56 rows are not invented. F95 stays HOLD.

## Next

Update the CI lines when #119 and #122 finish. Do not merge.
