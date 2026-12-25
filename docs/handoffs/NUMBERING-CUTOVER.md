# Numbering, books from 2008, and VAT before GST

Current developer: CURSOR since 2026-12-25. Rajan asked on 25 December 2026 to push the ready work.

| Field | Record |
|---|---|
| Assignment | Rajan, 25 December 2026: no cut-over date; entries from 2008; 16-character format from the start; rewrite issued numbers; VAT before 1 July 2017 and GST from that day. |
| Branch | `cursor-scope-flags-enforce-9bfb`, rebased onto main `5a508d0`. Migrations are `00080` negative stock, `00081` voucher rewrite, `00082` VAT accounts, after main's `00079`. |
| Numbering | `codes.CutoverDate` is empty. A four-character branch issues the 16-character format for every new document, including dates from 2008. Migration `00081` rewrites issued numbers on those branches and keeps the old number in `voucher_number_rewrites`. A branch whose code is not four characters, and company-common `CO`, stay on the current series. Filed GST snapshots are not edited. |
| Dates | Document dates before 1 January 2008 are refused. The old three-year window is gone. |
| Tax | A document dated before 1 July 2017 charges VAT within the state and CST to another state. The line rate already on the document is the VAT or CST rate. From 1 July 2017 the same documents charge GST. E-invoice, e-way bill and GSTR cover GST dates only. A branch transfer to another state before 1 July 2017 is a stock movement: no GSTIN and no tax invoice. GST in India began on 1 July 2017, not 2015. |
| Years | Any financial year from 2008 can be started. The year selected on screen does not bind the entry date. A closed year stays locked. |
| Not changed | No live server, `.env` or production data was changed. F95 HOLD. |
| Checks | Full `go test ./cmd/api` passed on disposable PostgreSQL, including VAT on 30 June 2017, GST on 1 July 2017, and a pre-GST interstate transfer without a GSTIN. `go test ./internal/inventory ./internal/pos ./internal/tax` passed. Readiness passed on a rebuilt API. Frontend typecheck and 599 frontend tests passed. `gofmt` is clean. CI on `1ba288d`: Backend failed `TestF58SharedIdentity` and `TestUnitSharedAcrossCompaniesYearsAndBranch` because the test read the year from a slash-separated number. Regression failed on the baseline because the candidate test treated every four-character branch as the 16-character series. Both tests now read the number the API issued. |
