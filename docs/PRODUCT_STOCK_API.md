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

`GET /inventory/godown-stock?branch=&asOf=` returns each goods item at one branch. Until stock moves carry a godown, the quantity is unassigned and the branch total is unchanged.
