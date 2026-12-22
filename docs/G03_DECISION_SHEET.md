# Group 03 · Decision sheet

Status: Rajan's decisions of 2026-12-21 are recorded here. Live numbering stays on the current formats until an owner sets a cut-over date. No cut-over date is approved. `00057` locks a filed GST period per company and GSTIN, keeps the filing snapshot, and refuses a financial-year start change after transactions. A correction needs an approved row with a reason. No filing screen and no portal action were added. No live GST provider was called. Product settings stay on hold.

Historical source of this sheet: main `f2dafdc551f8d645a9bc3904adc99505e2e15cde`. That source line is kept as history. The integrated draft now includes main `d90b096cd6a618b9bd9cd28fad1dc67111f6a28c`.

## 03.1 Numbering

Today each series is per company, branch, document type and fiscal year. Approval takes the next number under a row lock. Issued numbers are not reused.

| Document | Format today | Example on a 4-character branch | Length |
|---|---|---|---|
| Sales invoice | `BRANCH/FY/NNNN` | `HOMB/2627/0001` | 14 |
| Credit note | `BRANCH/CN/FY/NNNN` | `HOMB/CN/2627/0001` | 17 |
| Debit note | `BRANCH/DN/FY/NNNN` | `HOMB/DN/2627/0001` | 17 |
| Inter-state transfer | `BRANCH/TI/FY/NNNN` | `HOMB/TI/2627/0001` | 17 |
| POS sale or return | `BRANCH/C FY/NNNNN` or `R` | `HOMB/C2627/00001` | 16 |

`HOMB/CN/2627/0001` and `HOMB/DN/2627/0001` are 17 characters, not 16. The e-invoice and e-way bill payload accepts 1 to 16 characters.

Final internal voucher standard, not yet activated. A private design target of 1 April 2027, by document date, is not live activation. Live activation stays disabled: `CutoverDate` is empty, and there is no release approval.

- 4-character branch, 2-character type, 4-character fiscal year, 6-digit serial.
- Exactly 16 characters. No separators.
- Example: `HOMBJV2627000001`.
- Each company, branch, type and fiscal year has its own sequence.
- The fiscal year starts on 1 April.
- The serial is left-padded: `000001`, `000010`, `001000`, `100000`, `999999`.
- Warn before exhaustion, then refuse the next issue. No wrap, reuse, truncation or duplicate.
- Issued numbers, cancelled references and old lookups stay. The 4-character branch lock stays.
- An incompatible legacy code is reported. It is never silently shortened.
- Only new issues after an explicit owner-set cut-over use this format. Mid-year cut-over keeps the existing sequence continuity.
- The supplier's own invoice number stays separate and unchanged.

Type registry:

| Code | Series |
|---|---|
| SI | Sales invoice |
| PI | Internal purchase bill |
| CN | Credit note |
| DN | Debit note |
| ST | Stock transfer |
| PS | POS sale |
| PR | POS return |
| RC | Receipt |
| PY | Payment |
| JV | Journal voucher |

Other existing series, mapped without a new module:

| Code | Series |
|---|---|
| QT | Quotation |
| SO | Sales order |
| PO | Purchase order |
| GR | Goods receipt |
| SA | Stock adjustment |
| SR | Transfer receipt |
| YE | Year-end closing |
| PD | Production order |
| PL | Payroll run |
| SE | POS session |

Future internal vouchers use the same 16-character standard.

## 03.2 GST period

Annual closing already locks posting and cancellation on or before the closed year. A filed GST period is a separate lock, per company and GSTIN. The filing snapshot and its audit history stay. A silent back-date, edit, cancellation or other change that would alter filed figures is refused. A correction needs an authorised approval, a reason and an audit trail. Filed history is not edited. A financial-year boundary cannot change after the company has transactions. Statutory treatment and portal actions stay with the tax adviser.

## 03.3 Notes and HSN

A value-only credit or debit adjustment changes value and does not change stock quantity. A return of goods changes both stock and accounting. Existing controls stay, and a document must not move stock twice. Price and other notes already set stock quantity to zero. The GST HSN query still reads the note line quantity for every posted note; changing that tax calculation is not approved here. A zero-quantity value line stays closed, because note value is still quantity times rate and that tax calculation is not approved to change. Held stock and product policies stay unchanged. The GST report still groups branches by state and shows the first GSTIN in that state. The filed-period lock is per stored GSTIN. Two GSTINs in one state are not split by that report.

## 03.4 Adviser examples

GST, TDS, PF, ESI and related statutory rules need qualified adviser confirmation first. Rates, if later configured, are effective-dated. No rate is assumed here, and no live provider is called.

Examples for the adviser, using only the current books:

- an intra-state invoice and its credit note
- an inter-state invoice
- a payment with TDS, if the adviser wants that register reviewed

## 03.5 Fulfilment

Partial delivery against one order, with pending quantity tracking, is approved for future planning only. No fulfilment module is started in this batch.

## Holds

Product Master, negative stock, Stop Billing, B06, F35 and PR #46 stay on hold. No cut-over date is set. Live numbering stays on the current formats. PR #48 is merged, and this branch keeps `00054`. PR #49 is merged in main `f37c273f44a92108554fa56c962c3fc15d318269`, and this branch keeps `00055` and `00056` from that main. PR #53 is merged in main `d90b096cd6a618b9bd9cd28fad1dc67111f6a28c`, and that main is integrated into this draft. Migrations on this branch are `00054`, `00055`, `00056`, `00057`, `00058` and `00059`, in that order. The GST report still groups by state and shows the first GSTIN in that state. The HSN query still reads note line quantity for a price note. Requester, approver and executor are not separated.
