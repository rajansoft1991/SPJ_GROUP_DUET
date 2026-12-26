# F55 · Scope activation rehearsal

On 25 December 2026 Rajan chose both flags enforce: `ACCESS_SCOPE=enforce` and `OPERATIONAL_SCOPE=enforce`. Code defaults stay off. Live servers are not switched by this record. Activation on a running server stays a later restart after the read-only review. Production stays on HOLD.

## Proof

`TestF55ScopeRehearsal`: empty environment leaves both flags off; the process can turn enforce on and a return drill turns it off again. Four-mode evidence is `TestF49G1Access`.

Correction through PR #116, 26 December 2026: the owner choice remains both flags enforce. Code defaults stay off. This record does not switch a live server. Explicit All is `AllTypes` (F48); an older line that called explicit All incomplete is not the current rule. Entry, approval and report scope stay separate. An unmapped Head Office and allowed common vouchers stay as decided. F02 rules are the current access rules; this correction does not change repository rules.

## Live switch, not done here

1. Run `scripts/operational-scope-review.sql` and the F22 dry run on a copy of live data. Read only.
2. Map each operating branch. Give Company or Branch grants where a person now relies only on a Category, Sub-Category or Type grant. Nothing is converted automatically.
3. Restart with both settings `enforce`. Rollback is a restart with both `off`. The rules store nothing.
