# Duet D3: industry workflows, Advanced Reporting and UAT pack

Third and last Duet PR of the final UAT assignment (Rajan, 2026-12-26 23:40 IST). Branch `duet-d3`,
stacked on `duet-d2`; migration 00104 (00103 is Cursor #125; merge #125 first). It ships only after Cursor's #119 (migration 00090)
and D2 are on main.

| Slice | What | State |
|---|---|---|
| D3.1 | Petroleum Fixed Pump: module `pump` (off unless enabled), tanks, nozzles, nozzle-to-tank history, pump rates by moment, Day Manager day, Shift Manager shift, meter readings with testing returned, billed litres, summary sale at the pump rate or documented variance, tank split, tenders, cash count, close only when all agree; tank dips with second-person check (migration 00104) | Server and tests built |
| D3.2 | Fixed Pump screens: setup (tanks, nozzles, rates), days and shifts, shift readings with the close check; menu group Fuel station | Screens and register (product, tank, tender) built |
| D3.3 | Group map fixture: 4 categories, 10 sub-categories, 14 types on the six levels; Fuel station module only on pump types. Other industries' workflows follow on their own decisions | Fixture built (TestUATGroupMap) |
| D3.4 | UAT pack and acceptance checklist for Cursor C3 (docs/uat/DUET-UAT-PACK.md); MIS by month (GET /reports/mis: sales and purchase taxable less notes, spread, top customers and items; each side under its own report right) | Pack written, MIS built |

## Contracts with Cursor (named handoff)

- Posting a closed shift's summary sale, the dip stock adjustment journal and an employee shortage
  receivable go through Cursor's posting and stock contract. The pump keeps the evidence (shift,
  resolution, dip and checker) for that posting; it posts nothing itself.
- Pump stock stays outside the item stock engine until that contract lands (Rajan, 2026-12-25).
