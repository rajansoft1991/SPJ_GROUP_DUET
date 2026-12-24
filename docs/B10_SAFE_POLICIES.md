# F70–F75 · safe accounting policies

Owner, 25 December 2026: choose the best safe option, record it, then prove it on synthetic data. These choices do not invent an intercompany or consolidation engine.

| ID | Safe choice | Why |
|---|---|---|
| F70 | Keep customer and supplier roles separate. Do not offset a party's receivable against its payable. Do not offset across companies. Open items stay on the company and the party role. | Silent offset hides debt and mixes books. |
| F71 | Do not auto-create a matching document in the other company. Each company records its own authorised document. Unmatched activity stays unmatched. | Forced pairs would post without the other company's approval. |
| F72 | Branch stock transfer stays inside one company. Intercompany stock movement is not built. Valuation stays the company setting: weighted average or FIFO. | Mixing companies' stock would share cost and quantity. |
| F73 | No consolidation adjustment is written into either company's legal books. Group elimination waits for a later approved engine. | Legal books must stay the company's own record. |
| F74 | Reports stay inside the caller's company and report rights. A restricted user cannot read another company's totals. A multi-type company counts once in company totals. | G4 keeps reporting scope separate from entry mapping. |
| F75 | Prove the synthetic period on this build: start, post, close, reopen, year carry, bank access, common expense and allocation. Accounting-owner sign-off stays after the pack. No live posting. | F75 asks for a reproducible synthetic reconciliation, not production. |

Proof on this branch: `TestF70SafePolicies`, `TestF71toF75SafePolicies`, `TestF69AllocationMethods`, plus the existing F66, F67 and F68 tests.
