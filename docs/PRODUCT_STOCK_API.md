# Product-stock read contract

Cursor owns this read. Duet owns catalogues and screens. This file is the request, response and error contract.

`GET /api/v1/c/{companyID}/inventory/product-stock`

| Query | Rule |
|---|---|
| `branch` | Required. One branch of the company that the caller may see. |
| `asOf` | Optional date `YYYY-MM-DD`, not after today in IST. Default today. Quantity is the sum of stock moves on or before that date. |
| `purpose` | Required. `inward`, `sale` or `transfer`. |

Response:

```json
{"branchId":"...","asOf":"2026-06-15","purpose":"sale","rows":[{"itemId":"...","itemCode":"BHITEM","itemName":"Synthetic goods","unit":"NOS","productId":null,"productCode":null,"manufacturerId":null,"linked":false,"quantity":"10","negativeOpen":false,"packedPacks":"0","looseQty":"10","allowLooseSale":true}]}
```

| Purpose | Rows returned |
|---|---|
| `inward` | Every active goods item, including zero. |
| `sale` | Positive quantity, or a non-positive quantity only when the linked product, the company and the branch all allow negative stock. An unlinked item is never negative-open. |
| `transfer` | Positive quantity only. A transfer cannot fabricate stock. |

A named manufacturer is the linked product's manufacturer. An unlinked item has `manufacturerId` null and is not mixed with another item.

Errors: `validation` (422) for a bad filter, `not_found` (404) for a branch the caller cannot see, and the existing stock-ledger permission for the route.

`quantity` is the stock on the as-of date. `packedPacks` and `looseQty` are the current confirmed split of that item at the branch. With no conversion yet, packed is 0 and loose equals the current quantity. A new product starts with Allow Loose Sale No. Products that already existed when the column was added keep Yes.

`POST /inventory/pack-conversions` confirms `classify` or `break` for a whole pack quantity. It needs the adjustment create right, an open adjustment category, and one request identity. The same identity returns the saved conversion. Total quantity and value do not change. `GET /inventory/pack-conversions` lists the immutable history.

`PUT /masters/products/{id}/loose-sale` turns Allow Loose Sale off only when every company and branch of the group has zero loose stock of that product. The same refusal applies to every other settings write of that column. While it is off, a sales invoice or counter sale of that product is refused unless every line is a whole number of packs and the branch has those packs.

`GET /inventory/godown-stock?branch=&asOf=` returns each goods item at one branch, split by godown when a move names one. Unassigned quantity stays on its own row. The rows add up to the branch total.

`GET /inventory/maker-stock?branch=&asOf=` returns the branch balance by item, manufacturer and pack on that date. Optional `godown` narrows the same split. A move with no manufacturer is `unassigned`. The rows add up to the branch total. Older unnamed moves stay unnamed. The outward picker reads this split for the chosen branch and applicable godown. Inward still uses product-stock so zero-stock items stay listed. Unassigned stock is shown separately and is never given to a manufacturer.

`GET /sales/delivery-challans` lists challans the caller may see. `POST /sales/delivery-challans` needs branch, customer, date and lines, and a request identity. Create and approve check billing hold first, then stock. `GET /sales/delivery-challans/{id}` returns the lines. Approval issues prefix `DC` and moves stock. A sales invoice with `challanId` and each line's `challanLineNo` bills that challan and does not move stock again. Approval locks the challan and returns 409 `challan_overbilled` when the quantity already billed plus this invoice exceeds the challan line.

`GET /inventory/godown-transfers` lists transfers. `POST /inventory/godown-transfers` needs branch, date, `fromGodownId`, `toGodownId` and lines, and a request identity. It is refused until godown masters exist. `GET /inventory/godown-transfers/{id}` returns the lines. Approval issues prefix `GT` and leaves the branch quantity unchanged.

An adjustment, transfer, challan or invoice line may send `godownId`. Once an item has stock in a godown, an outward line must name the godown.
