# UAT release

Current developer: Cursor, 27 December 2026.

| Field | Entry |
|---|---|
| Assignment | Rajan, 27 December 2026: start independent Common UAT on draft #124. Map T01–T64. Leave #125 unchanged. |
| Branch | `cursor-uat-release-9bfb`, from main `66ea1b212814135dd695d738adc4ee24bfe55222` after #122 merged. |
| Previous pushed full SHA | `40271db9f8d0f40151391d492f2389039b1917c7` |
| Migrations | None on this branch. Combined schema on main is `00102`. |
| Not changed | Six levels, Head Office, live settings, secrets, deploy. No merge. #125 and #126 untouched. |

## Done

`docs/B09_F56_REGISTER.md` maps T01–T64 to current Common evidence on main `4acfc14`: verified 29, gap 31, blocked 4, not applicable 0. Each row has one source and owner Cursor.

Independent synthetic smoke on that main: login, MFA gate, scoped `/me`, password reset through a local mail catcher, and desktop plus 390×844 browser emulation. Targeted API and frontend tests named in `docs/UAT_RELEASE.md` passed.

Blocker, once: this host has no approved staging URL, no physical device lab, and no real test mailbox. Local catcher and browser emulation are not those proofs.

#124 stays draft. F56, F95 and UAT stay HOLD.

## Next

After Rajan merges #125, record the final Common build SHA and run the targeted retest. Rajan decides merge. Do not merge.
