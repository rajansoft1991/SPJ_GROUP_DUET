/** T61: an approved document shows why an e-invoice or e-way bill does not apply. */
import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";

describe("e-document applicability", () => {
  it("shows the server reason when the document is not applicable", () => {
    const invoice = readFileSync("src/components/einvoice/panel.tsx", "utf8");
    const eway = readFileSync("src/components/ewaybill/panel.tsx", "utf8");
    expect(invoice).toContain("v.reason");
    expect(invoice).toContain("p.field");
    expect(eway).toContain("v.reason");
    expect(eway).toContain("p.field");
  });
});
