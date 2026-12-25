# Scope flags · owner chose enforce both

Current developer: CURSOR since 2026-12-25. Local draft. Do not push until Rajan says to push.

| Field | Record |
|---|---|
| Assignment | Rajan, 25 December 2026: after the ACCESS_SCOPE and OPERATIONAL_SCOPE explanation, he chose enforce both. |
| Branch | `cursor-scope-flags-enforce-9bfb` from main `c0cbfa8`. |
| Decision | `ACCESS_SCOPE=enforce` and `OPERATIONAL_SCOPE=enforce`. |
| Not changed | Code defaults stay off (`backend/internal/config/config.go`). No live `.env`, grant, mapping or production server was changed. F95 HOLD. F28 PENDING. Old Category, Sub-Category and Type grants are not rewritten. |
| Why defaults stay off | G04: keep production configuration explicit. F55: empty environment leaves both flags off. Live switch is a restart after `scripts/operational-scope-review.sql` and the F22 dry run. |
| Checks | `go test ./cmd/api -count=1 -run 'TestF55ScopeRehearsal\|TestF23ScopeModes\|TestF49G1Access'` passed on disposable PostgreSQL 17. Defaults stayed off. Both enforce paths and the return drill passed. |
