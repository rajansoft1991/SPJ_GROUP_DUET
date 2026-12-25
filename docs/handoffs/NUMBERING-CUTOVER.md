# Numbering, books from 2008, and VAT before GST

Current developer: CURSOR since 2026-12-25. Local draft. Do not push until Rajan says to push.

| Field | Record |
|---|---|
| Assignment | Rajan, 25 December 2026: no cut-over date; entries from 2008; 16-character format from the start; rewrite issued numbers; VAT before 1 July 2017 and GST from that day. |
| Branch | `cursor-scope-flags-enforce-9bfb`. Local only. |
| Numbering | `codes.CutoverDate` is empty. A four-character branch issues the 16-character format for every new document, including dates from 2008. Migration `00081` rewrites issued numbers on those branches and keeps the old number in `voucher_number_rewrites`. A branch whose code is not four characters, and company-common `CO`, stay on the current series. Filed GST snapshots are not edited. |
| Dates | Document dates before 1 January 2008 are refused. The old three-year window is gone. |
| Tax | A document dated before 1 July 2017 charges VAT within the state and CST to another state. The line rate already on the document is the VAT or CST rate. From 1 July 2017 the same documents charge GST. E-invoice, e-way bill and GSTR cover GST dates only. |
| Years | Any financial year from 2008 can be started. The year selected on screen does not bind the entry date. A closed year stays locked. |
| Not changed | No live server, `.env` or production data was changed. F95 HOLD. |
| Checks | Pending local tests on this draft. |
