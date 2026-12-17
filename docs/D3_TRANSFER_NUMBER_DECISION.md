# D3 · Transfer numbers and the e-way bill portal · decision proposal for Rajan

Status: **open, not fixed in B04.** Numbering is unchanged. The inter-state stock transfer e-way bill
workflow is **blocked for operational rollout** from any branch whose code has 4 characters (every new
branch after CODE-LOCK-01), and from any branch once its transfer counter passes 9999.

## What happens today (executable evidence)

Number format (`backend/internal/inventory/docs.go`, approve): `BRANCH/TI/FY/NNNN`, for example
`MH04/TI/2627/0001`. The series is per company, branch, document type and fiscal year; the next number is
taken under a row lock on `number_series`, so concurrent approvals get no gaps or repeats. `stock_docs`
refuses a repeated number in one company (`UNIQUE (company_id, doc_no)`). The portal takes a document
number of 1 to 16 characters (`internal/einvoice/payload.go`), and the e-way bill request refuses a longer
one before any provider call.

`TestD3TransferNumbers` (`backend/cmd/api/d3_transfer_number_db_test.go`, synthetic data, local sandbox
provider, no portal call):

| Case | Number | Length | Expected and actual |
|---|---|---|---|
| Legacy 3-character branch `MH3` (made under the old rule) | `MH3/TI/2627/0001` | 16 | E-way bill made; the number on the transfer, the e-way bill row and the request payload is identical |
| New 4-character branch `MH04` | `MH04/TI/2627/0001` | 17 | 422 `validation` on `number` ("up to 16"); no e-way bill row; transfer and counters unchanged |
| `MH3` after a synthetic counter reaches 10000 | `MH3/TI/2627/10000` | 17 | Same known 422 (number 9999 still fits at 16) |

Any other answer fails the test as unexpected. The CI regression run (`internal/regression/edocs_test.go`,
`TestPR12_SandboxEInvoiceAndEWayBill`) now asserts the same known refusal for its 4-character branch and
fails if the refusal stops or changes.

## Proposal (for a later batch, after Rajan's decision)

Keep CODE-LOCK-01 (4-character codes stay locked), keep every issued number and counter, no truncation,
no renumbering of old documents, no live portal call.

1. **Format for new inter-state transfer numbers only:** drop the separators that carry no information,
   `BRANCHTIFFNNNNN`, for example `MH04TI262700001` (15 characters: 4 + 2 + 4 + 5). A 5-digit sequence
   gives 99,999 per branch per year. Old numbers stay as issued; the new format starts at a fiscal year
   boundary or at a cut-over date Rajan picks, never mid-series without a record.
2. **Length at rollover:** the format reserves a fixed width. If a branch reaches 99,999 in one year the
   approval is refused with a clear message before any number is used, instead of producing a longer
   number. A test covers 99,999 and 100,000.
3. **Uniqueness across series:** the `TI` marker keeps transfer invoices apart from other series; the
   existing `UNIQUE (company_id, doc_no)` still guards the whole company, and a test checks that the new
   and old formats can never produce the same text.
4. **Concurrency:** unchanged mechanism (row lock on `number_series`); the test runs parallel approvals and
   checks no gap or repeat.
5. **Old records:** issued numbers, e-way bills and counters are never rewritten. A future-only
   numbering change does not help a transfer already approved with a 17-character number: that number
   still fails the portal's length rule, so this system cannot make its e-way bill, now or after the
   change. Such transfers need a separate decision (for example a business procedure agreed with the
   tax adviser); this proposal does not claim any portal workaround, manual or otherwise, because none
   has been verified. A read-only report lists them for that decision.
6. **Retry:** a refused e-way bill writes nothing and the transfer keeps its number. Retrying helps only
   when the refusal was for something that can change (for example a provider that did not answer)
   and the transfer number itself is valid (16 characters or fewer): the same number is sent again and
   retry never issues a new number. A retry of a transfer whose number is over 16 characters is refused
   again for the same reason and is not offered as a fix.
7. **Same number on both:** the test asserts the accepted number is identical on the transfer, the e-way
   bill row and the request payload.

Alternatives Rajan may prefer: a short numeric branch alias used only in document numbers, or a
company-wide transfer series. Both need the same seven checks.
