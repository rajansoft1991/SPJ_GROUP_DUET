# F50 · G4 entry and report permissions

Report rights stay separate from entry and approval.

## Proof

`TestF50EntryVsReport`: a branch reader can open the permitted invoice, sales report and export; cannot post; cannot open or total the other branch. `TestF23ScopeModes` keeps the earlier report-only denial.
