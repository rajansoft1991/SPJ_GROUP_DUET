# F51 · Remaining posting paths

When `OPERATIONAL_SCOPE=enforce`, POS, stock, production and payroll need a mapped branch. A transfer checks the sending and the receiving branch. Journals and payments stay common entries (G6a) and do not take a silent business type.

## Proof

`TestF51PostingPaths`: unmapped POS, stock, production and payroll return `branch_not_ready` and leave no row. A journal still saves at the unmapped branch. A mapped POS session and stock adjustment succeed. A transfer to the unmapped branch is refused.
