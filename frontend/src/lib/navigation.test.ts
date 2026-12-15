/**
 * MASTER-01: one source of navigation. Both menus and search come from the same table, show the
 * same pages under the same rights, and a menu style never adds access. Synthetic data only.
 */
import { describe, expect, it } from "vitest";
import { ACTIONS_NEW, DESTINATIONS, MENU, visibleMenu } from "./menu";
import { businessMenu, contextSummary, loadMenuStyle, menuFor, saveMenuStyle, searchEntries } from "./navigation";
import type { Action, PermissionsResponse } from "./types";
import { perms, T, world } from "@/test/world";

const ALL_MODULES = ["sales", "purchase", "inventory", "manufacturing", "pos", "finance", "hr", "payroll", "reports", "admin"];
const RESOURCES = [...new Set(DESTINATIONS.map((x) => x.resource))];
const every = (acts: Action[]) => Object.fromEntries(RESOURCES.map((r) => [r, acts]));

function p(extra: Partial<PermissionsResponse>, off = true): PermissionsResponse {
  const { sdfa } = world();
  return perms(sdfa, { modules: ALL_MODULES, operationalScope: off ? "off" : "enforce", ...extra });
}
const full = () => p({ permissions: every(["VIEW", "CREATE", "EDIT", "APPROVE"]), scopedPermissions: every(["VIEW", "CREATE", "EDIT", "APPROVE"]), groupAdmin: true, superAdmin: true });

const keys = (groups: { items: { key: string; create?: boolean }[] }[], creates = false) =>
  groups.flatMap((g) => g.items.filter((i) => !!i.create === creates).map((i) => i.key));

/** The Modules menu exactly as it was before MASTER-01 (routes, titles, order): bookmarks keep working. */
const LEGACY = [
  "Sales:sales/quotations,sales/orders,sales/invoices,sales/credit-notes,sales/einvoices,sales/ewaybills,sales/customers",
  "Purchase:purchase/orders,purchase/receipts,purchase/bills,purchase/debit-notes,purchase/suppliers",
  "Inventory:inventory/items,inventory/transfers,inventory/adjustments,inventory/ledger",
  "Manufacturing:manufacturing/boms,manufacturing/production",
  "Point of sale:pos/sales,pos/returns,pos/sessions",
  "Finance:finance/journals,finance/accounts,finance/payments,finance/tds,finance/bank,finance/closing",
  "HR:hr/employees,hr/attendance,hr/leave",
  "Payroll:payroll/runs,payroll/payslips,payroll/settings",
  "Reports:reports/sales,reports/purchase,reports/inventory,reports/finance,reports/gst",
  "Group Business:admin/group,admin/business-categories,admin/sub-categories,admin/business-types,admin/group-companies,admin/group-branches",
  "Administration:admin/company,admin/branches,admin/users,admin/roles,admin/audit,admin/recycle-bin,admin/backups",
];

describe("one table of pages", () => {
  it("keys are unique and stable, and each page has one route", () => {
    const all = [...DESTINATIONS.map((x) => x.key), ...ACTIONS_NEW.map((a) => a.key)];
    expect(new Set(all).size).toBe(all.length);
    expect(new Set(DESTINATIONS.map((x) => x.path)).size).toBe(DESTINATIONS.length);
    expect(new Set(ACTIONS_NEW.map((x) => x.path)).size).toBe(ACTIONS_NEW.length);
  });

  it("the Modules menu keeps its groups, titles, routes and order", () => {
    expect(MENU.map((g) => `${g.title}:${g.items.map((i) => i.path).join(",")}`)).toEqual(LEGACY);
  });

  it("each create entry point opens the editor its own page's Add button opens", () => {
    for (const a of ACTIONS_NEW) {
      const page = DESTINATIONS.find((x) => x.key === a.of)!;
      expect(a.path.split("?")[0], a.key).toBe(`${page.path}/new`);
      expect(a.resource).toBe(page.resource);
      expect(a.module).toBe(page.module);
    }
    // Payment and receipt use the payments page's own two buttons.
    expect(ACTIONS_NEW.find((a) => a.key === "new.receipt")!.path).toBe("finance/payments/new?kind=receipt");
    expect(ACTIONS_NEW.find((a) => a.key === "new.payment")!.path).toBe("finance/payments/new?kind=payment");
  });

  it("with every right, both menus hold exactly the same pages, each once, and no empty group", () => {
    const m = visibleMenu(full());
    const b = businessMenu(full(), { branchId: null });
    expect(keys(b).sort()).toEqual(keys(m).sort());
    expect(new Set(keys(b)).size).toBe(keys(b).length);
    expect(keys(m)).toHaveLength(DESTINATIONS.length);
    for (const g of [...m, ...b]) expect(g.items.length, g.key).toBeGreaterThan(0);
    expect(keys(b, true)).toEqual(ACTIONS_NEW.map((a) => a.key));
  });

  it("Business groups daily work by purpose, frequent entries first", () => {
    const b = businessMenu(full(), { branchId: null });
    expect(b.map((g) => g.title)).toEqual([
      "Vouchers & transactions", "Orders & workflows", "Registers", "HR & payroll", "Compliance & closing", "Reports", "Masters", "Administration", "Group Business",
    ]);
    expect(b[0].items.slice(0, 6).map((i) => i.title)).toEqual(["Sales invoice", "Purchase bill", "Receipt", "Payment", "Journal", "Stock transfer"]);
    expect(b.find((g) => g.title === "Registers")!.items.map((i) => i.path)).toContain("sales/invoices");
    // Masters say honestly that they are this company's own.
    const masters = b.find((g) => g.title === "Masters")!;
    expect(masters.note).toMatch(/this company's/);
    expect(masters.items.filter((i) => i.scope === "company-master").map((i) => i.key)).toEqual(
      ["sales.customers", "purchase.suppliers", "inventory.items", "manufacturing.boms", "finance.accounts"],
    );
  });
});

describe("rights decide; a menu style never adds access", () => {
  const same = (perm: PermissionsResponse, branchId: string | null = null) => {
    const m = keys(menuFor("modules", perm, { branchId }));
    const b = keys(menuFor("business", perm, { branchId }));
    expect([...b].sort()).toEqual([...m].sort());
    return m;
  };

  it("read-only: the same pages, and no new-entry links", () => {
    const perm = p({ permissions: every(["VIEW", "READ", "PRINT", "DOWNLOAD"]) });
    expect(same(perm).length).toBeGreaterThan(20);
    expect(keys(businessMenu(perm, { branchId: null }), true)).toEqual([]);
  });

  it("report-only: only the reports, in both menus", () => {
    const perm = p({ permissions: { "reports.sales": ["VIEW"], "reports.gst": ["VIEW"] } });
    expect(same(perm)).toEqual(["reports.sales", "reports.gst"]);
    expect(businessMenu(perm, { branchId: null }).map((g) => g.title)).toEqual(["Reports"]);
  });

  it("entry without VIEW: no page and no new-entry link in either menu", () => {
    const perm = p({ permissions: { "sales.invoice": ["CREATE"] } });
    expect(same(perm)).toEqual([]);
    expect(keys(businessMenu(perm, { branchId: null }), true)).toEqual([]);
  });

  it("a disabled module stays unavailable in both menus and in search", () => {
    const perm = p({ modules: ALL_MODULES.filter((x) => x !== "sales"), permissions: every(["VIEW", "CREATE"]) });
    const m = same(perm);
    expect(m.some((k) => k.startsWith("sales."))).toBe(false);
    expect(keys(businessMenu(perm, { branchId: null }), true).filter((k) => ["new.sales-invoice", "new.credit-note", "new.quotation", "new.sales-order"].includes(k))).toEqual([]);
    expect(searchEntries(perm, { branchId: null }).some((e) => e.item.path.startsWith("sales/"))).toBe(false);
  });

  it("branch-limited: new entries only where the user may create; the pages stay the same", () => {
    const perm = p({
      permissions: {},
      branchPermissions: { "b-pl": { "sales.invoice": ["VIEW", "CREATE"] }, "b-pc": { "sales.invoice": ["VIEW"] } },
      scopedBranchPermissions: { "b-pl": { "sales.invoice": ["VIEW", "CREATE"] }, "b-pc": { "sales.invoice": ["VIEW"] } },
    });
    for (const b of ["b-pl", "b-pc", null]) same(perm, b);
    expect(keys(businessMenu(perm, { branchId: "b-pl" }), true)).toEqual(["new.sales-invoice"]);
    expect(keys(businessMenu(perm, { branchId: "b-pc" }), true)).toEqual([]);
  });

  it("administration needs a company-wide right; group and backup pages keep their own gates", () => {
    const perm = p({ branchPermissions: { "b-pl": { "admin.user": ["VIEW"] } }, permissions: { "admin.audit": ["VIEW"], "admin.company": ["VIEW"] } });
    expect(same(perm)).toEqual(["admin.company", "admin.audit"]);
    const ga = p({ permissions: { "admin.company": ["VIEW"] }, groupAdmin: true });
    expect(same(ga)).toEqual(["group.group", "group.categories", "group.sub-categories", "group.types", "group.companies", "group.branches", "admin.company"]);
    expect(same(p({ permissions: { "admin.company": ["VIEW"] }, superAdmin: true }))).toEqual(["admin.company", "admin.backups"]);
  });

  it("while the rule is enforced, a right from a type grant alone offers no new entry (as the page's own button)", () => {
    const enforced = p({ permissions: { "sales.invoice": ["VIEW", "CREATE"] }, scopedPermissions: { "sales.invoice": ["VIEW"] } }, false);
    expect(keys(businessMenu(enforced, { branchId: null }), true)).toEqual([]);
    const off = p({ permissions: { "sales.invoice": ["VIEW", "CREATE"] }, scopedPermissions: { "sales.invoice": ["VIEW"] } });
    expect(keys(businessMenu(off, { branchId: null }), true)).toEqual(["new.sales-invoice"]);
  });

  it("search lists each page and entry once, whatever menu style is shown", () => {
    const e = searchEntries(full(), { branchId: null });
    const ids = e.map((x) => x.item.key);
    expect(new Set(ids).size).toBe(ids.length);
    expect(ids).toHaveLength(DESTINATIONS.length + ACTIONS_NEW.length);
  });
});

describe("the context the Business menu shows", () => {
  const { sdfa, danb } = world();
  it("says company-level work plainly and never takes the first or primary type", () => {
    expect(contextSummary(sdfa, { branchId: null, typeId: null })).toMatchObject({ branch: "Company level · no branch chosen", business: "Company-level work · no line of business", typed: false });
    // Palamu has two types and none is chosen: not the primary (Fertilizer Retail), not the first.
    expect(contextSummary(sdfa, { branchId: "b-pl", typeId: null })).toMatchObject({ branch: "Palamu (OVPL)", business: "Line of business not chosen yet", typed: false });
    expect(contextSummary(sdfa, { branchId: "b-gw", typeId: null }).business).toBe("No line of business set up at this branch");
    expect(contextSummary(danb, { branchId: null, typeId: null }).branch).toBe("No branch set up yet");
  });
  it("shows Category › Sub-Category › Type, company and branch for a chosen line of business", () => {
    expect(contextSummary(sdfa, { branchId: "b-pc", typeId: T.cement.typeId })).toEqual({
      company: "Sri Durga Fertilizer Agency", branch: "Palamu Cement (OVPC)", business: "Construction › Cement › Cement Dealership", typed: true,
    });
  });
  it("an access-review branch says so", () => {
    const w = world({ wide: false });
    const c = { ...w.sdfa, branches: w.sdfa.branches.map((b) => (b.id === "b-rn" ? { ...b, scoped: false } : b)) };
    expect(contextSummary(c, { branchId: "b-rn", typeId: null }).business).toBe("Access review needed at this branch");
  });
});

describe("the saved choice", () => {
  it("is kept per user and per group, and only as the word business or modules", () => {
    expect(loadMenuStyle("u1", "g1")).toBeNull();
    saveMenuStyle("u1", "g1", "business");
    expect(loadMenuStyle("u1", "g1")).toBe("business");
    expect(loadMenuStyle("u2", "g1")).toBeNull();
    expect(loadMenuStyle("u1", "g2")).toBeNull();
    localStorage.setItem("spj-menu-style:u3:g1", "admin");
    expect(loadMenuStyle("u3", "g1")).toBeNull();
  });
});

describe("no link to an unbuilt feature", () => {
  it("every page and new-entry link has its own built screen (never the generic placeholder frame)", async () => {
    const { existsSync } = await import("node:fs");
    for (const x of [...DESTINATIONS, ...ACTIONS_NEW]) {
      const file = `src/app/c/[companyId]/${x.path.split("?")[0]}/page.tsx`;
      expect(existsSync(file), `${x.key}: ${file}`).toBe(true);
    }
  });
});
