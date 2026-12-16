# B02 known defects (pre-existing, for the owner's decision)

Found or confirmed by the F07 regression suite. Each one reproduces on the pre-B02 baseline
`b0bbb3862084b7b5503113d5cbd46477f47ca247` as well as on the B02 candidate, so none is a B02
regression. None is fixed in B02, because each changes business behaviour outside F07–F11. Synthetic
data only; the tests keep reproducing them, so a later fix will show in the regression results.

## D1 · Head office reason counts bytes, not letters (observation #33)

- **Reproduce:** `TestPR33_ExplicitHeadOfficeSafeguards` sends a 149-letter Hindi reason (409 bytes in
  UTF-8) with a head office change. The API refuses it as over 300 characters (422 `validation`).
- **Cause:** `backend/internal/admin/headoffice.go` checks `len(in.Reason) > 300`, which counts bytes.
  Devanagari letters take three bytes, so a Hindi reason is limited to about 100 letters. The same
  pattern is in `internal/hr/payroll.go` and `internal/manufacturing/orders.go`.
- **Impact:** a user who writes the reason in Hindi is refused well before 300 letters. English is not
  affected. Nothing is saved wrongly; the change is refused.
- **Decision needed:** whether to count letters (runes) instead, in a later batch.

## D2 · Counter sale numbers too long for the e-invoice portal (POS-NUMBER)

- **Reproduce:** `TestPR23_CounterSaleEInvoice` makes a counter sale at a branch with a five-letter code.
  Its number has the form `CODE/CYYYY/NNNNN`, 17 characters, and e-invoicing it is refused (422) because
  the portal takes at most 16. Three- and four-letter branch codes work.
- **Impact:** B2B counter sales at a branch whose code has five or more letters cannot be e-invoiced.
- **Decision needed:** keep branch codes to four letters for e-invoicing branches, or change the
  numbering in a later batch.

## D3 · Stock transfer numbers too long for the e-way bill portal (TRANSFER-NUMBER)

- **Reproduce:** `TestPR12_SandboxEInvoiceAndEWayBill` makes an inter-state transfer from a branch with
  a four-letter code. Its number has the form `CODE/TI/YYYY/NNNN`, 17 characters, and the e-way bill is
  refused (422). A three-letter code works.
- **Impact:** inter-state transfers over the e-way bill threshold from a branch whose code has four or
  more letters cannot get an e-way bill.
- **Related:** branch codes may have 2 to 10 characters (`internal/admin/company.go`), so other series
  built as branch code plus a suffix can also pass 16 characters at long codes.
- **Decision needed:** a branch code length rule, or numbering that fits the portal limit, in a later batch.

## Not reproduced

- **#35 slow Units save:** four parallel creates of one code made one row and three refusals; two
  simultaneous edits gave one success and one 409. `TestPR35_UnitsWithHistoryAndConcurrentSaves` keeps
  checking this.
