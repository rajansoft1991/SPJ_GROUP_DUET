# Contract for Duet PR #121

Cursor owns posting, stock checks, numbering and this contract. Duet owns #121 screens. Main is at migration `00090`. Neither #121 nor #122 is applied.

## Migrations

| Owner | Versions | Rule |
|---|---|---|
| Applied on main | `00001`–`00090` | Do not edit. |
| #122, keep | `00091`–`00097` | Unapplied. Cursor negative-stock columns, voucher categories, allocation events, identity attachments, pack conversion, intercompany pairs, delivery challan and godown moves. |
| #121, renumbered | `00098`–`00102` | Unapplied. #121 now keeps Cursor `00097_delivery_godown.sql` and its own files are reference catalogues, party contacts, product stock settings, godowns and cost centres, group ledgers. |

Merge #122 before #121. Keep Cursor `00097_delivery_godown.sql`, including `sales_invoice_lines.challan_cost`. #121 head `c236042` still carries the earlier `00097` without that column, because it merged #122 `1a0ddd6`. The merge of the current heads keeps this branch's `00097`. Final schema after both is `00102`. A cancellation returns quantity and cost to the original move's godown.

`allow_negative_stock` on products, companies and branches is owned by #122 `00091`. The renumbered Duet product-settings migration must use `ADD COLUMN IF NOT EXISTS` and must not reset saved values.

`allow_loose_sale` is owned by #122 `00095`. Existing products stay Yes. A new product defaults to No. Duet must not add the column again.

Party files use `identity_attachments` and these routes only:

- `POST /masters/parties/{partyID}/attachments?filename=` raw JPEG, PNG or PDF, at most 100 KB. Raw Aadhaar is refused. Needs party edit.
- `GET /masters/parties/{partyID}/attachments` needs party view.
- `GET /masters/parties/{partyID}/attachments/{attachmentID}` needs the current right and expires after 30 days.

Do not keep a second party-attachment table or a second route on the same path.

## Product rules

Negative stock on a sale needs the product, the company and the branch all Yes. A missing flag or an unlinked item is No. Billing hold runs before the stock check.

`PUT /masters/products/{id}/loose-sale` and every other write of `allow_loose_sale` refuse to turn it off while any company or branch still has loose stock of that product.

## Group ledger

When `group_ledger_open` exists, journal and payment create, edit and approve refuse an account whose group ledger is closed for that company and branch. The shared posting engine applies the same hold. Code `ledger_closed`. A posted entry and its reports stay readable. Cancellation still reverses what was posted. Duet screens use this code and do not invent a second hold.

## Reads Duet can call

| Screen | Route | Check |
|---|---|---|
| Product selection | `GET /inventory/product-stock?branch=&purpose=inward\|sale\|transfer&asOf=` | One visible branch. Sale hides a non-positive unlinked item. |
| Loose conversion | `POST /inventory/pack-conversions` | Adjustment create, request identity, total quantity unchanged. |
| Godown stock | `GET /inventory/godown-stock?branch=&asOf=` | Branch total. Unassigned until a move names a godown. |
| Historical ageing | `GET /reports/receivable-ageing?asOf=` and payable | `asOf` from 1 January 2008, not after today. A later receipt does not change an earlier balance. |
| Protected export | `GET /reports/receivable-ageing/export` and the other report exports | Download right. Audited. |
| DC | `GET/POST /sales/delivery-challans`, `GET /sales/delivery-challans/{id}`, approve, cancel, then invoice with `challanId` and `challanLineNo` | Series `sales.delivery_challan`, prefix `DC`. Create and approve check billing hold first, then stock. Approval moves stock. The linked invoice does not move stock again. Invoice approval locks the challan and refuses `challan_overbilled` when already billed plus this invoice exceeds a challan line, including duplicate lines and concurrent approvals. Partial bills take a share of the challan cost; the last quantity takes the remainder, so full billing clears Goods Delivered to the original challan cost. Cancel reverses that stored share and returns the quantity and cost to the godown the challan took them from. A billed challan cannot be cancelled first. |
| GT | `GET/POST /inventory/godown-transfers`, `GET /inventory/godown-transfers/{id}`, approve | Series `inventory.godown_transfer`, prefix `GT`. Same branch, two godowns. Approval checks the source godown and item together, including repeated lines. Concurrent approvals of the same quantity cannot both pass. Refused until `godowns` exists. Branch quantity stays the same. |
| Branch transfer | Existing `/inventory/transfers` | Same-state print stays the branch delivery challan, series `ST`. Interstate stays `TI`. Those prefixes are unchanged. |

Manufacturer and pack masters stay on #121. The product-stock row returns the product's manufacturer id when the item is linked.

When #121 lands, `ownership.json` must list the inventory and stock-engine reads of `godowns`. Party files stay on the protected routes above. Duet's JSON attachment upload is not kept.
