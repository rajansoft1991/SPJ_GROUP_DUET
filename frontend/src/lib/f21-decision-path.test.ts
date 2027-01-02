/**
 * F21 (docs/F21_MODULE_DECISION_PATH.md): the screen side of the module decision path. The same
 * account and scope give the same pages in both menu styles, in search and in the selector views
 * 05 (company), 04 (line of business) and 07 (branch); a view or a style never adds a page, and a
 * module that is off removes its pages whatever rights are listed. The server refuses the same
 * calls on its own (TestF21ModuleDecisionPath). Synthetic data only.
 */
import { describe, expect, it } from "vitest";
import { ACTIONS_NEW, DESTINATIONS, PROPOSED_MENU_KEYS, mayOpen } from "./menu";
import { menuFor, searchEntries, type MenuStyle } from "./navigation";
import { can } from "./permissions";
import type { Action, PermissionsResponse } from "./types";
import { branch, company, perms, T } from "@/test/world";

const alpha = company("c-alp1", "ALP1", "Alpha Traders (synthetic)", [T.tradeF, T.cement], [
  branch("b-x", "BRX1", "Branch X", [T.tradeF.typeId]),
  branch("b-y", "BRY1", "Branch Y", [T.cement.typeId]),
]);
const ALL_MODULES = ["sales", "purchase", "inventory", "manufacturing", "pos", "finance", "hr", "payroll", "reports", "admin"];
const RESOURCES = [...new Set(DESTINATIONS.map((x) => x.resource))];
const every = (acts: Action[]) => Object.fromEntries(RESOURCES.map((r) => [r, acts]));

/** The three selector views, as the menu sees them: only the working branch reaches it. */
const VIEWS: { view: string; ctx: { branchId: string | null } }[] = [
  { view: "05 company", ctx: { branchId: null } },
  { view: "04 line of business", ctx: { branchId: null } },
  { view: "07 branch X", ctx: { branchId: "b-x" } },
  { view: "07 branch Y", ctx: { branchId: "b-y" } },
];
const STYLES: MenuStyle[] = ["modules", "business"];

const bothMenus = (p: PermissionsResponse, style: MenuStyle, ctx: { branchId: string | null }) =>
  [...menuFor(style, p, ctx, "operations"), ...menuFor(style, p, ctx, "masters"), ...menuFor(style, p, ctx, "admin")];
const pages = (p: PermissionsResponse, style: MenuStyle, ctx: { branchId: string | null }) =>
  bothMenus(p, style, ctx).flatMap((g) => g.items.filter((i) => !i.create).map((i) => i.key)).sort();
const entries = (p: PermissionsResponse, style: MenuStyle, ctx: { branchId: string | null }) =>
  bothMenus(p, style, ctx).flatMap((g) => g.items.flatMap((i) => i.creates?.map((c) => c.key) ?? [])).sort();
const searched = (p: PermissionsResponse, ctx: { branchId: string | null }) => searchEntries(p, ctx).map((e) => e.item.key);

const ACCOUNTS: { name: string; p: PermissionsResponse }[] = [
  { name: "store viewer", p: perms(alpha, { modules: ALL_MODULES, operationalScope: "off", permissions: { "inventory.item": ["VIEW", "READ"] } }) },
  { name: "full rights", p: perms(alpha, { modules: ALL_MODULES, operationalScope: "off", permissions: every(["VIEW", "CREATE", "EDIT", "APPROVE"]) }) },
  {
    name: "branch X clerk",
    p: perms(alpha, {
      modules: ALL_MODULES, operationalScope: "enforce",
      branchPermissions: { "b-x": { "inventory.item": ["VIEW", "CREATE"], "sales.invoice": ["VIEW", "CREATE"] } },
      scopedBranchPermissions: { "b-x": { "inventory.item": ["VIEW", "CREATE"], "sales.invoice": ["VIEW", "CREATE"] } },
    }),
  },
  { name: "no grant", p: perms(alpha, { modules: ALL_MODULES, operationalScope: "off" }) },
];

describe("F21: one decision path for menus, search and selector views", () => {
  for (const { name, p } of ACCOUNTS) {
    it(`${name}: the same pages in both styles, in search and in views 05, 04 and 07`, () => {
      const base = pages(p, "modules", VIEWS[0].ctx);
      for (const { ctx } of VIEWS) {
        for (const style of STYLES) expect(pages(p, style, ctx)).toEqual(base);
        const found = searched(p, ctx);
        for (const k of base) expect(found).toContain(k);
        // Search offers nothing the menus do not.
        const setup = DESTINATIONS.filter((x) => (PROPOSED_MENU_KEYS.has(x.key) || x.business === "group" || x.key === "admin.dashboard") && mayOpen(p, x.module, x)).map((x) => x.key);
        const menuKeys = new Set([...pages(p, "modules", ctx), ...entries(p, "modules", ctx), "masters.dashboard", ...entries(p, "business", ctx), ...setup]);
        for (const k of found) expect(menuKeys.has(k)).toBe(true);
      }
    });

    it(`${name}: a new-entry link appears only where the same right allows it`, () => {
      for (const { ctx } of VIEWS) {
        for (const key of entries(p, "business", ctx)) {
          const a = ACTIONS_NEW.find((x) => x.key === key)!;
          expect(can(p, a.resource, "CREATE", ctx.branchId)).toBe(true);
        }
      }
    });
  }

  it("views 05 and 04 give exactly the same menu: choosing a line of business adds and removes nothing", () => {
    for (const { p } of ACCOUNTS) for (const style of STYLES) {
      expect(bothMenus(p, style, VIEWS[1].ctx)).toEqual(bothMenus(p, style, VIEWS[0].ctx));
    }
  });

  it("branch view 07 changes only new-entry links, never the pages", () => {
    const clerk = ACCOUNTS[2].p;
    expect(entries(clerk, "business", { branchId: "b-x" })).toContain("new.sales-invoice");
    expect(entries(clerk, "business", { branchId: "b-y" })).not.toContain("new.sales-invoice");
    expect(pages(clerk, "business", { branchId: "b-y" })).toEqual(pages(clerk, "business", { branchId: "b-x" }));
  });

  it("a module that is off removes its pages in every style and view, whatever rights are listed", () => {
    const off = perms(alpha, { modules: ALL_MODULES.filter((m) => m !== "inventory"), operationalScope: "off", permissions: every(["VIEW", "CREATE"]) });
    for (const { ctx } of VIEWS) {
      for (const style of STYLES) expect(pages(off, style, ctx).some((k) => k.startsWith("inventory."))).toBe(false);
      expect(searchEntries(off, ctx).some((e) => e.item.path.startsWith("inventory/"))).toBe(false);
    }
  });

  it("an account with no grant sees no business page in any style or view", () => {
    const none = ACCOUNTS[3].p;
    for (const { ctx } of VIEWS) for (const style of STYLES) expect(pages(none, style, ctx)).toEqual([]);
  });
});
