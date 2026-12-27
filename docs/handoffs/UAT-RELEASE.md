# UAT release

Current developer: Cursor, 27 December 2026.

| Field | Entry |
|---|---|
| Assignment | Rajan, 27 December 2026: start independent Common UAT on draft #124. Map T01–T64. Leave #125 unchanged. |
| Branch | `cursor-uat-release-9bfb`, from main `66ea1b212814135dd695d738adc4ee24bfe55222` after #122 merged. |
| Previous pushed full SHA | `63b2a09b0fd33d0b31373fd25c9a74b015057f11` |
| Migrations | None on this branch. Combined schema on main is `00103`. |
| Not changed | Six levels, Head Office, live settings, secrets, deploy. No merge. #126 untouched. |

## Done

`docs/B09_F56_REGISTER.md` maps T01–T64 to current Common evidence on main `4acfc14`: verified 29, gap 31, blocked 4, not applicable 0. Each row has one source and owner Cursor.

Independent synthetic smoke on that main: login, MFA gate, scoped `/me`, password reset through a local mail catcher, and desktop plus 390×844 browser emulation. Targeted API and frontend tests named in `docs/UAT_RELEASE.md` passed.

Blocker, once: this host has no approved staging URL, no physical device lab, and no real test mailbox. Local catcher and browser emulation are not those proofs.

#124 stays draft. F56, F95 and UAT stay HOLD.

## Next

Main is `b1b4cd30dab45c6d2a4eb34ddf983520eb586bea` after #127 merged. Post-merge CI and Infrastructure on that SHA succeeded. F56 records #127 evidence for T15, T16, T60, T36, T35, T11 and T34, and the evidence check of the remaining rows. T33 and T62 stay code gaps on this main. Staging, device and mailbox stay HOLD. #124 stays Draft/HOLD. Rajan decides merge. Do not merge.
