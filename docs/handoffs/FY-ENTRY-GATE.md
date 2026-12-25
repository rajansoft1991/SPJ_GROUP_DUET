# Financial-year entry gate

Current developer: CURSOR since 2026-12-25. Draft until Rajan asks to finalise.

| Field | Record |
|---|---|
| Assignment | Rajan, 25 December 2026: after login, entry needs company, branch and financial year; a voucher date outside the chosen year must not save. |
| Branch | `cursor-fy-entry-gate-9bfb`, from `cursor-scope-flags-enforce-9bfb` at `390da06`. |
| Rule | When `X-Fiscal-Year` is sent, `ledger.CheckYear` refuses a date outside that year (`date_outside_working_year`). A request that omits the header still uses the started-year and closed-year rules, so existing API callers keep working. The screen always sends the header once a year is chosen, and a voucher save with no year chosen is refused in the browser. |
| Dates | Credit notes, debit notes, production orders, transfer receipts and expense allocations refuse a date before 1 January 2008. Payroll pay dates and payment cancel dates use the chosen year. |
| Journals | Import accepts `Voucher type` JV, CT or RF and stores it. A blank type stays JV. A bad type is reported on the Voucher type column. |
| GSTIN | A new customer, supplier, branch GSTIN or counter GSTIN must have a valid check character. An existing GSTIN that is left unchanged can still be saved. |
| Not changed | ACCESS_SCOPE and OPERATIONAL_SCOPE stay off. Six levels unchanged. No live data. |
| Checks | API: date 2025-06-15 with year 2627 returns 409 `date_outside_working_year`; the same date with year 2526 returns 201. UI on 3016: invoice date min/max follows 2026-27 and 2025-26; a bypassed date is refused by the server. CI on `489a437`: Backend failed because `lib/fiscal-year.test.ts` had no owner; Frontend failed because voucher tests had no working year. Local after the fix: `go test ./internal/archcheck`, frontend lint, typecheck, 601 tests. Customer and supplier import keep the retry key already on main, and still refuse a GSTIN with a bad check character. CI on `5a2d2a5`: Backend failed because setup and the G7 branch edit still used a GSTIN with a bad check character. Those fixtures now use a valid check character. |
