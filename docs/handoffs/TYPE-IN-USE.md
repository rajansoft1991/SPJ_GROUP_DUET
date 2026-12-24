# Type in use · clear refusal

| Field | Entry |
|---|---|
| Assignment | E3 clear message when a company type used by documents cannot be removed. No access, stock, tax or location change. |
| Current developer | CURSOR-TYPE-IN-USE since 2026-12-23T17:45:00Z |
| Started from main | `61eb0679d1c66b32c573e6d1254ec37de5af59e3` |
| Previous pushed SHA | none |
| Status | The save still rolls back. The screen now names the reason. |
| Owner decisions still needed | Negative stock, GST HSN quantity on price notes, one GSTIN per state, G1–G7 rollout, banking, expense allocation. Not changed here. |
| Checks | `go test ./internal/admin -run TestRemovingTypeUsedByDocumentIsRefusedClearly` on disposable PostgreSQL 17 `type_in_use_test`. |
| Data effects | None. Synthetic test data only. |
