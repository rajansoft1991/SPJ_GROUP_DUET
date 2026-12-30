# T21, T40 and T50: party aliases, dated tax references and party snapshots

Built on draft #124, 28 December 2026. Migrations `00105_party_aliases`, `00106_tax_reference_rules` and `00107_document_party_snapshots`.

## T21 · Party alias review

Masters > Parties > **Alias review**, or **Aliases** on one party. An alias is another name to search an active, approved group party by.

- Rights reuse `master.party`. A group alias needs Edit given at the group to propose and Approve given at the group to decide. A company alias needs Edit or Approve across that company.
- The proposer cannot approve or reject. Rejecting and retiring need a reason. Every step is audited.
- Duplicates of any party's legal or trade name, or of a visible pending or approved alias, are refused. PAN, GSTIN and Aadhaar-like values are refused.
- A company alias and its audit stay in that company. A group alias proposal does not look at company aliases, so it cannot reveal them; inside a company its own approved alias of a name wins over a group alias of the same name.
- Approved aliases widen search on parties, customers, suppliers and the customer and supplier pickers of invoices, bills, orders and payments.
- No party is merged, no PAN or GSTIN moves, no ledger migrates and no document is rewritten.

## T40 · Dated GST and TDS references (MASTER-03)

Masters > HSN and SAC codes and Masters > TDS sections each show **Dated tax references**.

| Kind | Effect |
|---|---|
| GST slab validity | From a slab's first window on, a document may use that slab only inside one of its windows. |
| HSN/SAC default rate | The invoice, bill and order forms offer this rate when an item with that code is picked. |
| Dated TDS rate | The payment form suggests this rate and threshold; a blank rate on save takes it. |

- Readers need `master.tax_reference` View. Only a super admin with Create or Edit changes a reference. Each reference names its approved source. A saved reference is only given another last day or withdrawn, with a reason and an audit entry.
- Resolution date: sales invoice date, supplier invoice date on a purchase bill, order or quotation date, payment date, and the sale day at POS.
- Overlapping active references for one code are refused by the database. A reference whose catalogue entry is inactive, or an HSN default whose slab is out of effect, is refused as ambiguous.
- Drafts are checked again at approval. Posted documents keep their amounts, rates and deductions.
- A change that reaches a closed financial year of any company of the group, or for GST a filed GST period, is refused.

### Still needing owner or accountant approval

- **Opening data.** No dated rate is seeded. Until approved references are entered, the existing GST slabs and TDS sections apply as before.
- **HSN defaults.** The dated HSN rate is a default on the forms. The server does not force it on a line, because the catalogue states that the rate used on a bill stays the item's own. Whether it should be binding is undecided.
- **POS.** POS keeps the item's own rate and only refuses a slab out of effect or an ambiguous reference.
- **TDS.** The dated rate stays a suggestion. Thresholds are shown as text and are not computed. Only the sections the payment screen already offers can have dated rates.
- **Slab windows.** A slab stays available before its first window. Retiring a slab from a past date needs an approved window before that date.
- **Notes.** Credit and debit notes keep the source document's rates.
- **Out of scope.** TCS (MR-TAX-05), new GST slabs, pre-GST tax and filing rules are unchanged and need separate approval.

## T50 · Party contact and address snapshots

| Route | Snapshot |
|---|---|
| Quotations, sales and purchase orders, sales invoices, purchase bills, imports | The company account's name, GSTIN, address, email and phone, plus the linked group party's addresses and contacts. |
| Quotation to order, order to invoice or bill, order to goods receipt, receipt to bill, credit and debit notes | The source document's snapshot, also when the linked draft is edited for the same account and GST registration. |
| Delivery challans | Saved on creation. An invoice made from the challan keeps it while GSTIN and state are unchanged. |
| Payments and receipts | Saved on creation; print and the TDS register use saved values. |
| POS sales with a buyer GSTIN | Saved on sale; the e-invoice reads it. |

- Only group party addresses and contacts valid on the voucher's own date are saved, with both `valid_from` and `valid_to` included. A backdated voucher never takes an entry whose validity starts later.
- The database refuses any change to a snapshot after the document leaves draft.
- Detail and print screens and the invoice PDF show the saved details.
- Group party addresses and contacts are shown only to readers with `master.party` View in that company. Others see them as withheld.
- Documents saved before this change keep their values and are marked legacy. Nothing is back-filled. Legacy payments and POS sales keep their earlier fallback to the master.
- Editing an ordinary draft takes the master's current details, as before.
- Journals, ledgers and grouped reports still name parties from the ledger.
