# UAT release

Current developer: Cursor, 27 December 2026.

| Field | Entry |
|---|---|
| Assignment | Rajan, 27 December 2026: C3 combined release and UAT evidence. |
| Branch | `cursor-uat-release-9bfb`, from C2 `353abe8f76b3551aa1f209b98a48ed0684e9d761`. |
| Previous pushed full SHA | none; this is the first push of this branch. |
| Migrations | None. Schema stays at `00096` from C2. |
| Not changed | Six levels, Head Office, live settings, secrets, deploy. No merge. |

## Done

`docs/UAT_RELEASE.md` records ready heads, checks, HOLD verdicts, uncovered prerequisites and suggested UAT steps. F56 rows are not invented. F95 stays HOLD.

## Next

Update the CI lines when #119 and #122 finish. Do not merge.
