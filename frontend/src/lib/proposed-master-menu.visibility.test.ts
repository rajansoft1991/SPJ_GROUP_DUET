/**
 * Business master visibility uses stable group keys and an explicit type-id mapping.
 * Labels, translated names and unmapped ids never decide the group. Synthetic data only.
 */
import { describe, expect, it } from "vitest";
import { DESTINATIONS } from "./menu";
import { ADMINISTRATION_SETTING, BUSINESS_MASTER_MENUS, COMMON_MASTERS, SETUP_MENUS, businessGroupVisible, proposedMenuLinks, visibleBusinessMenus } from "./proposed-master-menu";
import type { BusinessMenuMapping, PermissionsResponse } from "./types";
import { company, perms, T, world } from "@/test/world";

const titles = (nodes: { title: string }[]) => nodes.map((n) => n.title);

function mapped(typeId: string, group: BusinessMenuMapping["group"], setup?: BusinessMenuMapping["setup"]): BusinessMenuMapping {
  return { typeId, group, setup };
}

function ctx(types: { typeId: string; category: string; subCategory: string; type: string; primary: boolean; categoryId: string; subCategoryId: string }[], extra: Partial<PermissionsResponse> = {}) {
  const c = company("c-biz", "BIZ", "Synthetic Business", types, [], true);
  return { company: c, perms: perms(c, { modules: ["admin", "inventory"], permissions: { "inventory.godown": ["VIEW"] }, ...extra }) };
}

describe("business master visibility", () => {
  it("keeps every proposed link on its own route", () => {
    const rows = [...proposedMenuLinks(ADMINISTRATION_SETTING), ...proposedMenuLinks(COMMON_MASTERS), ...proposedMenuLinks(SETUP_MENUS), ...proposedMenuLinks(BUSINESS_MASTER_MENUS)];
    expect(rows).toHaveLength(51);
    expect(new Set(rows.map((row) => row.key)).size).toBe(51);
    expect(new Set(rows.map((row) => row.path)).size).toBe(51);
    const dest = new Map(DESTINATIONS.map((row) => [row.key, row.path]));
    for (const row of rows) expect(dest.get(row.key)).toBe(row.path);
  });

  it("does not guess a group from category, subcategory or type labels", () => {
    const neutral = [{ ...T.mfms, category: "General", subCategory: "General", type: "CNF" }];
    const fuel = [{ ...T.mfms, category: "General", subCategory: "General", type: "Fuel On Call" }];
    const water = [{ ...T.mfms, type: "Water Pump" }];
    const handling = [{ ...T.mfms, type: "Handling Equipment" }];
    for (const types of [neutral, fuel, water, handling]) {
      const { company: c, perms: p } = ctx(types);
      expect(businessGroupVisible("warehousing", c, p, false)).toBe(false);
      expect(businessGroupVisible("petroleum", c, p, false)).toBe(false);
      expect(businessGroupVisible("ht", c, p, false)).toBe(false);
      expect(titles(visibleBusinessMenus(BUSINESS_MASTER_MENUS, c, p, false))).toEqual(["Shared Master"]);
    }
  });

  it("shows the mapped group for H&T, CNF, Fixed Pump, Moving Pump and Distribution", () => {
    const cases = [
      { type: "Handling", id: "t-ht", map: mapped("t-ht", "ht"), shown: "H&T Masters", hidden: ["Petroleum Masters", "Warehousing Masters", "Distribution Masters"] },
      { type: "CNF", id: "t-cnf", map: mapped("t-cnf", "warehousing"), shown: "Warehousing Masters", hidden: ["Petroleum Masters", "H&T Masters", "Distribution Masters"] },
      { type: "Fixed Pump", id: "t-fix", map: mapped("t-fix", "petroleum", "fixed"), shown: "Petroleum Masters", hidden: ["H&T Masters", "Warehousing Masters", "Distribution Masters"] },
      { type: "Fuel On Call", id: "t-move", map: mapped("t-move", "petroleum", "moving"), shown: "Petroleum Masters", hidden: ["H&T Masters", "Warehousing Masters", "Distribution Masters"] },
      { type: "Distribution", id: "t-dist", map: mapped("t-dist", "distribution"), shown: "Distribution Masters", hidden: ["Petroleum Masters", "H&T Masters", "Warehousing Masters"] },
    ] as const;
    for (const row of cases) {
      const types = [{ ...T.mfms, typeId: row.id, type: row.type, category: "Neutral", subCategory: "Neutral" }];
      const { company: c, perms: p } = ctx(types, { businessMenus: { status: "ready", mappings: [row.map] } });
      const shown = titles(visibleBusinessMenus(BUSINESS_MASTER_MENUS, c, p, false));
      expect(shown).toContain(row.shown);
      for (const hide of row.hidden) expect(shown).not.toContain(hide);
    }
  });

  it("keeps visibility when labels are renamed, translated or misleading", () => {
    const types = [{ ...T.mfms, typeId: "t-ht", type: "Water Pump", category: "पेट्रोलियम", subCategory: "Handling Equipment" }];
    const { company: c, perms: p } = ctx(types, { businessMenus: { status: "ready", mappings: [mapped("t-ht", "ht")] } });
    expect(titles(visibleBusinessMenus(BUSINESS_MASTER_MENUS, c, p, false))).toEqual(["Shared Master", "H&T Masters"]);
  });

  it("hides an unmapped type id and a mapping whose module is off", () => {
    const types = [{ ...T.mfms, typeId: "t-ht", type: "H&T" }];
    const unmapped = ctx(types, { businessMenus: { status: "ready", mappings: [mapped("other", "ht")] } });
    expect(businessGroupVisible("ht", unmapped.company, unmapped.perms, false)).toBe(false);
    const off = ctx(types, {
      modules: ["admin"],
      businessMenus: { status: "ready", mappings: [{ typeId: "t-ht", group: "ht", module: "inventory" }] },
    });
    expect(businessGroupVisible("ht", off.company, off.perms, false)).toBe(false);
  });

  it("limits a mixed company to the user's permitted type and unions groups at company level", () => {
    const types = [
      { ...T.mfms, typeId: "t-ht", type: "Neutral H" },
      { ...T.mfms, typeId: "t-cnf", type: "Neutral C" },
    ];
    const c = company("c-mix", "MIX", "Mixed", types, [
      { id: "b1", code: "B1", name: "One", kind: "branch", types: ["t-ht"], scoped: true },
    ], false);
    const limited = perms(c, {
      modules: ["admin", "inventory"],
      permissions: {},
      branchTypePermissions: { b1: { "t-ht": { "inventory.godown": ["VIEW"] } } },
      businessMenus: { status: "ready", mappings: [mapped("t-ht", "ht"), mapped("t-cnf", "warehousing")] },
    });
    expect(titles(visibleBusinessMenus(BUSINESS_MASTER_MENUS, c, limited, false))).toEqual(["H&T Masters"]);
    const wide = perms({ ...c, allBranches: true, scopedAll: true }, {
      modules: ["admin", "inventory"],
      permissions: { "inventory.godown": ["VIEW"] },
      businessMenus: { status: "ready", mappings: [mapped("t-ht", "ht"), mapped("t-cnf", "warehousing")] },
    });
    expect(titles(visibleBusinessMenus(BUSINESS_MASTER_MENUS, { ...c, allBranches: true, scopedAll: true }, wide, false))).toEqual([
      "Shared Master", "H&T Masters", "Warehousing Masters",
    ]);
  });

  it("shows only the applicable petroleum setup subgroups", () => {
    const fixed = ctx([{ ...T.mfms, typeId: "t-fix", type: "Neutral" }], {
      businessMenus: { status: "ready", mappings: [mapped("t-fix", "petroleum", "fixed")] },
    });
    const moving = ctx([{ ...T.mfms, typeId: "t-move", type: "Neutral" }], {
      businessMenus: { status: "ready", mappings: [mapped("t-move", "petroleum", "moving")] },
    });
    const fixedMenu = visibleBusinessMenus(BUSINESS_MASTER_MENUS, fixed.company, fixed.perms, false).find((n) => n.key === "petroleum");
    const movingMenu = visibleBusinessMenus(BUSINESS_MASTER_MENUS, moving.company, moving.perms, false).find((n) => n.key === "petroleum");
    expect(fixedMenu?.children?.map((n) => n.title)).toEqual(["Fixed Pump Setup", "Fuel Tanker Setup", "Pump Commercial Setup"]);
    expect(movingMenu?.children?.map((n) => n.title)).toEqual(["Moving Pump Setup", "Fuel Tanker Setup", "Pump Commercial Setup"]);
    const both = ctx([{ ...T.mfms, typeId: "t-both", type: "Neutral" }], {
      businessMenus: { status: "ready", mappings: [mapped("t-both", "petroleum", "fixed"), mapped("t-both", "petroleum", "moving")] },
    });
    const bothMenu = visibleBusinessMenus(BUSINESS_MASTER_MENUS, both.company, both.perms, false).find((n) => n.key === "petroleum");
    expect(bothMenu?.children?.map((n) => n.title)).toEqual(["Fixed Pump Setup", "Moving Pump Setup", "Fuel Tanker Setup", "Pump Commercial Setup"]);
  });

  it("hides a mapped group for create-only and unrelated unit rights", () => {
    const types = [{ ...T.mfms, typeId: "t-ht", type: "Neutral" }];
    const created = ctx(types, {
      permissions: { "inventory.godown": ["CREATE"] },
      businessMenus: { status: "ready", mappings: [mapped("t-ht", "ht")] },
    });
    expect(businessGroupVisible("ht", created.company, created.perms, false)).toBe(false);
    const units = ctx(types, {
      permissions: { "master.uom": ["VIEW"] },
      businessMenus: { status: "ready", mappings: [{ typeId: "t-ht", group: "ht", module: "inventory" }], typeModules: { "t-ht": ["inventory"] } },
    });
    expect(businessGroupVisible("ht", units.company, units.perms, false)).toBe(false);
  });

  it("keeps unmapped display-only groups in owner preview and hides them from a user with no grants", () => {
    const { sdfa } = world();
    const none = perms(sdfa, { modules: ["admin"], permissions: {}, businessMenus: { status: "unavailable", mappings: [], reason: "No business module mapping is installed." } });
    expect(titles(visibleBusinessMenus(BUSINESS_MASTER_MENUS, sdfa, none, false))).toEqual([]);
    const preview = perms(sdfa, { groupAdmin: true, modules: ["admin"], permissions: {}, businessMenus: { status: "unavailable", mappings: [] } });
    expect(titles(visibleBusinessMenus(BUSINESS_MASTER_MENUS, sdfa, preview, true))).toEqual([
      "Shared Master", "Petroleum Masters", "Distribution Masters", "H&T Masters", "Warehousing Masters",
    ]);
  });
});
