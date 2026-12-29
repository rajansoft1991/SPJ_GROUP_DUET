# Field catalogue of the View Lists and registers (Duet D2.6, T-standards)

Owner: Duet. Each register lists here the fields its screen shows, the filters and sorting it
takes, and the fields its export writes.

T24: Common master and voucher forms, lists and this catalogue read labels and order from
`frontend/src/lib/fields.ts`. An eligible field added, removed or reordered there changes every
surface that shows it. Required fields stay on the form. A field definition grants no right.
Covered screens: customers, suppliers, items, units, product catalogues, reference catalogues,
sales invoices and purchase bills.

| Covered list | Columns from the shared definitions |
|---|---|
| Customers | Customer, GSTIN, State, Credit, Approved invoices, Status |
| Suppliers | Supplier, GSTIN, State, Credit, Approved bills, Status |
| Items | Item, Kind, Sale price, Purchase price (cost right only), GST, On hand, Status |
| Units of measure | Code, Name, Measures, Items here, Status |
| Product catalogues | Code, Name, Product group or Pack where the catalogue has one, Status |
| Reference catalogues | Code, Name, Under where the catalogue has a parent, Type and capital for a state, Short code and LGD for a district, Status |
| Sales invoices | Number, Date, Customer, Branch, Taxable, GST, Total, Status |
| Purchase bills | Bill no., Booked, Supplier, Branch, Taxable, GST, Payable, Due, Status |

The export is the server's own: CSV by default, XLSX with `?format=xlsx` (the same rows, permission check, audit and file name), and Print prints the screen as it stands. Rows: 5, 10, 15, 20, 25, 50, 100, 500, Custom (1 to 500) and All. All answers every row on one page, up to 10,000, and the screen says when a list is longer. Lists default to the current quarter; dates of a list never pass today.

## Common to every register

| Part | Fields |
|---|---|
| Filters | Period preset or From and To, Date Reset (financial year, then quarter), Branch (only those the user may see), Search |
| Audit columns in exports | Created by, Created at, Updated by, Updated at |
| Rights | View to list; Download to export CSV or XLSX; Print needs no more than View |
| Not in any export | Passwords, tokens, raw Aadhaar, full card or bank account numbers |

## Sales invoices (`/sales/invoices`)

| Screen columns | Number, Date, Customer, Branch, Taxable, GST, Total, Status |
|---|---|
| Sort | Number, Date, Customer, Total |
| Export fields | Invoice number, Status, Invoice date, Due date, Customer, Customer GSTIN, Place of supply, Branch, Taxable value, CGST, SGST, IGST, Round off, Total, Reference, Quantity, audit columns |

## Purchase bills (`/purchase/bills`)

| Screen columns | Bill no., Booked, Supplier, Branch, Taxable, GST, Payable, Due, Status |
|---|---|
| Export fields | As sales invoices, with Supplier and Supplier GSTIN and the supplier's bill number |

## Quotations, sales orders and purchase orders (`/sales/quotations`, `/sales/orders`, `/purchase/orders`)

| Screen columns | Number, Status (Draft, Approved, Open, Converted, Cancelled), Date, Valid until or Delivery by, Party, Branch, Total |
|---|---|
| Sort | Number, Date, Party, Total |
| Tabs | All, Draft, Approved, Open, Converted, Cancelled, with counts |
| Export fields | Number, Status, Date, Valid until or Delivery by, Customer or Supplier, its GSTIN, Place of supply, Branch, Taxable value, CGST, SGST, IGST, Round off, Total, Reference, Quantity, audit columns |

## Journals (`/finance/journals`; also Contra CT and Refund RF)

| Screen columns | Date, Number, Type, Branch (or Company common), Narration, Status, Amount |
|---|---|
| Sort | Date, Number, Amount |
| Export fields | Date, Number, Type, Status, Branch, Narration, Account code, Account, Party, Debit, Credit, Line note, audit columns (one row per line) |

## Payments and receipts (`/finance/payments`)

| Screen columns | Date, Number, Type, Party, Account, Mode, Status, Amount, Unallocated |
|---|---|
| Sort | Date, Number, Amount |
| Export fields | Date, Number, Type, Status, Branch, Party, Account, Mode, Cheque or UTR, Amount, Allocated, Unallocated, audit columns |

## Consolidated report (`/g/{group}/reports/consolidated`)

| Filters | Companies of the group, branches of each, lines of business, From, To |
|---|---|
| Screen and export fields | Company, Branches, Sales, Purchases, Receivable as on To, Payable as on To, Notes; Total of included figures with the count not included |
| Rules | A figure outside the user's rights, a chosen branch outside them, or receivable and payable under a line-of-business filter, is "Not included", never 0. The export uses the snapshot key of the report on screen and is audited in each company |

## Universal masters lists (catalogues, group ledgers, godowns, cost centres)

| Screen columns | Code, Name, parent where the catalogue has one, Active, Updated |
|---|---|
| Filters | Search, Active or all; the group April–March calendar for dates, whichever companies are chosen |
| Export fields | The screen columns and the audit columns |

## Party details

| Part | Fields |
|---|---|
| Identity | Website, TAN, PAN check (not checked, verified, failed) with source and date |
| Addresses | Purpose, lines, State, District, Block, Village or town, PIN, primary per purpose |
| Contacts | Name, role, Mobile 1, Mobile 2 to 4 and email (shown only when added), WhatsApp, landline |
| Documents | Shared identity attachments: JPEG, PNG or PDF up to 100 KB, link valid 30 days |

## Product stock settings

| Part | Fields |
|---|---|
| Switches | Allow Negative Stock and Allow Loose Sale (stock contract endpoints), Manufacturer Required; each with a reason |
| Manufacturers | Manufacturer, packs it is sold in (packs must measure the product's unit) |

## Voucher line fields kept on save and reopen (Duet D2.4 and D2.5, 27 Dec 2026)

| Voucher | Line fields beyond item, quantity and rate |
|---|---|
| Sales invoice | `challanLineNo` and `godownId` (a line that bills a delivery challan line), `manufacturerId`, `packId`; the invoice keeps `challanId` |
| Purchase bill | `receiptLineNo` (from a goods receipt), `manufacturerId`, `packId` |
| Stock document (transfer, adjustment) | `godownId`, `manufacturerId`, `packId` |
| Delivery challan (`/sales/delivery-challans`) | Screen columns: Number, Date, Branch, Customer, Status; `/billable` per line: Quantity, Billed, In drafts, Remaining |
| Godown stock (`/inventory/godown-stock`) | Item, Godown (or Not placed), Quantity, as on a date |
