# DUET-FIX-02: refund date and sales order billing hold

| Field | Value |
|---|---|
| Current developer | Claude Duet (COMMON-00 thread), 26 December 2026. |
| Assignment | Rajan, 26 December 2026 23:05 IST, in the COMMON-00 thread: two gaps in one new draft PR from latest `main`; reviewed base `b29c2dae`. |
| Base | `b29c2dae3f527aef3de1f05c7a58fd07d227845d` (#118 merged). |
| Branch | `duet-fix-02` |
| Migrations | None. |
| Out of scope | Cursor's four audit fixes stay with Cursor. Negative Stock, Loose Sale, Manufacturer Required, voucher-category switches and legacy GST approval are separate assignments. Approved (posted) refunds are not changed; that needs a separate owner decision. |

## Gap 1: refund dated before its source

A refund voucher (RF) that names the receipt or payment it pays back (`refundOf`) could be dated before that receipt or payment. On `b29c2da` such a refund was created with 201.

`checkRefund` now takes the refund's date and refuses a date before the source's `payment_date`, with a message on the `date` field that names the source and its date. It runs on create and edit with the entered date, and on approve with the saved date, so an older draft saved before the rule is refused at approval with `refund_rule` (409). It covers a customer refund (source: a receipt) and a supplier recovery (source: a payment). Same-day and later refunds, refunds that name no source, the amount limit and the row lock on the source are unchanged. Journal CSV import cannot name a source, so it is unaffected.

## Gap 2: sales order to invoice while billing is held

Converting an approved sales order into a sales invoice did not check the billing switches. On `b29c2da`, with Company All Billing off, the conversion returned 201 and wrote a draft invoice.

The conversion now calls `billing_hold` (migration 00087) for the company, the order's branch and the items on the order's lines before the draft is written, and returns `billing_held` (409) with the same message as a direct invoice. A held conversion writes no invoice row and the order can be converted later. A retry of a conversion already made returns the same invoice (200) without the check, as before; that draft still meets the hold at approval. Only sales order → sales invoice changes. Quotation → sales order and purchase order → bill are unchanged.

Direct invoice create and edit, CSV import (both through `resolve`), invoice approval and POS sales already check the hold and are unchanged.

## Evidence (synthetic PostgreSQL only)

| Check | Before (`b29c2da`) | After |
|---|---|---|
| `TestRefundDateNotBeforeSource` (finance) | Failed: customer refund dated the day before its receipt created with 201. | Pass: create and edit refused for customer and supplier refunds; old customer and supplier drafts refused at approval; unlinked refund, same-day and next-day refunds approved; amount limit still ₹700; three approved refunds untouched. |
| `TestSalesOrderConvertBillingHold` (cmd/api) | Failed: conversion with Company All Billing off returned 201 and wrote a draft invoice. | Pass: company, branch and product holds each return 409 with no invoice row; retry under hold returns the same invoice; that draft is held at approval; CSV import under hold commits nothing and imports once billing is on; held orders convert once switches are on; direct invoice unchanged. |
| `TestBillingHolds` (direct invoice, edit, approval, POS) | Pass | Pass (setup moved to a shared helper, checks unchanged). |
| `TestConvertAndBillReplay` | Pass | Pass. |
| Refund suite: `TestRefundVoucher`, `TestRefundAdvance`, `TestRefundAdvanceRace`, `TestRefundAdvanceOtherBranch`, `TestRefundAndGSTFunctionsCompanyBoundary` | Pass | Pass. |
