# F48 · Branch readiness (G2, G3, G5)

Empty mapping means no business-specific entry. Setup and an admin-only head office may stay unmapped. `ACCESS_SCOPE` and `OPERATIONAL_SCOPE` stay off; the enforce path is what F48 proves.

## Explicit All

Only a Company or Group administrator may choose All. The server stores the company's types at that moment. A type added later is not included. A branch editor cannot choose All.

## G5

Retail and Wholesale of the same business may share one Branch. Palamu Fertilizer and Palamu Cement stay separate Branches. There is no one-type-per-branch database rule.

## Proof

`TestF48BranchReadiness`: All stores three types and ignores a later type; a branch editor is refused All; head office conversion keeps the mapping; with the rule enforced, an unmapped branch is `branch_not_ready`, Retail works on the shared Fertilizer branch, Cement does not, and a missing type is not replaced by the primary.
