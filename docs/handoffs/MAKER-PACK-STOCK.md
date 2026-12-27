# Maker and pack stock

| Field | Entry |
|---|---|
| Assignment | Rajan, 27 December 2026: keep Manufacturer and Pack on the shared stock engine. Commits are for Duet to add to #121. No new PR. |
| Branch | `cursor/maker-pack-stock-9bfb`, from #121 `7adc993b1ad6aed839e51d873c14ffd56266f632` |
| Migration | `00103_maker_pack_stock.sql` |
| Current developer | Cursor |

Stock moves now store `manufacturer_id` and `packing_size_id`. Receipt, issue, transfer and reversal copy that pair. Older unnamed moves stay unnamed. Outward posting checks that same pair. Branch and godown totals stay the sum of every move. Pack classify and open change packed and loose only for that pair.

`GET /pick-stock` reads the move columns through `d24_maker_stock`.

Proof: `TestMakerPackStock` (two manufacturers, different packs, transfer, cancel, two outward requests at once, linked challan invoice moves no stock again, unnamed stock, branch and godown reconcile, pack opening).

Goods receipts, counter sales and production lines still have no manufacturer columns, so those moves stay unnamed.
