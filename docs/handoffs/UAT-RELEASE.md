# UAT release

Current developer: Cursor, 27 December 2026.

| Field | Entry |
|---|---|
| Assignment | Rajan, 27 December 2026: C3 combined release and UAT evidence. |
| Branch | `cursor-uat-release-9bfb`, from main `66ea1b212814135dd695d738adc4ee24bfe55222` after #122 merged. |
| Previous pushed full SHA | `923d4a3f1189ff409c5a5e5fe2390b828ba71dec` |
| Migrations | None on this branch. C2 ends at `00097`. Combined schema with #121 is `00102`. |
| Not changed | Six levels, Head Office, live settings, secrets, deploy. No merge. |

## Done

`docs/UAT_RELEASE.md` records #121 merged on main `4acfc14`, post-merge CI and Infrastructure success on that SHA, the earlier combined-tree checks, the 27 December synthetic `TestF83MixedLoad` result on that SHA (100 companies, 500 branches, 500 users, 100 concurrent, 0 errors), HOLD for staging, device, mailbox and F56, F56 HOLD, F94 without a new weighted score, F95 HOLD, uncovered prerequisites and suggested UAT steps. #124 stays draft.

27 December 2026: T01–T64 searched again and still missing. The Duet UAT pack was not treated as that register. No approved staging URL, device lab or test mailbox was available, so those checks stay HOLD. #125 is not merged, so the final Common build SHA is not recorded. Existing main `4acfc14` evidence is reused. No Petroleum or Specific Business was added.

## Next

After Rajan merges #125, record the final Common build SHA and evidence. Rajan decides merge. Do not merge.
