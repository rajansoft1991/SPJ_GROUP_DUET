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
{"branchId":"...","asOf":"2026-06-15","purpose":"sale","rows":[{"itemId":"...","itemCode":"BHITEM","itemName":"Synthetic goods","unit":"NOS","productId":null,"productCode":null,"manufacturerId":null,"linked":false,"quantity":"10","negativeOpen":false}]}
```

| Purpose | Rows returned |
|---|---|
| `inward` | Every active goods item, including zero. |
| `sale` | Positive quantity, or a non-positive quantity only when the linked product, the company and the branch all allow negative stock. An unlinked item is never negative-open. |
| `transfer` | Positive quantity only. A transfer cannot fabricate stock. |

A named manufacturer is the linked product's manufacturer. An unlinked item has `manufacturerId` null and is not mixed with another item.

Errors: `validation` (422) for a bad filter, `not_found` (404) for a branch the caller cannot see, and the existing stock-ledger permission for the route.

Pack conversion, loose-sale close and base-unit assignment are not this read. They stay separate audited stock actions.
