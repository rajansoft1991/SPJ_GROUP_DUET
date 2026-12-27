# UAT release

Current developer: Cursor, 27 December 2026.

| Field | Entry |
|---|---|
| Assignment | Rajan, 27 December 2026: C3 combined release and UAT evidence. |
| Branch | `cursor-uat-release-9bfb`, from main `66ea1b212814135dd695d738adc4ee24bfe55222` after #122 merged. |
| Previous pushed full SHA | `44f30d45b90c38c3f502a9952ea41b538ea46a57` |
| Migrations | None on this branch. C2 ends at `00097`. Combined schema with #121 is `00102`. |
| Not changed | Six levels, Head Office, live settings, secrets, deploy. No merge. |

## Done

`docs/UAT_RELEASE.md` records #122 merged on main `66ea1b2`, post-merge main CI success, #121 `5e5806069f516d8cc5009b43bafa08f90cdd4199`, that #121 already contains main, clean install and upgrade from schema 90 to 102, the challan cost, godown demand and godown reversal checks, HOLD because Infra deploy on `5e58060` is not finished, F56 HOLD, F94 without a new weighted score, F95 HOLD, uncovered prerequisites and suggested UAT steps.

## Next

Record the finished CI on #121 `5e58060`. Do not merge.
