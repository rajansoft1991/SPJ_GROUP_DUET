# UAT release

Current developer: Cursor, 28 December 2026.

| Field | Entry |
|---|---|
| Assignment | Rajan, 28 December 2026: Common UAT evidence and release handoff on draft #124. Keep #128 head `2cb51a322049ba62492f2a4f3792efc26b3ecf8a` stable. |
| Branch | `cursor-uat-release-9bfb`. |
| Previous pushed full SHA | `847dc39062da295794df30c4573ce6c9e0bee705` |
| Migrations | None on this branch. Main schema is `00103`. #128 adds Common `00104_supplier_irn_ewb.sql` and is not merged. |
| Not changed | Six levels, Head Office, live settings, secrets, deploy. No merge. #126 and #128 untouched. |

## Done

`docs/B09_F56_REGISTER.md` maps T01–T64: verified on main 37, draft evidence on #128 4, gap 20, blocked 3. Draft evidence is T33, T61, T62 and T64 on head `2cb51a322049ba62492f2a4f3792efc26b3ecf8a`. All 12 checks on that head passed. Those rows are not verified on main.

T24 A39 routes, screens and fields are mapped. The owner crosswalk stays open. T56 MASTER-07 Keep is unchanged. In-scope master workflow is recorded separately. T03 and T14 inputs and steps are recorded.

`docs/UAT_RELEASE.md` labels the #128 proof as pre-merge draft evidence. UAT, Operations and F95 stay HOLD.

## Next

#128 is still a draft awaiting Rajan's merge. After that merge, verify the actual main SHA and its post-merge CI and Infrastructure before marking any #128 row verified on main. Then update this same #124 with the final matrix. Do not merge.
