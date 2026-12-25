# Financial-year entry gate

Current developer: CURSOR since 2026-12-25. Draft until Rajan asks to finalise.

| Field | Record |
|---|---|
| Assignment | Rajan, 25 December 2026: after login, entry needs company, branch and financial year; a voucher date outside the chosen year must not save. |
| Branch | `cursor/fy-entry-gate-9bfb`, from `cursor-scope-flags-enforce-9bfb` at `390da06`. |
| Rule | When `X-Fiscal-Year` is sent, `ledger.CheckYear` refuses a date outside that year (`date_outside_working_year`). A request that omits the header still uses the started-year and closed-year rules, so existing API callers keep working. The screen always sends the header once a year is chosen. |
| Dates | Credit notes, debit notes, production orders, transfer receipts and expense allocations refuse a date before 1 January 2008. |
| Journals | Import accepts `Voucher type` JV, CT or RF and stores it. A blank type stays JV. |
| Not changed | ACCESS_SCOPE and OPERATIONAL_SCOPE stay off. Six levels unchanged. No live data. |
| Checks | Pending on this draft. |
