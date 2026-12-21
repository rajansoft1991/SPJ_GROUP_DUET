import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { ReceiptPaper } from "@/components/pos/receipt";
import { formatAmount, type SaleResponse } from "@/lib/pos";

const sale: SaleResponse = {
  sale: {
    id: "sale-1",
    number: "ANDH/C2627/00009",
    branchId: "br-1",
    branch: "Andheri",
    sessionId: "ses-1",
    sessionNo: "S1",
    sessionOpen: true,
    date: "2026-12-21",
    customerName: "",
    customerPhone: "",
    customerGstin: "",
    placeOfSupply: "27",
    inter: false,
    items: 2,
    subtotal: "10.37",
    cgst: "0.88",
    sgst: "0.88",
    igst: "0.00",
    returned: "0.00",
    roundOff: "-0.13",
    total: "12.00",
    cash: "12.00",
    upi: "0.00",
    card: "0.00",
    tendered: "12.00",
    change: "0.00",
    paymentRef: "",
    status: "posted",
    printCount: 1,
    createdBy: "Asha Rao",
    createdAt: "2026-12-21T06:00:00Z",
    cancelledBy: null,
    cancelledAt: null,
    cancelReason: null,
  },
  lines: [
    {
      lineNo: 1,
      itemId: "item-a",
      code: "R2A",
      name: "Counter soap",
      hsn: "8516",
      qty: "1.25",
      unit: "NOS",
      price: "10.05",
      discountPct: "10",
      gstRate: "18",
      taxable: "9.58",
      cgst: "0.86",
      sgst: "0.86",
      igst: "0.00",
      total: "11.30",
      returned: "0",
      returnedTotal: "0",
    },
    {
      lineNo: 2,
      itemId: "item-b",
      code: "R2B",
      name: "Counter pin",
      hsn: "8516",
      qty: "0.333",
      unit: "NOS",
      price: "2.50",
      discountPct: "0",
      gstRate: "5",
      taxable: "0.79",
      cgst: "0.02",
      sgst: "0.02",
      igst: "0.00",
      total: "0.83",
      returned: "0",
      returnedTotal: "0",
    },
  ],
  can: { cancel: false, print: true, return: false },
  company: { name: "SPJ Retail", address: "Andheri", gstin: "27AAAAA0000A1Z5", phone: "", state: "Maharashtra", stateCode: "27" },
  entryId: "entry-1",
  einvoice: null,
};

describe("printed receipt", () => {
  it("shows each saved line, discount, fractional quantity, GST, round off and the bill total", () => {
    render(<ReceiptPaper d={sale} copy={1} />);
    const text = document.body.textContent ?? "";
    expect(screen.getByText("Counter soap")).toBeTruthy();
    expect(screen.getByText("Counter pin")).toBeTruthy();
    expect(text).toContain("1.25");
    expect(text).toContain("0.333");
    expect(text).toContain("less 10%");
    expect(text).toContain(formatAmount("11.30"));
    expect(text).toContain(formatAmount("0.83"));
    expect(text).toContain("Round off");
    expect(text).toContain(formatAmount("-0.13"));
    expect(text).toContain("₹" + formatAmount("12.00"));
    expect(text).toContain(formatAmount("9.58"));
    expect(text).toContain(formatAmount("0.79"));
    expect(text).toContain(formatAmount("0.86"));
    expect(text).toContain(formatAmount("0.02"));
  });
});
