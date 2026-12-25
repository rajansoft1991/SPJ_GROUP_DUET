# F42 · D3 transfer numbering design

There is no cut-over date. A four-character branch issues the 4+2+4+6 format from the start, including documents dated from 2008. Issued numbers on those branches are rewritten; the old number stays searchable.

The approved shape is four-character branch, two-character type, four-digit fiscal year and a six-digit serial. Design sample `MH04TI2627000001` is 16 characters. `TI` is in `codes.VoucherTypes`. A four-character branch issues `MH04ST` and `MH04TI` numbers. A shorter branch code stays on `BRANCH/ST/FY/NNNN` and `BRANCH/TI/FY/NNNN`.

`TestF42TransferNumberDesign`:

- checks that there is no cut-over date
- checks the 16-character TI design sample as a string
- formats registry type `ST` with a six-digit serial, year change, collision and overflow
- refuses a three-character branch in the future format
- on live approval, a four-character branch issues the current series
- a repeated approve is refused
- cancel keeps the issued number
- a legacy three-character branch stays on its current series

A four-character branch now issues a 16-character inter-state number, so the e-way bill can be made. A three-character branch stays on its current series.
