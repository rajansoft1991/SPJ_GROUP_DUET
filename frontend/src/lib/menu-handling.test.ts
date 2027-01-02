/**
 * H&T menus (local demo, plug-in module "handling"): only in a build that carries the module, its
 * work under Business operations by the way the business runs, its masters under Setup, and gone
 * with the module off. Synthetic data only.
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Action, PermissionsResponse } from "./types";
import { perms, world } from "@/test/world";

afterEach(() => {
  vi.unstubAllEnvs();
  vi.resetModules();
});

async function load(built: boolean) {
  vi.stubEnv("NEXT_PUBLIC_SPJ_MODULES", built ? "pump,handling" : "pump");
  vi.stubEnv("NEXT_PUBLIC_SPJ_MODULE_HANDLING", built ? "1" : "0");
  vi.resetModules();
  const menu = await import("./menu");
  const nav = await import("./navigation");
  return { ...menu, ...nav };
}

describe("H&T menus", () => {
  it("a build with H&T groups its work under Business operations and its masters under Setup", async () => {
    const m = await load(true);
    const every = (acts: Action[]) => Object.fromEntries([...new Set(m.DESTINATIONS.map((x) => x.resource))].map((r) => [r, acts]));
    const { sdfa } = world();
    const p: PermissionsResponse = perms(sdfa, { modules: ["sales", "inventory", "finance", "admin", "handling"], operationalScope: "off",
      permissions: every(["VIEW", "CREATE", "EDIT", "APPROVE"]), scopedPermissions: every(["VIEW", "CREATE", "EDIT", "APPROVE"]), groupAdmin: true, superAdmin: true });
    const menu = m.businessMenu(p, { branchId: "b-pl" });
    const ops = m.navSections(menu).find((s) => s.id === "operations")!;
    expect(ops.groups.map((g) => g.title)).toEqual(["Rack Received", "H&T Billing", "Gang & Truck Bills", "H&T reports"]);
    expect(ops.groups.find((g) => g.title === "H&T reports")!.items.map((i) => i.title)).toEqual(["Rake register", "Vendor billing", "Gang report", "Rake turnaround", "Vehicle trips", "Rake profit", "TDS 194C guide", "Railway charges", "H&T vouchers"]);
    expect(ops.groups.find((g) => g.title === "Rack Received")!.items.map((i) => i.title)).toEqual(["Rack Record", "Admin Charge", "Wagon Entry", "Distribution", "Delivery Challan", "Transit shortage claims"]);
    expect(ops.groups.find((g) => g.title === "H&T Billing")!.items.map((i) => i.key)).toEqual(["handling.billing-list"]);
    // H&T carries no warehouse page: custody, deliveries and storage are the Warehouse (CNF) module's.
    expect(m.DESTINATIONS.filter((x) => x.module === "handling").map((x) => x.path)).not.toEqual(expect.arrayContaining(["handling/custody"]));
    expect(ops.groups.find((g) => g.title === "Gang & Truck Bills")!.items.map((i) => i.key)).toEqual(["handling.wage-list", "handling.gang-settlement"]);
    expect(ops.groups.flatMap((g) => g.items.map((i) => i.key))).not.toContain("handling.setup");
    expect(m.navSections(menu).find((s) => s.id === "setup")!.groups.flatMap((g) => g.items.map((i) => i.key))).toContain("handling.setup");
    expect(m.MODULE_MASTERS.map((x) => x.module)).toContain("handling");
    // Off for the company: every H&T page leaves the menus.
    const off = { ...p, modules: p.modules.filter((x) => x !== "handling") };
    expect(m.businessMenu(off, { branchId: "b-pl" }).flatMap((g) => g.items.map((i) => i.key)).filter((k) => k.startsWith("handling."))).toEqual([]);
    // A gang clerk without the masters right sees the work but no masters.
    const clerk = perms(sdfa, { modules: ["handling"], operationalScope: "off", permissions: { "handling.job": ["VIEW", "EDIT"] }, scopedPermissions: {} });
    const shown = m.businessMenu(clerk, { branchId: "b-pl" }).flatMap((g) => g.items.map((i) => i.key));
    expect(shown).toEqual(expect.arrayContaining(["handling.rake-list", "handling.claims"]));
    expect(shown).not.toContain("handling.setup");
  });

  it("a build without H&T has none of its pages or masters", async () => {
    const m = await load(false);
    expect(m.DESTINATIONS.filter((x) => x.module === "handling")).toEqual([]);
    expect(m.MODULE_MASTERS.map((x) => x.module)).not.toContain("handling");
  });
});
