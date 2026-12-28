/** T33: the necessary Common registers offer Card and Table on the same filtered records. */
import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";

const files = [
  "src/components/sales/invoices.tsx",
  "src/components/purchase/bills.tsx",
  "src/components/orders/list.tsx",
  "src/components/notes/list.tsx",
  "src/components/receipts/list.tsx",
];

describe("T33 Common registers", () => {
  it("uses the shared Card/Table switch and the same items in both views", () => {
    for (const file of files) {
      const src = readFileSync(file, "utf8");
      expect(src, file).toContain("RegisterLayoutSwitch");
      expect(src, file).toContain("useRegisterLayout");
      expect(src, file).toContain("RegisterCards");
      expect(src, file).toContain("data.items.map");
    }
  });
});
