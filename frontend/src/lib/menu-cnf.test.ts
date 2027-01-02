/**
 * Warehouse (CNF) menus (local draft, plug-in module "cnf"): only in a build that carries the module,
 * its work under Business operations, its masters under Setup, and gone with the module off. It stands
 * apart from H&T. Synthetic data only.
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Action, PermissionsResponse } from "./types";
import { perms, world } from "@/test/world";

afterEach(() => {
  vi.unstubAllEnvs();
  vi.resetModules();
});

async function load(built: boolean) {
  vi.stubEnv("NEXT_PUBLIC_SPJ_MODULES", built ? "pump,cnf" : "pump");
  vi.stubEnv("NEXT_PUBLIC_SPJ_MODULE_CNF", built ? "1" : "0");
  vi.resetModules();
  const menu = await import("./menu");
  const nav = await import("./navigation");
  return { ...menu, ...nav };
}

describe("Warehouse (CNF) menus", () => {
  it("a build with Warehouse groups its work under Business operations and its masters under Setup", async () => {
    const m = await load(true);
    const every = (acts: Action[]) => Object.fromEntries([...new Set(m.DESTINATIONS.map((x) => x.resource))].map((r) => [r, acts]));
    const { sdfa } = world();
    const p: PermissionsResponse = perms(sdfa, { modules: ["sales", "inventory", "finance", "admin", "cnf"], operationalScope: "off",
      permissions: every(["VIEW", "CREATE", "EDIT", "APPROVE"]), scopedPermissions: every(["VIEW", "CREATE", "EDIT", "APPROVE"]), groupAdmin: true, superAdmin: true });
    const menu = m.businessMenu(p, { branchId: "b-pl" });
    const ops = m.navSections(menu).find((s) => s.id === "operations")!;
    expect(ops.groups.map((g) => g.title)).toEqual(["Warehouse Stock", "Warehousing Sale Order", "C&F Dispatch", "C&F Billing", "Warehouse reports"]);
    // Sale Order: Records, then the four children in this order, each opening Records to choose an order.
    const sale = ops.groups.find((g) => g.title === "Warehousing Sale Order")!.items;
    expect(sale.map((i) => i.title)).toEqual(["Sale Order Records", "Gate Pass", "Lift Certificate", "Delivery Challan", "Reconciliation"]);
    expect(sale.slice(1).map((i) => i.path)).toEqual(["cnf/sale-orders?popup=gp", "cnf/sale-orders?popup=lc", "cnf/sale-orders?popup=dc", "cnf/sale-orders?popup=recon"]);
    expect(ops.groups.find((g) => g.title === "C&F Dispatch")!.items.map((i) => i.key)).toEqual(["cnf.gate-passes"]);
    expect(ops.groups.find((g) => g.title === "Warehouse reports")!.items.map((i) => i.title)).toEqual(["Book vs physical", "Warehouse stock", "Warehouse vouchers"]);
    // Apart from H&T: no H&T page comes with the warehouse.
    expect(m.DESTINATIONS.filter((x) => x.path.startsWith("handling/"))).toEqual([]);
    expect(m.navSections(menu).find((s) => s.id === "setup")!.groups.flatMap((g) => g.items.map((i) => i.key))).toContain("cnf.setup");
    expect(m.MODULE_MASTERS.map((x) => x.module)).toContain("cnf");
    const off = { ...p, modules: p.modules.filter((x) => x !== "cnf") };
    expect(m.businessMenu(off, { branchId: "b-pl" }).flatMap((g) => g.items.map((i) => i.key)).filter((k) => k.startsWith("cnf."))).toEqual([]);
    // A gate clerk with orders only sees the dispatch pages and no stock vouchers or masters.
    const clerk = perms(sdfa, { modules: ["cnf"], operationalScope: "off", permissions: { "cnf.order": ["VIEW", "CREATE"] }, scopedPermissions: {} });
    const shown = m.businessMenu(clerk, { branchId: "b-pl" }).flatMap((g) => g.items.map((i) => i.key));
    expect(shown).toEqual(expect.arrayContaining(["cnf.sale-orders", "cnf.sale-gp", "cnf.gate-passes"]));
    expect(shown).not.toContain("cnf.receipts");
    expect(shown).not.toContain("cnf.setup");
  });

  it("a build without Warehouse has none of its pages or masters", async () => {
    const m = await load(false);
    expect(m.DESTINATIONS.filter((x) => x.module === "cnf")).toEqual([]);
    expect(m.MODULE_MASTERS.map((x) => x.module)).not.toContain("cnf");
  });
});
