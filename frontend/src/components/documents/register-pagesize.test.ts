/** T28: Common document registers offer the shared row size and keep it with the filters. */
import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";

const files = [
  "src/components/sales/invoices.tsx",
  "src/components/purchase/bills.tsx",
  "src/components/orders/list.tsx",
  "src/components/notes/list.tsx",
  "src/components/receipts/list.tsx",
  "src/components/inventory/docs.tsx",
  "src/components/inventory/stock.tsx",
  "src/components/einvoice/list.tsx",
  "src/components/ewaybill/list.tsx",
  "src/components/manufacturing/orders.tsx",
  "src/components/sales/customers.tsx",
  "src/components/purchase/suppliers.tsx",
  "src/components/inventory/items.tsx",
  "src/components/hr/employees.tsx",
  "src/components/manufacturing/boms.tsx",
];

describe("Common register page size", () => {
  it("passes the chosen row size to the shared pager and the list query", () => {
    for (const file of files) {
      const src = readFileSync(file, "utf8");
      expect(src, file).toContain("onPageSize");
      expect(src, file).toContain("pageSize");
    }
  });
});
