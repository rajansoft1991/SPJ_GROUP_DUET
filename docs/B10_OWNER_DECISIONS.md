# B10–B12 owner decisions · 25 December 2026

Recorded from this chat. Building follows these answers. F56 is deferred. MASTER-07 stays keep. F94 is recorded without scores. F95 is HOLD. F28 stays PENDING. Production stays blocked.

| Topic | Decision |
|---|---|
| F56 | Defer. The approved redacted T01–T64 register is still missing. Do not invent rows. The rest of the work continues. |
| MASTER-07 | Keep. Company customers, suppliers, items, accounts and BOMs stay company-owned. No conversion. F63–F65 stay unbuilt. |
| F66 opening | Carry. The closed year's balance remains the opening. No separate opening entry. |
| G6a, no Head Office | Company Common expense is entered at company level. No branch becomes a stand-in Head Office. |
| G6a rounding | Leftover paise stay in the unallocated common balance. |
| G6a Type | Business Type only on directly business documents. Do not force Type on common expense, payroll, stock, POS, production or journal. |
| G6b | Accept the proposed detail. A bank account is owned by the Company or by one Branch, plus a separate list of users allowed to operate it. Payment Branch and account owner stay separate. No cross-company use. |
| F70–F75 | Owner asked the developer to choose the best safe option, record it, then prove it on synthetic data. Choices are in `docs/B10_SAFE_POLICIES.md`. |
| F77–F85 | Owner asked the developer to choose best targets and record them. Existing approved targets stay: 100 companies, 500 branches, 500 users, 100 concurrent users; RTO at most 2 hours; RPO at most 15 minutes. Audit retention stays 8 years. Import ceiling stays 3000 rows / 500 documents. Stock valuation stays the company setting: weighted average or FIFO. Response times stay unmeasured until a load test. |
| B12 | Cloud synthetic rehearsal is enough. Real staging and HTTPS later. |
| F95 | HOLD. Revision `28e64e9434b853dd97df15a2717172f3f0f139a0`. Production stays blocked. |
| Scope flags | Enforce both. On 25 December 2026 Rajan chose `ACCESS_SCOPE=enforce` and `OPERATIONAL_SCOPE=enforce`. Code defaults stay off. Live activation waits for the read-only review, grant and mapping fixes, and a later server restart. Production stays on HOLD. |
| Negative stock (D2) | On 25 December 2026 Rajan chose: negative stock is blocked by default. An admin may allow it by branch and Type of Business. Where the block applies, a user with Approve on `inventory.negative_stock` may post anyway; the override is recorded. Goods that go below zero are costed at the last known cost. Cancelling a purchase bill whose goods have already been sold, when that cancel would take stock below zero, is refused; the correction is a debit note. Runtime follows this. |

## G6b operating rule used in this build

- An empty operator list keeps today's behaviour: anyone with the payment or bank right may use the account. That keeps existing clerks working after upgrade.
- Once one or more operators are set, only those users operate the account.
- A Branch-owned account is usable only at that Branch.
- A Company Common account is usable at any authorised Branch of the same Company.
- Another Company's account cannot be chosen.

## G6a operating rule used in this build

- If the Company has an active Head Office, a Company Common expense is booked there.
- If the Company has no Head Office, the expense is booked at company level with no branch. No branch is promoted or invented.
- Allocation by amount, percentage or equal share never exceeds the original. Residual paise stay common.
- Allocation changes attribution only. The original expense, payable, payment and bank movement stay one record.
- Reversing an allocation restores the common balance and keeps the audit history.
