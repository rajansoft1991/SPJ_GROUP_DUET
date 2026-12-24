# F43 · POS numbers and retained branch codes

Live POS numbers stay `CODE/C2627/00001`. Length is the branch code length plus 12. A four-character code is 16 characters. A five-character code is 17. Live numbers are not rewritten.

`nextNumber` uses `%05d` and does not refuse overflow. Serial `100000` grows past 16 characters.

`TestF43POSNumberLengths` records those lengths.

`TestF43POSNumbersLive`:

- issues sales on 4, 5 and longer retained branch codes
- overflows serial `99999` to `100000`
- bills from two tills and keeps the numbers unique
- retries one sale with the same idempotency key and keeps one number
- matches invoice, print and list references to the issued number
- leaves earlier numbers unchanged

There is no separate POS CSV export. The list is the export surface used here.

## Owner handling for historical overlength records

Keep every already issued POS number as issued. Do not rewrite history. A retained branch code longer than four characters continues the current series. A later numbering design that needs a fixed 16-character width needs a separate owner decision before any change. This batch does not shorten, pad or replace those records.
