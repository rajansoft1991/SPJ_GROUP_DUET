/**
 * Moving Pump (Fuel On Call Delivery) menus: only in a build that carries the module ("mpump"), its
 * work under Business operations and its masters under Setup, apart from the Fixed Pump, and gone with
 * the module off. Synthetic data only.
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Action, PermissionsResponse } from "./types";
import { perms, world } from "@/test/world";

afterEach(() => {
  vi.unstubAllEnvs();
  vi.resetModules();
});

async function load(built: boolean) {
  vi.stubEnv("NEXT_PUBLIC_SPJ_MODULES", built ? "pump,mpump" : "pump");
  vi.stubEnv("NEXT_PUBLIC_SPJ_MODULE_MPUMP", built ? "1" : "0");
  vi.resetModules();
  const menu = await import("./menu");
  const nav = await import("./navigation");
  return { ...menu, ...nav };
}

describe("Moving Pump menus", () => {
  it("a build with the Moving Pump groups its work under Business operations and its masters under Setup", async () => {
    const m = await load(true);
    const every = (acts: Action[]) => Object.fromEntries([...new Set(m.DESTINATIONS.map((x) => x.resource))].map((r) => [r, acts]));
    const { sdfa } = world();
    const p: PermissionsResponse = perms(sdfa, { modules: ["sales", "inventory", "finance", "admin", "mpump"], operationalScope: "off",
      permissions: every(["VIEW", "CREATE", "EDIT", "APPROVE"]), scopedPermissions: every(["VIEW", "CREATE", "EDIT", "APPROVE"]), groupAdmin: true, superAdmin: true });
    const menu = m.businessMenu(p, { branchId: "b-pl" });
    const ops = m.navSections(menu).find((s) => s.id === "operations")!;
    expect(ops.groups.map((g) => g.title)).toEqual(["Moving Pump Daily Update", "Moving Pump Shift Update", "Moving Pump Stock"]);
    expect(ops.groups[0].items.map((i) => i.path)).toEqual(["mpump/day-start", "mpump/tank-position", "mpump/meter-reading", "mpump/mis"]);
    // Apart from the Fixed Pump: none of its pages comes with the Moving Pump.
    expect(menu.flatMap((g) => g.items.map((i) => i.path)).filter((x) => x.startsWith("pump/"))).toEqual([]);
    expect(m.navSections(menu).find((s) => s.id === "setup")!.groups.flatMap((g) => g.items.map((i) => i.key))).toContain("mpump.setup");
    expect(m.MODULE_MASTERS.map((x) => x.module)).toContain("mpump");
    const off = { ...p, modules: p.modules.filter((x) => x !== "mpump") };
    expect(m.businessMenu(off, { branchId: "b-pl" }).flatMap((g) => g.items.map((i) => i.key)).filter((k) => k.startsWith("mpump."))).toEqual([]);
  });

  it("a build without the Moving Pump has none of its pages or masters", async () => {
    const m = await load(false);
    expect(m.DESTINATIONS.filter((x) => x.module === "mpump")).toEqual([]);
    expect(m.MODULE_MASTERS.map((x) => x.module)).not.toContain("mpump");
  });
});
