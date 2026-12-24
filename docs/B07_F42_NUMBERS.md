# F42 · D3 transfer numbering design

Activation stays off. `codes.CutoverDate` is empty and live approval does not issue the 4+2+4+6 format. Historical numbers stay. No bulk rewrite.

The approved future shape is four-character branch, two-character type, four-digit fiscal year and a six-digit serial. Design sample `MH04TI2627000001` is 16 characters. `TI` is the transfer-tax marker in that design. It is not in the live `codes.VoucherTypes` registry. Live same-state transfer still issues `BRANCH/ST/FY/NNNN`. Live inter-state transfer still issues `BRANCH/TI/FY/NNNN`.

`TestF42TransferNumberDesign`:

- refuses to run if cut-over is already active
- checks the 16-character TI design sample as a string
- formats registry type `ST` with a six-digit serial, year change, collision and overflow
- refuses a three-character branch in the future format
- on live approval, a four-character branch issues the current series
- a repeated approve is refused
- cancel keeps the issued number
- a legacy three-character branch stays on its current series

Proof of the design is not live activation. The e-way path stays on hold until an activated format is verified.
