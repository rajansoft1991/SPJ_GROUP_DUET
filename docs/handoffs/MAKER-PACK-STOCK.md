# Maker and pack stock

| Field | Entry |
|---|---|
| Assignment | Rajan, 27 December 2026: Inventory batch. Manufacturer and Pack stock on branch and godown. Draft PR from main. Cursor wires the picker to `/inventory/maker-stock`. Rajan merges. No deploy. |
| Branch | `cursor-maker-pack-inventory-9bfb`, from main `4acfc1406a33a6147b0d11b3ae2f6e95bf08fd0e` (#121 merged). Remote branch `cursor` blocks `cursor/...`, so this branch uses the same exception as #119, #122 and #124. |
| Migration | `00103_maker_pack_stock.sql` |
| Current developer | Cursor |

Stock moves store `manufacturer_id` and `packing_size_id`. Receipt, dispatch, transfer and reversal copy that pair. Older unnamed moves stay Unassigned. Outward posting checks that same pair at the branch and, when named, at the godown. Branch and godown totals stay the sum of every move. Pack classify and open change packed and loose only for that pair. Billing hold still runs before stock. Negative-stock flags and a valid override still decide whether a sale may go below zero. A linked challan invoice moves no stock again.

`GET /inventory/maker-stock?branch=&asOf=` returns the branch balance by item, manufacturer and pack. `godown` narrows that split. Unnamed stock is `unassigned`. The rows add up to the branch total.

The outward picker reads that split for the chosen branch and, when the voucher already names one, the godown. Item first and manufacturer first both work. One valid manufacturer or pack is taken at once. Unassigned stock stays its own row and is never given to a manufacturer. Inward still lists every item, including zero stock, from product-stock.

Proof: `TestMakerPackStock` (two manufacturers, different packs, transfer, cancel, two outward requests at once, linked challan invoice moves no stock again, unnamed stock, branch and godown reconcile, pack opening). `TestNegativeStockFlags` and `TestBillingHolds` keep the existing rules. `stock-picker.test.tsx` covers two manufacturers, different packs and godowns, manufacturer first, item first, auto-select, inward zero stock and unassigned stock. `docs/API_ROUTES.md` lists `components/stockpick/stock-picker.tsx` as a maker-stock caller. `TestRouteInventory` passed after that regenerate.

Goods receipts, counter sales and production lines still have no manufacturer columns, so those moves stay unnamed.

Stock moves are written with the line manufacturer and pack already set, so a dispatch or reversal changes packed and loose only for that balance. A backdated outward entry checks that same manufacturer and pack on the document date, and a later outward move of that stock must stay covered. A later receipt does not cover an earlier date.

`00103` down refuses to run when any manufacturer or pack identity is stored, because two pack balances cannot collapse into the old one-row-per-item bucket. Rollback is the safety backup taken before this migration (`docs/RELEASE.md`, `deploy/rollback.sh`). `TestMakerPackKeepsOtherBuckets`, `TestMakerPackBackdated` and `TestMakerPackRollbackKeepsTwoPackBalances` cover those three rules.
