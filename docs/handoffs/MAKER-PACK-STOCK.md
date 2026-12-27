# Maker and pack stock

| Field | Entry |
|---|---|
| Assignment | Rajan, 27 December 2026: keep Manufacturer and Pack on the shared stock engine. Commits are for Duet to add to #121. No new PR. |
| Branch | `cursor/maker-pack-stock-9bfb`, from #121 `0dc3e4ce853b9d818996fbc9e8e28d69bea0d1c3` |
| Migration | `00103_maker_pack_stock.sql` |
| Current developer | Cursor |

Stock moves now store `manufacturer_id` and `packing_size_id`. Receipt, issue, transfer and reversal copy that pair. Older unnamed moves stay unnamed. Outward posting checks that same pair. Branch and godown totals stay the sum of every move. Pack classify and open change packed and loose only for that pair.

`GET /inventory/maker-stock?branch=&asOf=` returns the branch balance by item, manufacturer and pack. `godown` narrows that split. Unnamed stock is `unassigned`. The rows add up to the branch total.

Proof: `TestMakerPackStock` (two manufacturers, different packs, transfer, cancel, two outward requests at once, linked challan invoice moves no stock again, unnamed stock, branch and godown reconcile, pack opening).

Line manufacturer and pack contract: confirmed. Moves take the pair from the voucher line. A linked challan invoice keeps that pair and moves no stock. Older unnamed lines stay unnamed.

Goods receipts, counter sales and production lines still have no manufacturer columns, so those moves stay unnamed.
