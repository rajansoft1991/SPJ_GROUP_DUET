import { describe, expect, it } from "vitest";
import { needsWorkingYear } from "./api";

describe("working year gate", () => {
  it("asks for a year on order and receipt saves, including the collection path", () => {
    expect(needsWorkingYear("/c/co/sales/orders")).toBe(true);
    expect(needsWorkingYear("/c/co/purchase/orders")).toBe(true);
    expect(needsWorkingYear("/c/co/purchase/receipts")).toBe(true);
    expect(needsWorkingYear("/c/co/sales/orders/abc/approve")).toBe(true);
    expect(needsWorkingYear("/c/co/inventory/adjustments")).toBe(true);
    expect(needsWorkingYear("/c/co/pos/sales")).toBe(true);
  });

  it("lets item masters save without a working year", () => {
    expect(needsWorkingYear("/c/co/inventory/items")).toBe(false);
    expect(needsWorkingYear("/c/co/inventory/items/import")).toBe(false);
    expect(needsWorkingYear("/c/co/manufacturing/boms")).toBe(false);
    expect(needsWorkingYear("/c/co/hr/leave/types")).toBe(false);
    expect(needsWorkingYear("/c/co/sales/customers")).toBe(false);
    expect(needsWorkingYear("/c/co/manufacturing/production")).toBe(true);
    expect(needsWorkingYear("/c/co/hr/leave")).toBe(true);
  });
});
