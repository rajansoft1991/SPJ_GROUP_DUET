# UAT release

Current developer: Cursor, 27 December 2026.

| Field | Entry |
|---|---|
| Assignment | Rajan, 27 December 2026: C3 combined release and UAT evidence. |
| Branch | `cursor-uat-release-9bfb`, from C2 `67fb380c990cce604e9a7bce8bf18d15be998820`. |
| Previous pushed full SHA | `cd60433f6e65b4dbfb819308d964f18be6a4e478` |
| Migrations | None on this branch. C2 ends at `00097`. Combined schema after Duet renumbers is `00102`. |
| Not changed | Six levels, Head Office, live settings, secrets, deploy. No merge. |

## Done

`docs/UAT_RELEASE.md` records C2 `67fb380`, #121 `4bff6bc4a301ee3cb5ec1b0016dae443899d2544`, the six merge conflicts, the local resolved tree with Duet migrations renumbered to `00098`–`00102`, clean install and upgrade to schema 102, HOLD because #121 still has its own `00097`, F56 HOLD, F94 without a new weighted score, F95 HOLD, uncovered prerequisites and suggested UAT steps.

## Next

Wait until #121 and #122 no longer share a colliding `00097`. Then install the real combined SHA, record both PRs' CI, and update this verdict. Do not merge.
