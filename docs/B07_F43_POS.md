# F43 · POS numbers and retained branch codes

A four-character branch issues the approved 16-character series, for example `MH04PS2627000001`. Serials run from 1 to 999999. Serial 1000000 is refused and the counter stays.

A retained branch code that is not four characters stays on its current series, for example `MH042/C2627/00001`. Issued numbers are not rewritten by a later sale.

`TestF43POSNumberLengths` checks the 16-character issue and the retained longer code.

`TestF43POSNumbersLive`:

- issues sales on 4, 5 and longer retained branch codes
- refuses the serial after 999999 on a four-character branch
- bills from two tills and keeps the numbers unique
- retries one sale with the same idempotency key and keeps one number
- matches invoice, print and list references to the issued number
- leaves earlier numbers unchanged

There is no separate POS CSV export. The list is the export surface used here.

## Owner handling for historical overlength records

Keep every already issued POS number as issued. Do not rewrite history. A retained branch code longer than four characters continues the current series.
