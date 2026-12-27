# UAT release

Current developer: Cursor, 27 December 2026.

| Field | Entry |
|---|---|
| Assignment | Rajan, 27 December 2026: C3 combined release and UAT evidence. |
| Branch | `cursor-uat-release-9bfb`, from main `66ea1b212814135dd695d738adc4ee24bfe55222` after #122 merged. |
| Previous pushed full SHA | `72a771751b0526ae49ecbac101589842f69872e3` |
| Migrations | None on this branch. C2 ends at `00097`. Combined schema with #121 is `00102`. |
| Not changed | Six levels, Head Office, live settings, secrets, deploy. No merge. |

## Done

`docs/UAT_RELEASE.md` records #122 merged on main `66ea1b2`, post-merge main CI success, #121 `5e5806069f516d8cc5009b43bafa08f90cdd4199`, that #121 already contains main, clean install and upgrade from schema 90 to 102, the challan cost, godown demand and godown reversal checks, CI success on that combined head, HOLD for staging, device, mailbox, F56 and workload proof, F56 HOLD, F94 without a new weighted score, F95 HOLD, uncovered prerequisites and suggested UAT steps.

## Next

Rajan decides merge. Do not merge.
