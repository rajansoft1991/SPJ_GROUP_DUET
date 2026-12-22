import { beforeEach, describe, expect, it, vi } from "vitest";
import { importContentHash, importIntentSlot, releaseImportKey, takeImportKey, type ImportScope } from "./import-intent";

const sales: ImportScope = { actorId: "user-1", companyId: "co-1", module: "sales", path: "invoices/import" };
const purchases: ImportScope = { actorId: "user-1", companyId: "co-1", module: "purchase", path: "bills/import" };

const prefix = "Reference,Date,Customer,Branch,Item,Qty,Rate,Discount\n";
const fileA = prefix + "PO-1,21-12-2026,Acme Traders,AND,ITEM-A,1,10,0\n";
const fileB = prefix + "PO-1,21-12-2026,Acme Traders,AND,ITEM-B,1,10,0\n";

describe("import intent", () => {
  beforeEach(() => sessionStorage.clear());

  it("gives same-length files with the same opening different keys, for sales and purchases", async () => {
    expect(fileA.length).toBe(fileB.length);
    expect(fileA.slice(0, 80)).toBe(fileB.slice(0, 80));
    expect(fileA).not.toBe(fileB);
    const hashA = await importContentHash(fileA);
    const hashB = await importContentHash(fileB);
    expect(hashA).not.toBe(hashB);
    expect(hashA).toMatch(/^[0-9a-f]{64}$/);
    const salesA = importIntentSlot(sales, hashA);
    const salesB = importIntentSlot(sales, hashB);
    const buyA = importIntentSlot(purchases, hashA);
    expect(salesA).not.toBe(salesB);
    expect(salesA).not.toBe(buyA);
    expect(salesA).not.toContain(fileA);
    expect(salesA).not.toContain("ITEM-A");
    expect(takeImportKey(salesA)).not.toBe(takeImportKey(salesB));
    expect(takeImportKey(buyA)).not.toBe(takeImportKey(salesA));
  });

  it("reuses the key when the dialog is reopened, and starts a new key after a finished import", async () => {
    const slot = importIntentSlot(sales, await importContentHash(fileA));
    const first = takeImportKey(slot);
    expect(takeImportKey(slot)).toBe(first);
    releaseImportKey(slot);
    expect(takeImportKey(slot)).not.toBe(first);
  });

  it("gives an edited retry a new key and keeps the earlier unfinished key", async () => {
    const original = importIntentSlot(sales, await importContentHash(fileA));
    const edited = importIntentSlot(sales, await importContentHash(fileA + " "));
    const key = takeImportKey(original);
    expect(takeImportKey(edited)).not.toBe(key);
    expect(takeImportKey(original)).toBe(key);
  });

  it("refuses a throwing generator and stores no weak key", async () => {
    const slot = importIntentSlot(sales, await importContentHash(fileA));
    const spy = vi.spyOn(crypto, "randomUUID").mockImplementation(() => {
      throw new Error("randomUUID unavailable");
    });
    expect(() => takeImportKey(slot)).toThrow(/safe request identity/);
    expect(sessionStorage.getItem(slot)).toBeNull();
    spy.mockRestore();
  });

  it("scopes the key to the actor and the company", async () => {
    const hash = await importContentHash(fileA);
    const otherActor = importIntentSlot({ ...sales, actorId: "user-2" }, hash);
    const otherCompany = importIntentSlot({ ...sales, companyId: "co-2" }, hash);
    expect(importIntentSlot(sales, hash)).not.toBe(otherActor);
    expect(importIntentSlot(sales, hash)).not.toBe(otherCompany);
  });
});
