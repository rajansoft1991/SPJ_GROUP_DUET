# E2 · Primary type documentation

| Field | Entry |
|---|---|
| Assignment | Reconcile current guidance with F16. Documentation only. No schema, access, stock, tax or location change. Six levels unchanged. |
| Current developer | CURSOR-E2-DOCS since 2026-12-23T17:55:00Z |
| Branch | `cursor-e2-primary-docs-9bfb` stacked on `cursor-type-removal-message-9bfb` because both edit `docs/ARCHITECTURE.md` |
| Started from | `cab8a1a874f1d07b9ed88990c6b373e724babedc` |
| Previous pushed SHA | none |
| Status | D2, E2, F1, Section C and `CLAUDE.md` now say the database checks exactly one valid Primary at commit. |
| Owner decisions still needed | None for this documentation. Negative stock, GST, G1–G7 rollout, banking and expense allocation stay held. |
| Checks | `go test -count=1 -run '^TestPrimaryBusinessType$' ./cmd/api/` on disposable PostgreSQL 17. |
| Data effects | None. |
