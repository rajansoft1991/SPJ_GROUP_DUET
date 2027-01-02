/**
 * MASTER-01: one source of navigation. Both menus and search come from the same table, show the
 * same pages under the same rights, and a menu style never adds access. Synthetic data only.
 */
import { describe, expect, it } from "vitest";
import { ACTIONS_NEW, DESTINATIONS, ENTRY_HINT, ENTRY_LABEL, GROUP_MASTER_RESOURCES, MENU, NAV_SECTIONS, menuHeading, pluginMenuGroups, visibleMenu, type Destination, type EntryScope, type MenuGroup } from "./menu";
import { PLUGIN_MODULES } from "./modules-build";
import { MASTER_RESOURCES } from "./masters";
import {
  BUSINESS_SECTIONS, businessMenu, contextSummary, loadMenuStyle, menuFor, navSections, orderedGroups, resolveActive, saveMenuStyle, searchEntries, unclassifiedGroups,
} from "./navigation";
import type { Action, PermissionsResponse } from "./types";
import { perms, T, world } from "@/test/world";

const ALL_MODULES = ["sales", "purchase", "inventory", "manufacturing", "pos", "pump", "finance", "hr", "payroll", "reports", "admin"];
const RESOURCES = [...new Set(DESTINATIONS.map((x) => x.resource))];
const every = (acts: Action[]) => Object.fromEntries(RESOURCES.map((r) => [r, acts]));

function p(extra: Partial<PermissionsResponse>, off = true): PermissionsResponse {
  const { sdfa } = world();
  return perms(sdfa, { modules: ALL_MODULES, operationalScope: off ? "off" : "enforce", ...extra });
}
const full = () => p({ permissions: every(["VIEW", "CREATE", "EDIT", "APPROVE"]), scopedPermissions: every(["VIEW", "CREATE", "EDIT", "APPROVE"]), groupAdmin: true, superAdmin: true });

const keys = (groups: { items: { key: string; create?: boolean; creates?: { key: string }[] }[] }[], creates = false) =>
  creates
    ? groups.flatMap((g) => g.items.flatMap((i) => i.creates?.map((c) => c.key) ?? []))
    : groups.flatMap((g) => g.items.map((i) => i.key));

/**
 * The Modules menu as it was before MASTER-01 (routes, titles, order), so bookmarks keep working.
 * MASTER-02 adds one group, Masters (the group masters), and changes no existing route.
 */
const LEGACY = [
  "Sales:sales/quotations,sales/orders,sales/invoices,sales/delivery-challans,sales/credit-notes",
  "Purchase:purchase/orders,purchase/receipts,purchase/bills,purchase/debit-notes",
  "Inventory:masters/units,masters/product-groups,masters/product-sub-groups,masters/product-categories,masters/manufacturers,masters/packing-sizes,masters/products,inventory/items,inventory/godowns,inventory/transfers,inventory/adjustments,inventory/packs,inventory/godown-transfers,inventory/godown-stock,inventory/ledger",
  "Reference lists:masters/geography-import,masters/ref/countries,masters/ref/states,masters/ref/districts,masters/ref/sub-districts,masters/ref/blocks,masters/ref/towns,masters/ref/villages,masters/ref/police-stations,masters/ref/post-offices,masters/ref/payment-modes,masters/ref/adjustment-reasons,masters/ref/banks,masters/ref/bank-branches,masters/ref/brands,masters/ref/hsn-sac,masters/ref/tds-sections,masters/ref/tcs-sections,masters/ref/departments,masters/ref/designations",
  "Manufacturing:manufacturing/boms,manufacturing/production",
  "Point of sale:pos/sales,pos/returns,pos/sessions",
  "Finance:finance/journals,finance/day-book,finance/accounts,finance/cost-centres,finance/years,finance/payments,finance/tds,finance/bank,finance/closing",
  "HR:hr/employees,hr/attendance,hr/leave",
  "Payroll:payroll/runs,payroll/payslips,payroll/settings",
  "Reports:reports/sales,reports/purchase,reports/receivable-ageing,reports/payable-ageing,reports/mis,reports/inventory,reports/finance,reports/gst,reports/consolidated,sales/einvoices,sales/ewaybills",
  "Party Masters:sales/customers,purchase/suppliers,masters/parties,masters/ledgers",
    // Petroleum (plug-in, Duet D3): vouchers and reports by the kind of work, masters apart. The
  // routes pump/days, pump/orders, pump/dips, pump/report and pump/setup are unchanged.
  "Daily Update:pump/day-start,pump/tank-position,pump/meter-reading,pump/daily-mis",
  "Fixed Pump:pump/days,pump/shift-records",
  "Shift Closing:pump/closing",
  "Tank Dip:pump/dips",
  "Fuel On Call:pump/orders",
  "Petroleum reports:pump/dsr,pump/settlements,pump/stock-check,pump/report",
  "Petroleum masters:pump/mops,pump/staff-roles,pump/expense-items,pump/fleet-cards,pump/setup",
  "Group Business:admin/group,admin/business-categories,admin/sub-categories,admin/business-types,admin/group-companies,admin/group-branches",
  "Administration:admin,admin/modules,admin/company,admin/branches,admin/users,admin/roles,admin/audit,admin/recycle-bin,admin/backups,admin/business-modules",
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
    // Contra uses the journal page's New contra button.
    expect(ACTIONS_NEW.find((a) => a.key === "new.contra")!.path).toBe("finance/journals/new?type=contra");
    expect(ACTIONS_NEW.find((a) => a.key === "new.refund")!.path).toBe("finance/journals/new?type=refund");
  });

  it("with every right, both menus hold exactly the same pages, each once, and no empty group", () => {
    const m = visibleMenu(full());
    const b = businessMenu(full(), { branchId: null });
    expect(keys(b).sort()).toEqual(keys(m).sort());
    expect(new Set(keys(b)).size).toBe(keys(b).length);
    expect(keys(m)).toHaveLength(DESTINATIONS.length - 1);
    for (const g of [...m, ...b]) expect(g.items.length, g.key).toBeGreaterThan(0);
    expect(keys(b, true).sort()).toEqual(ACTIONS_NEW.map((a) => a.key).sort());
  });

  it("Master Dashboard, Business Operations and Admin Dashboard each keep their own pages", () => {
    const masters = keys(menuFor("modules", full(), { branchId: null }, "masters"));
    const operations = keys(menuFor("modules", full(), { branchId: null }, "operations"));
    const admin = keys(menuFor("modules", full(), { branchId: null }, "admin"));
    expect(masters).toEqual(expect.arrayContaining(["sales.customers", "purchase.suppliers", "masters.units"]));
    expect(masters).not.toContain("masters.dashboard");
    expect(menuFor("modules", full(), { branchId: null }, "masters").some((g) => g.key === "masters")).toBe(false);
    expect(menuFor("modules", full(), { branchId: null }, "masters").find((g) => g.key === "inventory")!.items.map((i) => i.key)).toEqual([
      "masters.units", "masters.product-groups", "masters.product-sub-groups", "masters.product-categories",
      "masters.manufacturers", "masters.packing-sizes", "masters.products", "inventory.items", "inventory.godowns",
    ]);
    expect(masters).not.toContain("sales.invoices");
    expect(operations).toEqual(expect.arrayContaining(["sales.quotations", "sales.orders", "sales.invoices", "sales.challans", "sales.credit-notes", "sales.einvoices", "purchase.bills"]));
    const reports = menuFor("modules", full(), { branchId: null }, "operations").find((g) => g.key === "reports")!;
    expect(reports.items.map((i) => i.key)).toEqual(expect.arrayContaining(["finance.daybook", "finance.tds", "inventory.godown-stock", "inventory.ledger", "sales.einvoices", "sales.ewaybills"]));
    expect(menuHeading(reports.items, reports.items.findIndex((i) => i.key === "sales.einvoices"))).toBe("E-Documents");
    expect(menuHeading(reports.items, reports.items.findIndex((i) => i.key === "sales.ewaybills"))).toBeNull();
    expect(operations).not.toContain("sales.customers");
    expect(operations).not.toContain("purchase.suppliers");
    expect(operations).not.toContain("inventory.items");
    expect(operations).not.toContain("admin.company");
    expect(operations).not.toContain("group.group");
    expect(admin).toEqual(expect.arrayContaining(["admin.dashboard", "admin.modules", "admin.company", "admin.users", "admin.roles", "admin.audit", "admin.backups", "group.group"]));
    expect(admin).not.toContain("sales.invoices");
    expect(masters).toEqual(expect.arrayContaining(["inventory.items", "finance.accounts", "hr.employees", "masters.parties"]));
    expect(menuFor("business", full(), { branchId: null }, "operations").map((g) => g.title)).toEqual([
      "Sales", "Purchase", "Stock", "Point of sale", "Manufacturing", "Finance", "HR & payroll", "Compliance & closing", "Reports",
      // Petroleum (plug-in): its kinds of work, after Common's groups.
      "Daily Update", "Fixed Pump", "Shift Closing", "Tank Dip", "Fuel On Call", "Petroleum reports",
    ]);
    expect(menuFor("business", full(), { branchId: null }, "operations").find((g) => g.title === "Sales")!.items.map((i) => i.key)).toEqual([
      "sales.quotations", "sales.orders", "sales.challans", "sales.invoices", "sales.credit-notes",
    ]);
    expect(menuFor("business", full(), { branchId: null }, "operations").find((g) => g.title === "Purchase")!.items.map((i) => i.key)).toEqual([
      "purchase.orders", "purchase.receipts", "purchase.bills", "purchase.debit-notes",
    ]);
    const businessOps = menuFor("business", full(), { branchId: null }, "operations");
    const moduleOps = menuFor("modules", full(), { branchId: null }, "operations");
    for (const groups of [businessOps, moduleOps]) {
      const reports = groups.find((g) => g.title === "Reports")!.items.map((i) => i.key);
      for (const key of ["finance.daybook", "finance.tds", "inventory.godown-stock", "inventory.ledger"]) {
        expect(reports.filter((k) => k === key)).toHaveLength(1);
        expect(groups.flatMap((g) => g.items.map((i) => i.key)).filter((k) => k === key)).toHaveLength(1);
      }
      expect(reports).toEqual(expect.arrayContaining(["sales.einvoices", "sales.ewaybills"]));
      expect(groups.find((g) => g.title === "Sales")!.items.map((i) => i.key)).toEqual(expect.arrayContaining(["sales.invoices", "sales.credit-notes"]));
      expect(groups.find((g) => g.title === "Purchase")!.items.map((i) => i.key)).toEqual(expect.arrayContaining(["purchase.bills", "purchase.debit-notes"]));
    }
    expect(menuFor("business", full(), { branchId: null }, "operations").map((g) => g.title)).not.toContain("Masters");
    expect(menuFor("business", full(), { branchId: null }, "operations").map((g) => g.title)).not.toContain("Party Masters");
    expect(menuFor("business", full(), { branchId: null }, "operations").map((g) => g.title)).not.toContain("Administration");
    expect(menuFor("business", full(), { branchId: null }, "operations").map((g) => g.title)).not.toContain("Orders & workflows");
    expect(menuFor("business", full(), { branchId: null }, "operations").map((g) => g.title)).not.toContain("Registers");
    expect([...masters, ...operations, ...admin].sort()).toEqual(DESTINATIONS.map((d) => d.key).filter((k) => k !== "masters.dashboard").sort());
    expect(keys(menuFor("business", full(), { branchId: null }, "operations"))).not.toContain("sales.customers");
    const customerOnly = p({ permissions: { "sales.customer": ["VIEW"] } });
    expect(keys(menuFor("modules", customerOnly, null, "masters"))).toEqual(["sales.customers"]);
    expect(menuFor("modules", customerOnly, null, "admin")).toEqual([]);
  });

  it("Business groups daily work by purpose, frequent entries first", () => {
    const b = businessMenu(full(), { branchId: null });
    expect(b.map((g) => g.title)).toEqual([
      "Orders & workflows", "Registers", "HR & payroll", "Compliance & closing", "Reports", "Masters", "Party Masters", "Group Business", "Administration",
      "Daily Update", "Fixed Pump", "Shift Closing", "Tank Dip", "Fuel On Call", "Petroleum reports",
    ]);
    expect(b.find((g) => g.title === "Registers")!.items.find((i) => i.key === "sales.invoices")!.creates?.map((c) => c.title)).toEqual(["Sales invoice"]);
    expect(b.find((g) => g.title === "Registers")!.items.map((i) => i.path)).toContain("sales/invoices");
    // Masters say honestly that they are this company's own.
    const masters = b.find((g) => g.title === "Masters")!;
    expect(masters.note).toMatch(/this company's/);
    expect(masters.items.filter((i) => i.scope === "group-master").map((i) => i.key)).toEqual([
      "masters.units", "masters.product-groups", "masters.product-sub-groups", "masters.product-categories",
      "masters.manufacturers", "masters.packing-sizes", "masters.products",
      "masters.geography-import",
      "masters.ref.countries", "masters.ref.states", "masters.ref.districts", "masters.ref.sub-districts",
      "masters.ref.blocks", "masters.ref.towns", "masters.ref.villages", "masters.ref.police-stations", "masters.ref.post-offices",
      "masters.ref.payment-modes", "masters.ref.adjustment-reasons", "masters.ref.banks", "masters.ref.bank-branches",
      "masters.ref.brands", "masters.ref.hsn-sac", "masters.ref.tds-sections", "masters.ref.tcs-sections",
      "masters.ref.departments", "masters.ref.designations",
    ]);
    expect(masters.items.filter((i) => i.scope === "company-master").map((i) => i.key)).toEqual(
      ["inventory.items", "inventory.godowns", "manufacturing.boms", "finance.accounts", "finance.cost-centres"],
    );
    expect(b.find((g) => g.title === "Party Masters")!.items.map((i) => i.key)).toEqual(["sales.customers", "purchase.suppliers", "masters.parties", "masters.ledgers"]);
    expect(b.find((g) => g.title === "Reports")!.items.map((i) => i.key)).toEqual(expect.arrayContaining(["sales.einvoices", "sales.ewaybills"]));
  });
});

describe("rights decide; a menu style never adds access", () => {
  const same = (perm: PermissionsResponse, branchId: string | null = null) => {
    const m = [...keys(menuFor("modules", perm, { branchId }, "operations")), ...keys(menuFor("modules", perm, { branchId }, "masters")), ...keys(menuFor("modules", perm, { branchId }, "admin"))];
    const b = [...keys(menuFor("business", perm, { branchId }, "operations")), ...keys(menuFor("business", perm, { branchId }, "masters")), ...keys(menuFor("business", perm, { branchId }, "admin"))];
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
    expect(same(perm)).toEqual(["reports.sales", "reports.receivable-ageing", "reports.mis", "reports.gst", "reports.consolidated"]);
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
    expect(keys(businessMenu(perm, { branchId: "b-pl" }), true)).toEqual(["new.sales-invoice", "new.delivery-challan"]);
    expect(keys(businessMenu(perm, { branchId: "b-pc" }), true)).toEqual([]);
  });

  it("administration needs a company-wide right; group and backup pages keep their own gates", () => {
    const perm = p({ branchPermissions: { "b-pl": { "admin.user": ["VIEW"] } }, permissions: { "admin.audit": ["VIEW"], "admin.company": ["VIEW"] } });
    expect(same(perm).sort()).toEqual(["admin.audit", "admin.business-modules", "admin.company", "admin.dashboard", "admin.modules"]);
    const ga = p({ permissions: { "admin.company": ["VIEW"] }, groupAdmin: true });
    expect(same(ga).sort()).toEqual(["admin.business-modules", "admin.company", "admin.dashboard", "admin.modules", "group.branches", "group.categories", "group.companies", "group.group", "group.sub-categories", "group.types"]);
    expect(same(p({ permissions: { "admin.company": ["VIEW"] }, superAdmin: true })).sort()).toEqual(["admin.backups", "admin.business-modules", "admin.company", "admin.dashboard", "admin.modules"]);
  });

  it("while the rule is enforced, a right from a type grant alone offers no new entry (as the page's own button)", () => {
    const enforced = p({ permissions: { "sales.invoice": ["VIEW", "CREATE"] }, scopedPermissions: { "sales.invoice": ["VIEW"] } }, false);
    expect(keys(businessMenu(enforced, { branchId: null }), true)).toEqual([]);
    const off = p({ permissions: { "sales.invoice": ["VIEW", "CREATE"] }, scopedPermissions: { "sales.invoice": ["VIEW"] } });
    expect(keys(businessMenu(off, { branchId: null }), true)).toEqual(["new.sales-invoice", "new.delivery-challan"]);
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
      // A plug-in module's pages are page.mod-<module>.tsx, read as pages only in a build with it.
      const path = x.path.split("?")[0];
      const name = (PLUGIN_MODULES as readonly string[]).includes(x.module) ? `page.mod-${x.module}.tsx` : "page.tsx";
      const file = `src/app/c/[companyId]/${path}/${name}`;
      const dynamic = path.replace(/\/[^/]+$/, `/[key]/${name}`);
      expect(existsSync(file) || existsSync(`src/app/c/[companyId]/${dynamic}`), `${x.key}: ${file}`).toBe(true);
    }
  });
});

// ---------- Correction round 1 ----------

/** The entry's form, read from its route: what it sends and where its branch comes from. */
async function formOf(path: string) {
  const { readFileSync } = await import("node:fs");
  const page = readFileSync(`src/app/c/[companyId]/${path.split("?")[0]}/page.tsx`, "utf8");
  const mod = page.match(/from "@\/components\/([a-z/-]+)"/)![1];
  return readFileSync(`src/components/${mod}.tsx`, "utf8");
}

describe("where each new entry is made (point 1)", () => {
  it("every shortcut states its own entry scope, worked out from what its form actually does", async () => {
    for (const a of ACTIONS_NEW) {
      const src = await formOf(a.path);
      const sendsType = /businessTypeId/.test(src);
      const working = /startBranch\(|useEntryContext\(|label="Branch"/.test(src);
      const fromSource = /params\.get\("(order|document)"\)/.test(src);
      const session = /cash session/i.test(src);
      const actual: EntryScope = sendsType && working ? "branch-type" : working ? "branch" : fromSource ? "source" : session ? "cash-session" : (null as never);
      expect(a.entry, `${a.key}: ${a.path}`).toBe(actual);
    }
  });

  it("the fourteen shortcuts split 5 / 5 / 3 / 1, and only the five typed entries promise a line of business", () => {
    const by = (e: EntryScope) => ACTIONS_NEW.filter((a) => a.entry === e).map((a) => a.key);
    expect(by("branch-type")).toEqual(["new.sales-invoice", "new.purchase-bill", "new.quotation", "new.sales-order", "new.purchase-order"]);
    expect(by("branch")).toEqual(["new.receipt", "new.payment", "new.journal", "new.contra", "new.refund", "new.stock-transfer", "new.stock-adjustment", "new.delivery-challan", "new.godown-transfer", "new.pack-conversion"]);
    expect(by("source")).toEqual(["new.credit-note", "new.debit-note", "new.goods-receipt"]);
    expect(by("cash-session")).toEqual(["new.pos-sale"]);
    for (const e of ["branch", "cash-session"] as EntryScope[]) expect(ENTRY_HINT[e]).toMatch(/No business type is recorded/);
    for (const e of ["branch", "source", "cash-session"] as EntryScope[]) expect(ENTRY_HINT[e]).not.toMatch(/working line of business|its line of business when valid/);
  });

  it("no section note promises a line of business to every entry; masters stay labelled company masters", () => {
    for (const s of BUSINESS_SECTIONS) expect(s.note).not.toMatch(/entry takes the working branch and line of business/i);
    expect(BUSINESS_SECTIONS.find((s) => s.key === "masters")!.note).toMatch(/^Company masters/);
  });

  it("labels do not change with the context: with or without a branch or line of business, rule off or enforced", () => {
    const branchAll = full();
    for (const off of [true, false]) {
      const q = p({ permissions: branchAll.permissions, scopedPermissions: branchAll.scopedPermissions }, off);
      for (const branchId of [null, "b-pl", "b-gw"]) {
        const creates = businessMenu(q, { branchId }).flatMap((g) => g.items.flatMap((i) => i.creates ?? []));
        expect(creates.length, `${off} ${branchId}`).toBe(19);
        for (const i of creates) expect(i.entry).toBe(ACTIONS_NEW.find((a) => a.key === i.key)!.entry);
        const hints = searchEntries(q, { branchId }).filter((e) => e.item.create).map((e) => [e.item.key, e.hint]);
        expect(Object.fromEntries(hints)).toEqual(Object.fromEntries(ACTIONS_NEW.map((a) => [a.key, ENTRY_LABEL[a.entry]])));
      }
    }
  });

  it("a list's scope and its shortcut's entry scope are kept apart", () => {
    const note = ACTIONS_NEW.find((a) => a.key === "new.credit-note")!;
    expect(note.scope).toBe("branch"); // the Credit notes list follows the working branch
    expect(note.entry).toBe("source"); // a new note takes its invoice's branch
    expect(ACTIONS_NEW.find((a) => a.key === "new.pos-sale")!.entry).toBe("cash-session");
  });
});

describe("one current item (point 2)", () => {
  const business = businessMenu(full(), { branchId: "b-pl" });
  const modules = menuFor("modules", full(), null);
  const at = (menu: MenuGroup[], path: string, q = "") => resolveActive(menu, path, q)?.itemKey ?? null;

  it("each of the 14 shortcuts keeps its list as the one current item", () => {
    for (const a of ACTIONS_NEW) {
      const [path, q] = a.path.split("?");
      expect(at(business, path, q ?? ""), a.path).toBe(a.of);
    }
  });

  it("payments: the form's own default (receipt) without a kind, either kind with extra values, and a changed kind on the same path", () => {
    expect(at(business, "finance/payments/new")).toBe("finance.payments");
    expect(at(business, "finance/payments/new", "kind=receipt&party=p1&amount=10")).toBe("finance.payments");
    expect(at(business, "finance/payments/new", "kind=payment&party=s1")).toBe("finance.payments");
    expect(at(business, "finance/payments/new", "kind=other")).toBe("finance.payments");
    expect(at(business, "finance/payments")).toBe("finance.payments");
    expect(at(business, "finance/payments/x1/edit")).toBe("finance.payments");
  });

  it("detail and edit fall back to the list; New falls back to the list in Modules, which has no shortcut", () => {
    expect(at(business, "sales/invoices/i1")).toBe("sales.invoices");
    expect(at(business, "sales/invoices/i1/edit")).toBe("sales.invoices");
    expect(at(business, "sales/orders/new")).toBe("sales.orders");
    expect(at(business, "sales/orders/o1")).toBe("sales.orders");
    expect(at(modules, "sales/invoices/new")).toBe("sales.invoices");
    expect(at(modules, "finance/payments/new", "kind=payment")).toBe("finance.payments");
    expect(at(modules, "purchase/receipts/new", "order=o1")).toBe("purchase.receipts");
    expect(at(business, "dashboard")).toBeNull();
    expect(at(business, "sales/invoicesx")).toBeNull(); // a prefix must end at a slash
  });

  it("a shortcut the user may not use is not current; its list is", () => {
    const viewOnly = p({ permissions: every(["VIEW"]), scopedPermissions: every(["VIEW"]) });
    expect(at(businessMenu(viewOnly, { branchId: "b-pl" }), "sales/invoices/new")).toBe("sales.invoices");
  });
});

describe("sections by stable id (point 3)", () => {
  it("every group has a known section; Group Business sits under Organisation in both menus", () => {
    expect(unclassifiedGroups(MENU)).toEqual([]);
    expect(unclassifiedGroups(businessMenu(full(), { branchId: "b-pl" }))).toEqual([]);
    for (const menu of [visibleMenu(full()), businessMenu(full(), { branchId: "b-pl" })]) {
      const org = navSections(menu).find((s) => s.id === "organisation")!;
      expect(org.label).toBe("Organisation");
      expect(org.groups.map((g) => g.title)).toEqual(["Group Business"]);
    }
    expect(navSections(visibleMenu(full())).map((s) => s.id)).toEqual(["operations", "modules", "insights", "setup", "organisation", "system"]);
    expect(navSections(businessMenu(full(), { branchId: "b-pl" })).map((s) => s.id)).toEqual(["daily", "operations", "insights", "setup", "organisation", "system"]);
  });

  it("separated groups of one section are grouped once, in the approved order, each group once", () => {
    const m = visibleMenu(full());
    const reordered = [m[0], m.find((g) => g.key === "reports")!, ...m.filter((g) => g.key !== "reports" && g !== m[0])];
    const s = navSections(reordered);
    expect(s.map((x) => x.id)).toEqual(["operations", "modules", "insights", "setup", "organisation", "system"]);
    expect(new Set(s.map((x) => x.id)).size).toBe(s.length);
    expect(s[0].groups.map((g) => g.key)).toEqual(["pump.daily", "pump.fixed", "pump.closing", "pump.dip", "pump.foc", "pump.reports"]);
    expect(s[1].groups.map((g) => g.key)).toEqual(["sales", "purchase", "inventory", "manufacturing", "pos", "finance", "hr", "payroll"]);
    expect(orderedGroups(reordered).map((g) => g.key)).toEqual(orderedGroups(m).map((g) => g.key));
  });

  it("two sections may share a label; ids still keep them apart, and an unknown id is shown under Other, never hidden", () => {
    const m = visibleMenu(full());
    const odd = [...m, { ...m[0], key: "x", title: "X", sectionId: "nowhere" as never }];
    expect(unclassifiedGroups(odd)).toEqual(["x"]);
    expect(navSections(odd).at(-1)).toMatchObject({ id: "other", label: "Other" });
    expect(new Set(NAV_SECTIONS.map((x) => x.id)).size).toBe(NAV_SECTIONS.length);
    expect(navSections([{ ...m[0], items: [] }])).toEqual([]); // no empty section
  });
});

describe("UM-01: the Master Dashboard opens on VIEW of any one group master, in both menus and search", () => {
  const dashboardIn = (groups: MenuGroup[]) => groups.some((g) => g.items.some((i) => i.key === "masters.dashboard"));
  const cases: [string, Record<string, Action[]>, string[], boolean][] = [
    ["one new master only", { "master.packing_size": ["VIEW"] }, ALL_MODULES, true],
    ["Unit of measure only", { "master.uom": ["VIEW"] }, ALL_MODULES, true],
    ["no master right", { "sales.invoice": ["VIEW"] }, ALL_MODULES, false],
    ["a master right with Administration off", { "master.packing_size": ["VIEW"], "master.uom": ["VIEW"] }, ALL_MODULES.filter((m) => m !== "admin"), false],
    ["Geography only", { "master.geography": ["VIEW"] }, ALL_MODULES, true],
    ["Reference only", { "master.reference": ["VIEW"] }, ALL_MODULES, true],
  ];
  it.each(cases)("%s", (_, permissions, modules, shown) => {
    const q = p({ permissions, modules });
    expect(dashboardIn(visibleMenu(q))).toBe(false);
    expect(menuFor("modules", q, null, "masters").length > 0).toBe(shown);
    expect(searchEntries(q, null).some((e) => e.item.key === "masters.dashboard")).toBe(shown);
  });

  it("opens nothing else: with one new master, the Units page and the other masters stay hidden", () => {
    const q = p({ permissions: { "master.packing_size": ["VIEW"] } });
    for (const groups of [visibleMenu(q), menuFor("business", q, null, "masters")]) {
      expect(keys(groups).filter((k) => k.startsWith("masters.")).sort()).toEqual(["masters.packing-sizes"]);
    }
  });

  it("Geography or Reference VIEW opens the dashboard path, the sidebar and search", () => {
    const geo = p({ permissions: { "master.geography": ["VIEW"] } });
    const ref = p({ permissions: { "master.reference": ["VIEW"] } });
    for (const [q, page] of [[geo, "masters.ref.countries"], [ref, "masters.ref.payment-modes"]] as const) {
      expect(searchEntries(q, null).some((e) => e.item.key === "masters.dashboard")).toBe(true);
      expect(searchEntries(q, null).some((e) => e.item.key === page)).toBe(true);
      expect(keys(menuFor("modules", q, null, "masters"))).toContain(page);
      expect(keys(menuFor("business", q, null, "masters"))).toContain(page);
      expect(keys(menuFor("modules", q, null, "masters"))).not.toContain("masters.units");
    }
  });

  it("a later business module gets its own menu group on every dashboard area", () => {
    const page = (area: Destination["area"], key: string): Destination => ({
      key, title: key, path: key, resource: "sample.page", icon: DESTINATIONS[0].icon, description: key,
      scope: "branch", module: "sample_yard", business: "orders", area,
    });
    const groups = pluginMenuGroups([page("masters", "sample.master"), page("operations", "sample.work"), page("admin", "sample.setup")]);
    expect(groups).toHaveLength(1);
    expect(groups[0].module).toBe("sample_yard");
    expect(groups[0].items.map((i) => i.key)).toEqual(["sample.master", "sample.work", "sample.setup"]);
    expect(pluginMenuGroups(DESTINATIONS)).toEqual([]);
  });

  it("uses the same list of masters as the dashboard screen", () => {
    expect([...GROUP_MASTER_RESOURCES].sort()).toEqual([...MASTER_RESOURCES].sort());
  });
});

describe("Petroleum menus (Duet D3, plug-in module)", () => {
  const pumpKeys = (groups: MenuGroup[]) => groups.flatMap((g) => g.items.map((i) => i.key)).filter((k) => k.startsWith("pump."));
  const groupOf = (groups: MenuGroup[], key: string) => groups.find((g) => g.items.some((i) => i.key === key))?.title;

  it("masters sit with the Masters, and Business operations hold only vouchers and reports, by the kind of work", () => {
    for (const menu of [visibleMenu(full()), businessMenu(full(), { branchId: "b-pl" })]) {
      expect(groupOf(menu, "pump.days")).toBe("Fixed Pump");
      expect(groupOf(menu, "pump.closing")).toBe("Shift Closing");
      expect(groupOf(menu, "pump.dips")).toBe("Tank Dip");
      expect(groupOf(menu, "pump.orders")).toBe("Fuel On Call");
      const reports = menu.find((g) => g.title === "Petroleum reports")!;
      expect(reports.items.map((i) => i.title)).toEqual(["Daily Stock Register (DSR)", "Settlement", "Stock reconciliation", "Petroleum MIS"]);
      const ops = navSections(menu).find((s) => s.id === "operations")!;
      expect(ops.label).toBe("Business operations");
      expect(ops.groups.flatMap((g) => g.items.map((i) => i.key))).not.toContain("pump.setup");
      expect(navSections(menu).find((s) => s.id === "setup")!.groups.flatMap((g) => g.items.map((i) => i.key))).toContain("pump.setup");
    }
    expect(groupOf(businessMenu(full(), { branchId: "b-pl" }), "pump.setup")).toBe("Masters");
    expect(groupOf(visibleMenu(full()), "pump.setup")).toBe("Petroleum masters");
    // No Petroleum page in a Common group (vouchers, registers or reports).
    const b = businessMenu(full(), { branchId: "b-pl" });
    for (const t of ["Vouchers & transactions", "Registers", "Reports"]) expect(pumpKeys(b.filter((g) => g.title === t))).toEqual([]);
  });

  it("with the module off for the company, every Petroleum master, voucher and report leaves both menus and search", () => {
    const off = p({ modules: ALL_MODULES.filter((m) => m !== "pump"), permissions: every(["VIEW", "CREATE", "EDIT", "APPROVE"]), scopedPermissions: every(["VIEW", "CREATE", "EDIT", "APPROVE"]), groupAdmin: true, superAdmin: true });
    for (const menu of [visibleMenu(off), businessMenu(off, { branchId: "b-pl" })]) {
      expect(pumpKeys(menu)).toEqual([]);
      expect(navSections(menu).map((s) => s.id)).not.toContain("operations");
    }
    expect(searchEntries(off, { branchId: "b-pl" }).map((e) => e.item.key).filter((k) => k.startsWith("pump."))).toEqual([]);
  });

  it("each page needs its own VIEW right: a shift clerk without the setup right sees no masters", () => {
    const clerk = p({ permissions: { "pump.shift": ["VIEW", "CREATE", "EDIT"], "pump.day": ["VIEW"], "pump.dip": ["VIEW"] }, scopedPermissions: {} });
    const keysShown = pumpKeys(businessMenu(clerk, { branchId: "b-pl" }));
    expect(keysShown).toEqual(expect.arrayContaining(["pump.days", "pump.closing", "pump.dips", "pump.orders", "pump.dsr", "pump.report"]));
    expect(keysShown).not.toContain("pump.setup");
    const none = p({ permissions: {}, scopedPermissions: {} });
    expect(pumpKeys(businessMenu(none, { branchId: "b-pl" }))).toEqual([]);
  });
});
