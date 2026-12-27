# Maker and pack stock

| Field | Entry |
|---|---|
| Assignment | Rajan, 27 December 2026: Inventory batch. Manufacturer and Pack stock on branch and godown. Draft PR from main. Duet wires the picker after the shared API is ready. Rajan merges. No deploy. |
| Branch | `cursor-maker-pack-inventory-9bfb`, from main `4acfc1406a33a6147b0d11b3ae2f6e95bf08fd0e` (#121 merged). Remote branch `cursor` blocks `cursor/...`, so this branch uses the same exception as #119, #122 and #124. |
| Migration | `00103_maker_pack_stock.sql` |
| Current developer | Cursor |

Stock moves store `manufacturer_id` and `packing_size_id`. Receipt, dispatch, transfer and reversal copy that pair. Older unnamed moves stay Unassigned. Outward posting checks that same pair at the branch and, when named, at the godown. Branch and godown totals stay the sum of every move. Pack classify and open change packed and loose only for that pair. Billing hold still runs before stock. Negative-stock flags and a valid override still decide whether a sale may go below zero. A linked challan invoice moves no stock again.

`GET /inventory/maker-stock?branch=&asOf=` returns the branch balance by item, manufacturer and pack. `godown` narrows that split. Unnamed stock is `unassigned`. The rows add up to the branch total.

Proof: `TestMakerPackStock` (two manufacturers, different packs, transfer, cancel, two outward requests at once, linked challan invoice moves no stock again, unnamed stock, branch and godown reconcile, pack opening). `TestNegativeStockFlags` and `TestBillingHolds` keep the existing rules.

Goods receipts, counter sales and production lines still have no manufacturer columns, so those moves stay unnamed.
