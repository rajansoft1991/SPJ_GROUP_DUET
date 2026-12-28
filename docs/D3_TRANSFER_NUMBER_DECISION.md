# D3 · Transfer numbers and the e-way bill portal

Status: **the approved 16-character series is live for four-character branches.** A new inter-state transfer from `MH04` is numbered `MH04TI2627000001`. The e-way bill uses that same number.

A retained branch code that is not four characters stays on its current series. A three-character branch still issues `MH3/TI/2627/0001`. If that counter passes 9999 the number grows past 16 characters and the e-way bill is refused.

`TestD3TransferNumbers` checks the four-character 16-character issue, the retained three-character series, and the 16-character portal limit.

Issued numbers are not rewritten by a later transfer. CODE-LOCK-01 stays.
