/**
 * Home dashboard counts come from authorized destinations, not the old Modules menu.
 * Synthetic rights only.
 */
import { describe, expect, it } from "vitest";
import { COMMON_MODULES, DESTINATIONS, MENU, mayOpen } from "./menu";
import { authorizedScreenCount, moduleCount } from "./navigation";
import type { Action, PermissionsResponse } from "./types";
import { perms, world } from "@/test/world";

const ALL = [...COMMON_MODULES];

function only(resource: string, modules: string[] = ["admin"]): PermissionsResponse {
  const { sdfa } = world();
  return perms(sdfa, { modules, permissions: { [resource]: ["VIEW"] as Action[] }, scopedPermissions: { [resource]: ["VIEW"] as Action[] } });
}

describe("home dashboard access counts", () => {
  it("counts the five company-setting pages for admin.company VIEW", () => {
    expect(authorizedScreenCount(only("admin.company"))).toBe(5);
  });

  it("counts ten geography pages, three tax pages and one brand page", () => {
    expect(authorizedScreenCount(only("master.geography"))).toBe(10);
    expect(authorizedScreenCount(only("master.tax_reference"))).toBe(3);
    expect(authorizedScreenCount(only("master.brand", ["admin", "inventory"]))).toBe(1);
  });

  it("counts each real page once and excludes dashboards, creates and the old menu", () => {
    const { sdfa } = world();
    const full = perms(sdfa, {
      modules: ALL,
      groupAdmin: true,
      superAdmin: true,
      permissions: Object.fromEntries([...new Set(DESTINATIONS.map((d) => d.resource))].map((r) => [r, ["VIEW", "CREATE"] as Action[]])),
    });
    const paths = new Set(DESTINATIONS.filter((d) => mayOpen(full, d.module, d) && d.key !== "masters.dashboard" && d.key !== "admin.dashboard").map((d) => d.path));
    expect(authorizedScreenCount(full)).toBe(paths.size);
    expect(MENU.flatMap((g) => g.items).length).toBeLessThan(authorizedScreenCount(full));
  });

  it("never reports ten enabled modules out of nine", () => {
    const { sdfa } = world();
    const full = perms(sdfa, { modules: ALL });
    const count = moduleCount(full);
    expect(count.enabled).toBe(10);
    expect(count.available).toBe(10);
    expect(`${count.enabled}/${count.available}`).not.toBe("10/9");
  });

  it("returns zero screens when the user has no view right", () => {
    const { sdfa } = world();
    expect(authorizedScreenCount(perms(sdfa, { modules: ALL, permissions: {} }))).toBe(0);
  });
});
