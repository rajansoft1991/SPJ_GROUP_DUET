import { describe, expect, it } from "vitest";
import { formatFixed, lineMath, sumMoney } from "./pos";

describe("sumMoney", () => {
  it("adds receipt amounts in paise", () => {
    expect(formatFixed(sumMoney(["0.10", "0.20"]), 2)).toBe("0.30");
    expect(formatFixed(sumMoney(["180.00", "180.00", "0.00"]), 2)).toBe(
      "360.00",
    );
  });
});

describe("lineMath", () => {
  it("puts the whole intra-state tax in VAT before 1 July 2017", () => {
    const vat = lineMath("1", "118.00", "", "18", false, "2017-06-30");
    const gst = lineMath("1", "118.00", "", "18", false, "2017-07-01");
    expect(vat).not.toBeNull();
    expect(gst).not.toBeNull();
    expect(vat!.sgst).toBe(BigInt(0));
    expect(vat!.igst).toBe(BigInt(0));
    expect(vat!.cgst).toBe(gst!.cgst + gst!.sgst);
    expect(gst!.sgst).toBeGreaterThan(BigInt(0));
  });
});
